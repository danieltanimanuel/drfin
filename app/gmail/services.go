package gmail

import (
	"context"
	"drfin/app/accounts"
	"drfin/app/categoryrules"
	"drfin/app/lastemail"
	"drfin/app/owners"
	"drfin/app/processedgmail"
	"drfin/app/shared/logdr"
	"drfin/app/synclog"
	"drfin/app/transactions"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/api/gmail/v1"
)

type AmountFormat string
type LayoutDateTime string
type EmailTitle string

const (
	EmailTitleCreditCardBCA         EmailTitle     = "Credit Card Transaction Notification"
	EmailTitleCreditCardBCAReversal EmailTitle     = "Credit Card Reversal/Void Transaction Notification"
	EmailTitleTransaksiBlu          EmailTitle     = "Transaksimu Pakai blu Berhasil"
	EmailTitleTransaksiBCA          EmailTitle     = "Internet Transaction Journal"
	LayoutDateTimeCCBCA             LayoutDateTime = "02-01-2006 15:04:05"
	LayoutDateTimeDDMMMYYYYHHMMSS   LayoutDateTime = "02 Jan 2006 15:04:05"
	AmountFormatRp                  AmountFormat   = "Rp"
	AmountFormatBCA                 AmountFormat   = "IDR"
	TargetMessageID                                = "198d6af7ea2020da" // Replace with actual message ID
)

type Service struct {
	transactionService       *transactions.Service
	accountService           *accounts.Service
	lastEmailRepository      *lastemail.Repository
	processedGmailRepository *processedgmail.Repository
	ownerRepository          *owners.Repository
	progress                 *progressTracker
	categoryRuleRepository   *categoryrules.Repository
	syncLogRepository        *synclog.Repository
}

// ErrSkipEmail is returned by a handler to say "intentionally not imported".
// It is not a failure: the sync loop records the email and moves on.
var ErrSkipEmail = errors.New("email intentionally skipped")

func NewService(transactionService *transactions.Service,
	accountService *accounts.Service,
	lastEmailRepository *lastemail.Repository,
	processedGmailRepository *processedgmail.Repository,
	ownerRepository *owners.Repository,
	categoryRuleRepository *categoryrules.Repository,
	syncLogRepository *synclog.Repository) *Service {
	return &Service{transactionService: transactionService, accountService: accountService, lastEmailRepository: lastEmailRepository, processedGmailRepository: processedGmailRepository, ownerRepository: ownerRepository, progress: newProgressTracker(), categoryRuleRepository: categoryRuleRepository, syncLogRepository: syncLogRepository}
}

func shouldProcessTitle(format EmailTitle) bool {
	switch format {
	case EmailTitleCreditCardBCA, EmailTitleCreditCardBCAReversal, EmailTitleTransaksiBlu, EmailTitleTransaksiBCA:
		// case EmailTitleTransaksiBlu:
		return true
	default:
		return false
	}
}

var allowedTitles = map[EmailTitle]struct{}{
	EmailTitleCreditCardBCA:         {},
	EmailTitleCreditCardBCAReversal: {},
	EmailTitleTransaksiBlu:          {},
	EmailTitleTransaksiBCA:          {},
}

func IsAllowedEmailTitle(subject string) bool {
	_, ok := allowedTitles[EmailTitle(subject)]
	return ok
}

func (s *Service) syncMail(ctx context.Context, owner owners.Owner, run *runLog) error {
	s.progress.phase(owner.ID, PhaseListing)
	srv, err := authO2(owner.ID)
	if err != nil {
		return err
	}
	run.srv = srv
	// The address makes "Open in Gmail" links land in the right account.
	if profile, perr := srv.Users.GetProfile("me").Do(); perr == nil {
		run.gmailAddress = profile.EmailAddress
		s.progress.address(owner.ID, profile.EmailAddress)
	}

	// 1. Load checkpoint
	lastInternalDate, err := s.lastEmailRepository.GetLastInternalDate(owner.ID)
	if err != nil {
		return err
	}
	run.checkpoint = lastInternalDate
	logdr.Info("checkpoint internal_date:", "lastinternaldate", lastInternalDate)

	// 2. Coarse Gmail query (date-based)
	query := fmt.Sprintf(`after:%d {subject:"%s" subject:"%s" subject:"%s" subject:"%s"}`,
		lastInternalDate/1000, EmailTitleCreditCardBCA, EmailTitleCreditCardBCAReversal, EmailTitleTransaksiBlu, EmailTitleTransaksiBCA)
	logdr.Info("Fetch email with query", "query", query)

	msgs, err := listMessages(srv, "me", query)
	if err != nil {
		logdr.Info("Unable to get last email", err)
		return fmt.Errorf("list gmail messages: %w", err)
	}
	logdr.Info("msg list length : ", "length", len(msgs))
	s.progress.listed(owner.ID, len(msgs))

	var fullMsgs []*gmail.Message

	logdr.Info("Fetching each messages...")
	for _, m := range msgs {
		msg, err := fetchMessageByID(srv, "me", m.Id)
		if err != nil {
			s.progress.failure(owner.ID, SyncFailure{GmailID: m.Id, Error: err.Error()})
			run.emails = append(run.emails, synclog.Email{GmailID: m.Id, Outcome: synclog.OutcomeFailed, Error: err.Error()})
			return fmt.Errorf("fetch gmail message %s: %w", m.Id, err)
		}
		fullMsgs = append(fullMsgs, msg)
		s.progress.fetched(owner.ID, len(fullMsgs))
		logdr.Info("Progress bar " + fmt.Sprint(len(fullMsgs)) + "/" + fmt.Sprint(len(msgs)))
	}

	logdr.Info("Sorting...")
	// 3. Sort by internalDate (Gmail does NOT guarantee order)
	sort.Slice(fullMsgs, func(i, j int) bool {
		return fullMsgs[i].InternalDate < fullMsgs[j].InternalDate
	})

	totalChecked := 0
	totalProcessed := 0
	var syncErr error

	// 🔐 Strategy-B variable
	safeInternalDate := lastInternalDate

	for _, message := range fullMsgs {
		totalChecked++
		s.progress.checking(owner.ID, totalChecked)

		title := extractMailTitle(message)

		// Millisecond-precision cutoff
		if message.InternalDate <= lastInternalDate {
			logdr.Info("Skip this email because of internal date", "Email Title", title, "Email ID", message.Id)
			s.progress.skipped(owner.ID)
			continue
		}

		if !shouldProcessTitle(EmailTitle(title)) {
			logdr.Info("Skip this email because its not in the listed title", "Email Title", title, "Email ID", message.Id)
			s.progress.skipped(owner.ID)
			continue
		}

		// Skip if already successfully processed
		exists, err := s.processedGmailRepository.Exists(owner.ID, message.Id)
		if err != nil {
			return err
		}

		if exists {
			logdr.Info("Skip this email because its already been processed", "Email Title", title, "Email ID", message.Id)
			s.progress.skipped(owner.ID)
			continue
		}

		// Start processing email
		logdr.Info("Processing email", "email_id", message.Id, "subject", title)
		data, err := s.processMessage(ctx, owner, message)
		if errors.Is(err, ErrSkipEmail) {
			logdr.Warn("Skipping email", "email_id", message.Id, "subject", title, "reason", err.Error())
			if rerr := s.processedGmailRepository.RecordSuccess(owner.ID, message.Id, message.InternalDate, nil); rerr != nil {
				s.progress.failure(owner.ID, newSyncFailure(message, rerr))
				syncErr = fmt.Errorf("gmail id %s (%q): record skip: %w", message.Id, title, rerr)
				run.add(message, synclog.OutcomeFailed, nil, syncErr)
				break
			}
			safeInternalDate = message.InternalDate
			s.progress.skipped(owner.ID)
			run.add(message, synclog.OutcomeUnsupported, nil, err)
			continue
		}
		if err != nil {
			s.failMessage(owner.ID, message, title, data, err)
			s.progress.failure(owner.ID, newSyncFailure(message, err))
			syncErr = fmt.Errorf("gmail id %s (%q): %w", message.Id, title, err)
			run.add(message, synclog.OutcomeFailed, nil, err)
			break
		}

		// ✅ SUCCESS
		if rerr := s.processedGmailRepository.RecordSuccess(owner.ID, message.Id, message.InternalDate, data.TransactionID); rerr != nil {
			txID := "none"
			if data.TransactionID != nil {
				txID = strconv.FormatInt(*data.TransactionID, 10)
			}
			s.progress.failure(owner.ID, newSyncFailure(message, rerr))
			syncErr = fmt.Errorf("gmail id %s (%q): transaction created (id=%s) but not recorded: %w", message.Id, title, txID, rerr)
			run.add(message, synclog.OutcomeFailed, data.TransactionID, syncErr)
			break
		}

		safeInternalDate = message.InternalDate

		totalProcessed++
		s.progress.imported(owner.ID)
		run.add(message, synclog.OutcomeImported, data.TransactionID, nil)
	}

	logdr.Info("Sync finished")
	logdr.Info("Total checked:" + strconv.Itoa(totalChecked))
	logdr.Info("Total processed:" + strconv.Itoa(totalProcessed))
	logdr.Info("New checkpoint internal_date:" + strconv.Itoa(int(safeInternalDate)))

	// 5. Advance checkpoint ONLY to last safe success
	if safeInternalDate > lastInternalDate {
		if err := s.lastEmailRepository.UpdateLastInternalDate(owner.ID, safeInternalDate); err != nil {
			return err
		}
	}
	return syncErr
}

// --------------------
// Dispatcher
// --------------------
func (s *Service) createTransactionFromGmail(ctx context.Context, data *GmailExtractedData) error {
	handlers := map[EmailTitle]func(context.Context, *GmailExtractedData) error{
		EmailTitleCreditCardBCA:         s.handleCreditCardBCA,
		EmailTitleCreditCardBCAReversal: s.handleCreditCardBCAReversal,
		EmailTitleTransaksiBlu:          s.handleTransaksiBlu,
		EmailTitleTransaksiBCA:          s.handleTransaksiBCA,
	}

	logdr.Info(string(data.Title))
	if handler, ok := handlers[data.Title]; ok {
		return handler(ctx, data)
	}
	return fmt.Errorf("no handler for email title: %s", data.Title)
}

// processMessage extracts one email and creates its transaction.
// A panic (bad HTML, short-string slicing) becomes a recorded error instead of a lost request.
func (s *Service) processMessage(ctx context.Context, owner owners.Owner, message *gmail.Message) (data *GmailExtractedData, err error) {
	defer func() {
		if r := recover(); r != nil {
			logdr.Info("panic while processing email", "email_id", message.Id, "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()

	// Without the holder name the blu parser would silently import a transfer as an Expense.
	if EmailTitle(extractMailTitle(message)) == EmailTitleTransaksiBlu && strings.TrimSpace(owner.BankHolderName) == "" {
		return nil, fmt.Errorf("bank_holder_name is not set for owner %d", owner.ID)
	}
	if data, err = extractMail(message, owner.BankHolderName); err != nil {
		return data, err
	}
	if data == nil {
		return nil, fmt.Errorf("no parsable html part found")
	}
	data.OwnerID = owner.ID
	return data, s.createTransactionFromGmail(ctx, data)
}

// failMessage logs and stores everything needed to debug one email.
func (s *Service) failMessage(ownerID int, msg *gmail.Message, title string, data *GmailExtractedData, err error) {
	details := map[string]string{}
	if data != nil {
		details = toMap(data.DetailTransaction)
	}
	logdr.Info("EMAIL FAILED", "email_id", msg.Id, "subject", title,
		"internal_date", msg.InternalDate, "error", err.Error(), "details", details)
	if e := s.processedGmailRepository.RecordFailure(ownerID, msg.Id, msg.InternalDate,
		fmt.Sprintf("%v | subject=%q | details=%v", err, title, details)); e != nil {
		logdr.Error("record failure", e)
	}
}
