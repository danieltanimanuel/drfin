package gmail

import (
	"drfin/app/synclog"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"google.golang.org/api/gmail/v1"
)

// Discovery lists emails that look like a transaction but have no parser.
// It only reads Gmail: nothing is imported and no checkpoint moves.
const (
	discoveryMinWindow = 7 * 24 * time.Hour
	discoveryMaxEmails = 200
	discoveryFilter    = `-category:promotions -category:social {from:bca from:blu from:blubybcadigital.id ` +
		`subject:transaksi subject:transaksimu subject:transaction subject:pembayaran subject:payment subject:transfer ` +
		`subject:receipt subject:invoice subject:"top up" subject:topup subject:purchase subject:order}`
)

var (
	// a currency followed by a number, e.g. "Rp 10.000" or "IDR 10,000.00"
	amountPattern = regexp.MustCompile(`(?i)\b(?:Rp\.?|IDR|USD|SGD|MYR|EUR|JPY)[\s\x{00a0}]*\d`)
	// style and script blocks, then any remaining tag
	markupPattern = regexp.MustCompile(`(?is)<style.*?</style>|<script.*?</script>|<[^>]*>`)
)

// discoverySince goes back to the checkpoint, and always at least discoveryMinWindow.
// A checkpoint of 0 (nothing synced yet) does not scan the whole mailbox.
func discoverySince(checkpoint int64, now time.Time) int64 {
	since := now.Add(-discoveryMinWindow).UnixMilli()
	if checkpoint > 0 && checkpoint < since {
		return checkpoint
	}
	return since
}

// discover appends candidate emails to the run log. Its errors never fail the sync.
func (s *Service) discover(ownerID int, run *runLog) {
	if run.srv == nil {
		return // authorization failed; the run already records why
	}
	s.progress.phase(ownerID, PhaseDiscovering)

	query := fmt.Sprintf("after:%d %s", discoverySince(run.checkpoint, time.Now())/1000, discoveryFilter)
	resp, err := run.srv.Users.Messages.List("me").Q(query).MaxResults(discoveryMaxEmails).Do()
	if err != nil {
		run.discoveryError = fmt.Sprintf("search for unhandled emails: %v", err)
		return
	}

	var notes []string
	if resp.NextPageToken != "" {
		notes = append(notes, fmt.Sprintf("only the newest %d emails were checked", discoveryMaxEmails))
	}

	unread := 0
	var lastErr error
	for _, m := range resp.Messages {
		msg, err := fetchMessageByID(run.srv, "me", m.Id)
		if err != nil {
			unread++
			lastErr = err
			continue
		}
		if !isCandidate(msg) {
			continue
		}
		run.emails = append(run.emails, emailEntry(msg, synclog.OutcomeCandidate))
		s.progress.unhandled(ownerID)
	}
	if unread > 0 {
		notes = append(notes, fmt.Sprintf("%d emails could not be read: %v", unread, lastErr))
	}
	run.discoveryError = strings.Join(notes, "; ")
}

// isCandidate reports whether an unsupported email mentions an amount.
func isCandidate(msg *gmail.Message) bool {
	if msg.Payload == nil {
		return false
	}
	for _, label := range msg.LabelIds {
		if label == "SENT" || label == "DRAFT" {
			return false
		}
	}
	title := extractMailTitle(msg)
	if shouldProcessTitle(EmailTitle(title)) || isShopeePayment(msg) || isTokopediaEmail(msg) {
		return false
	}
	return amountPattern.MatchString(title) || amountPattern.MatchString(msg.Snippet) || hasAmount(msg.Payload)
}

// hasAmount searches the text of a message part and its children.
func hasAmount(part *gmail.MessagePart) bool {
	if part.MimeType == "text/plain" || part.MimeType == "text/html" {
		if body, err := decodeMessageBody(part); err == nil {
			if part.MimeType == "text/html" {
				body = html.UnescapeString(markupPattern.ReplaceAllString(body, " "))
			}
			if amountPattern.MatchString(body) {
				return true
			}
		}
	}
	for _, child := range part.Parts {
		if hasAmount(child) {
			return true
		}
	}
	return false
}
