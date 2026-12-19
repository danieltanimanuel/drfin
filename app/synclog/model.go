// Package synclog stores the history of Gmail sync runs.
package synclog

import "time"

const (
	StatusRunning = "running"
	StatusSuccess = "success"
	StatusFailed  = "failed"
	// StatusInterrupted is never stored: it is a "running" row whose process is gone.
	StatusInterrupted = "interrupted"

	OutcomeImported    = "imported"
	OutcomeFailed      = "failed"
	OutcomeUnsupported = "unsupported"
	// OutcomeCandidate looks like a transaction but no parser handles it.
	OutcomeCandidate = "candidate"
)

// Run is one owner's sync.
type Run struct {
	ID             int64      `json:"id"`
	OwnerID        int        `json:"owner_id"`
	GmailAddress   string     `json:"gmail_address"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	Status         string     `json:"status"`
	Found          int        `json:"found"`
	Imported       int        `json:"imported"`
	Skipped        int        `json:"skipped"`
	Failed         int        `json:"failed"`
	Unhandled      int        `json:"unhandled"` // candidate emails, counted on read
	Error          string     `json:"error"`
	DiscoveryError string     `json:"discovery_error"`
}

// Email is one email worth looking at in a run. Bodies are never stored.
type Email struct {
	GmailID       string `json:"gmail_id"`
	RFC822ID      string `json:"rfc822_message_id"`
	Sender        string `json:"sender"`
	Subject       string `json:"subject"`
	InternalDate  int64  `json:"internal_date"` // ms since epoch
	Outcome       string `json:"outcome"`
	Error         string `json:"error"`
	TransactionID *int64 `json:"transaction_id"`
}
