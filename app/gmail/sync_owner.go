package gmail

import (
	"context"
	"drfin/app/owners"
	"drfin/app/shared/logdr"
	"fmt"
	"strings"
)

type OwnerSyncResult struct {
	OwnerID int    `json:"owner_id"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

// recoverSync turns a panic into an error so one owner cannot break the request.
func recoverSync(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic during sync: %v", r)
		}
	}()
	return fn()
}

func (s *Service) resolveOwners(ownerIDs []int) ([]owners.Owner, error) {
	if len(ownerIDs) == 0 {
		return s.ownerRepository.List()
	}
	list := make([]owners.Owner, 0, len(ownerIDs))
	for _, id := range ownerIDs {
		o, err := s.ownerRepository.GetByID(id)
		if err != nil {
			return nil, err
		}
		list = append(list, *o)
	}
	return list, nil
}

// SyncOwners syncs the given owners, or every owner when ownerIDs is empty.
// Owners are independent: one failure does not stop the rest.
func (s *Service) SyncOwners(ctx context.Context, ownerIDs []int) ([]OwnerSyncResult, error) {
	list, err := s.resolveOwners(ownerIDs)
	if err != nil {
		return nil, err
	}

	// Queue everyone first so the progress popup can show owners before their turn.
	queued := make([]bool, len(list))
	for i, o := range list {
		queued[i] = s.progress.queue(o)
	}

	results := make([]OwnerSyncResult, 0, len(list))
	for i, o := range list {
		res := OwnerSyncResult{OwnerID: o.ID, Name: o.Name, OK: true}
		if !queued[i] {
			res.OK = false
			res.Error = "sync already running for this owner"
			results = append(results, res)
			continue
		}
		run := s.startRun(o.ID)
		err := recoverSync(func() error { return s.syncMail(ctx, o, run) })
		// Runs even after a failed sync; its own problems are only noted in the log.
		if derr := recoverSync(func() error { s.discover(o.ID, run); return nil }); derr != nil {
			run.discoveryError = derr.Error()
		}
		// Needs the bank transactions, so it runs after the import.
		if serr := recoverSync(func() error { return s.describeShopeePayments(ctx, o, run) }); serr != nil {
			logdr.Error("describe Shopee payments", serr)
			run.discoveryError = strings.TrimPrefix(run.discoveryError+"; "+serr.Error(), "; ")
		}
		if terr := recoverSync(func() error { return s.describeTokopediaPayments(ctx, o, run) }); terr != nil {
			logdr.Error("describe Tokopedia payments", terr)
			run.discoveryError = strings.TrimPrefix(run.discoveryError+"; "+terr.Error(), "; ")
		}
		s.saveRun(o.ID, run, err)
		s.progress.finish(o.ID, err)
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		}
		results = append(results, res)
	}
	return results, nil
}
