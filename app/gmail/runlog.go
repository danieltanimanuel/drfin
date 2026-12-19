package gmail

import (
	"database/sql"
	"drfin/app/shared/logdr"
	"drfin/app/synclog"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"google.golang.org/api/gmail/v1"
)

const syncRunListLimit = 100

// runLog collects what one owner's sync saw, to be stored when it ends.
type runLog struct {
	id             int64 // 0 when the run row could not be created
	srv            *gmail.Service
	gmailAddress   string
	checkpoint     int64 // checkpoint before the run, ms since epoch
	emails         []synclog.Email
	discoveryError string
}

// headerValue returns a message header, matched case-insensitively.
func headerValue(msg *gmail.Message, name string) string {
	if msg.Payload == nil {
		return ""
	}
	for _, h := range msg.Payload.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func emailEntry(msg *gmail.Message, outcome string) synclog.Email {
	return synclog.Email{
		GmailID:      msg.Id,
		RFC822ID:     strings.Trim(strings.TrimSpace(headerValue(msg, "Message-ID")), "<>"),
		Sender:       headerValue(msg, "From"),
		Subject:      headerValue(msg, "Subject"),
		InternalDate: msg.InternalDate,
		Outcome:      outcome,
	}
}

func (r *runLog) add(msg *gmail.Message, outcome string, transactionID *int64, err error) {
	e := emailEntry(msg, outcome)
	e.TransactionID = transactionID
	if err != nil {
		e.Error = err.Error()
	}
	r.emails = append(r.emails, e)
}

// startRun opens the history row. Logging problems never stop a sync.
func (s *Service) startRun(ownerID int) *runLog {
	id, err := s.syncLogRepository.Start(ownerID)
	if err != nil {
		logdr.Error("sync log", err)
	}
	return &runLog{id: id}
}

// saveRun stores the run. It must be called before progress.finish, while the counters are still this run's.
func (s *Service) saveRun(ownerID int, run *runLog, syncErr error) {
	if run.id == 0 {
		return
	}
	result := synclog.Run{
		ID:             run.id,
		GmailAddress:   run.gmailAddress,
		Status:         synclog.StatusSuccess,
		DiscoveryError: run.discoveryError,
	}
	if syncErr != nil {
		result.Status = synclog.StatusFailed
		result.Error = syncErr.Error()
	}
	for _, p := range s.progress.snapshot([]int{ownerID}) {
		result.Found, result.Imported, result.Skipped, result.Failed = p.Total, p.Imported, p.Skipped, p.Failed
	}
	if err := s.syncLogRepository.Finish(result, run.emails); err != nil {
		logdr.Error("sync log", err)
	}
}

// markInterrupted rewrites "running" rows that no sync in this process owns.
func (s *Service) markInterrupted(run *synclog.Run) {
	if run.Status == synclog.StatusRunning && !s.progress.isRunning(run.OwnerID) {
		run.Status = synclog.StatusInterrupted
	}
}

// syncRuns lists the history: one owner with ?owner=<id>, otherwise everyone.
func (h *Handler) syncRuns(w http.ResponseWriter, r *http.Request) {
	ids, err := ownerIDsFromQuery(r)
	if err != nil {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return
	}
	ownerID := 0
	if len(ids) == 1 {
		ownerID = ids[0]
	}
	runs, err := h.service.syncLogRepository.List(ownerID, syncRunListLimit)
	if err != nil {
		logdr.Error("sync log", err)
		http.Error(w, "could not load the sync log", http.StatusInternalServerError)
		return
	}
	for i := range runs {
		h.service.markInterrupted(&runs[i])
	}
	writeJSON(w, runs)
}

func (h *Handler) syncRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	if err != nil {
		http.Error(w, "invalid run id", http.StatusBadRequest)
		return
	}
	run, err := h.service.syncLogRepository.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "run not found", http.StatusNotFound)
		return
	}
	var emails []synclog.Email
	if err == nil {
		emails, err = h.service.syncLogRepository.Emails(id)
	}
	if err != nil {
		logdr.Error("sync log", err)
		http.Error(w, "could not load this run", http.StatusInternalServerError)
		return
	}
	h.service.markInterrupted(&run)
	writeJSON(w, struct {
		Run    synclog.Run     `json:"run"`
		Emails []synclog.Email `json:"emails"`
	}{run, emails})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logdr.Error("encode response", err)
	}
}
