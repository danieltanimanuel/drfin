package gmail

import (
	"drfin/app/owners"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/api/gmail/v1"
)

type Phase string

const (
	PhaseQueued      Phase = "queued"
	PhaseListing     Phase = "listing"
	PhaseFetching    Phase = "fetching"
	PhaseProcessing  Phase = "processing"
	PhaseDiscovering Phase = "discovering"
	PhaseDone        Phase = "done"
	PhaseFailed      Phase = "failed"
)

// SyncFailure holds what is needed to find the failing email in Gmail.
type SyncFailure struct {
	GmailID      string `json:"gmail_id"`
	RFC822ID     string `json:"rfc822_message_id,omitempty"` // Message-ID header without <>; search "rfc822msgid:<value>"
	Subject      string `json:"subject"`
	InternalDate int64  `json:"internal_date"` // ms since epoch
	Error        string `json:"error"`
}

type OwnerProgress struct {
	OwnerID  int          `json:"owner_id"`
	Name     string       `json:"name"`
	Phase    Phase        `json:"phase"`
	Total    int          `json:"total"`
	Fetched  int          `json:"fetched"`
	Checked  int          `json:"checked"`
	Imported int          `json:"imported"`
	Skipped  int          `json:"skipped"`
	Failed   int          `json:"failed"`
	Failure  *SyncFailure `json:"failure,omitempty"`
	Error    string       `json:"error,omitempty"`

	Unhandled    int    `json:"unhandled"` // transaction-like emails with no parser
	GmailAddress string `json:"gmail_address,omitempty"`
}

type LastSyncInfo struct {
	OwnerID      int       `json:"owner_id"`
	Name         string    `json:"name"`
	Found        bool      `json:"found"`
	GmailID      string    `json:"gmail_id"`
	InternalDate int64     `json:"internal_date"` // ms since epoch: the email's own time
	ProcessedAt  time.Time `json:"processed_at"`
}

// progressTracker is in-memory, so it only works on a single instance.
type progressTracker struct {
	mu      sync.Mutex
	byOwner map[int]*OwnerProgress
	running map[int]bool
}

func newProgressTracker() *progressTracker {
	return &progressTracker{byOwner: map[int]*OwnerProgress{}, running: map[int]bool{}}
}

// queue resets the owner's progress. It returns false if that owner is already syncing.
func (t *progressTracker) queue(o owners.Owner) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running[o.ID] {
		return false
	}
	t.running[o.ID] = true
	t.byOwner[o.ID] = &OwnerProgress{OwnerID: o.ID, Name: o.DisplayName(), Phase: PhaseQueued}
	return true
}

func (t *progressTracker) update(ownerID int, fn func(*OwnerProgress)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.byOwner[ownerID]; ok {
		fn(p)
	}
}

func (t *progressTracker) phase(id int, ph Phase) {
	t.update(id, func(p *OwnerProgress) { p.Phase = ph })
}
func (t *progressTracker) listed(id, total int) {
	t.update(id, func(p *OwnerProgress) { p.Phase = PhaseFetching; p.Total = total })
}
func (t *progressTracker) fetched(id, n int) {
	t.update(id, func(p *OwnerProgress) { p.Fetched = n })
}
func (t *progressTracker) checking(id, n int) {
	t.update(id, func(p *OwnerProgress) { p.Phase = PhaseProcessing; p.Checked = n })
}
func (t *progressTracker) skipped(id int)   { t.update(id, func(p *OwnerProgress) { p.Skipped++ }) }
func (t *progressTracker) imported(id int)  { t.update(id, func(p *OwnerProgress) { p.Imported++ }) }
func (t *progressTracker) unhandled(id int) { t.update(id, func(p *OwnerProgress) { p.Unhandled++ }) }
func (t *progressTracker) address(id int, a string) {
	t.update(id, func(p *OwnerProgress) { p.GmailAddress = a })
}
func (t *progressTracker) isRunning(id int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running[id]
}
func (t *progressTracker) failure(id int, f SyncFailure) {
	t.update(id, func(p *OwnerProgress) { p.Failed++; p.Failure = &f })
}

func (t *progressTracker) finish(ownerID int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.byOwner[ownerID]; ok {
		if err == nil {
			p.Phase = PhaseDone
		} else {
			p.Phase = PhaseFailed
			p.Error = err.Error()
		}
	}
	delete(t.running, ownerID)
}

// snapshot returns the given owners' progress, or every owner's when ids is empty.
func (t *progressTracker) snapshot(ids []int) []OwnerProgress {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []OwnerProgress{}
	if len(ids) == 0 {
		for _, p := range t.byOwner {
			out = append(out, *p)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].OwnerID < out[j].OwnerID })
		return out
	}
	for _, id := range ids {
		if p, ok := t.byOwner[id]; ok {
			out = append(out, *p)
		}
	}
	return out
}

func newSyncFailure(msg *gmail.Message, err error) SyncFailure {
	f := SyncFailure{GmailID: msg.Id, Subject: extractMailTitle(msg), InternalDate: msg.InternalDate, Error: err.Error()}
	for _, h := range msg.Payload.Headers {
		if strings.EqualFold(h.Name, "Message-ID") {
			f.RFC822ID = strings.Trim(strings.TrimSpace(h.Value), "<>")
			break
		}
	}
	return f
}

// LastSuccessful returns each owner's latest successfully processed email.
func (s *Service) LastSuccessful(ownerIDs []int) ([]LastSyncInfo, error) {
	list, err := s.resolveOwners(ownerIDs)
	if err != nil {
		return nil, err
	}
	out := make([]LastSyncInfo, 0, len(list))
	for _, o := range list {
		info := LastSyncInfo{OwnerID: o.ID, Name: o.DisplayName()}
		m, err := s.processedGmailRepository.LatestSuccess(o.ID)
		if err != nil {
			return nil, err
		}
		if m != nil {
			info.Found = true
			info.GmailID = m.GmailMessageID
			info.InternalDate = m.InternalDate
			info.ProcessedAt = m.ProcessedAt
		}
		out = append(out, info)
	}
	return out, nil
}
