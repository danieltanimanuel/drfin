package gmail

import (
	"context"
	"drfin/app/owners"
	"drfin/app/shared/logdr"
	"drfin/app/synclog"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"google.golang.org/api/gmail/v1"
)

// Shopee emails create no transaction: they describe a card payment that the BCA
// email already imported. The Shopee email often arrives first, so this runs after
// the bank import and unmatched emails are retried until they leave the window.
const (
	EmailTitleShopeePayment EmailTitle = "Pembayaranmu Berhasil Dikonfirmasi"
	shopeeSender                       = "info@mail.shopee.co.id"
	shopeeCardMerchant                 = "SHOPEE.CO.ID"
	shopeeWindow                       = 30 * 24 * time.Hour
	maxDescriptionLength               = 1000 // transactions.description
)

var (
	shopeeItemPattern   = regexp.MustCompile(`^\d+\.\s+(.+)$`)
	shopeeAmountPattern = regexp.MustCompile(`^Rp\s*(\d{1,3}(?:[.,]\d{3})*)$`)
)

type shopeeItem struct {
	name      string
	variation string
}

type shopeePayment struct {
	paidAt  time.Time
	amount  string // whole rupiah, digits only
	sellers []string
	items   []shopeeItem
}

func isShopeePayment(msg *gmail.Message) bool {
	return EmailTitle(extractMailTitle(msg)) == EmailTitleShopeePayment &&
		strings.Contains(strings.ToLower(headerValue(msg, "From")), shopeeSender)
}

// describeShopeePayments replaces the description of card payments with the order
// details. It never moves the checkpoint; one bad email does not stop the others.
func (s *Service) describeShopeePayments(ctx context.Context, owner owners.Owner, run *runLog) error {
	if run.srv == nil {
		return nil // authorization failed; the run already records why
	}
	query := fmt.Sprintf(`after:%d from:%s subject:"%s"`,
		time.Now().Add(-shopeeWindow).Unix(), shopeeSender, EmailTitleShopeePayment)
	list, err := listMessages(run.srv, "me", query)
	if err != nil {
		return fmt.Errorf("list Shopee emails: %w", err)
	}

	var msgs []*gmail.Message
	for _, m := range list {
		done, err := s.processedGmailRepository.Exists(owner.ID, m.Id)
		if err != nil {
			return err
		}
		if done {
			continue
		}
		msg, err := fetchMessageByID(run.srv, "me", m.Id)
		if err != nil {
			return fmt.Errorf("fetch Shopee email %s: %w", m.Id, err)
		}
		if isShopeePayment(msg) {
			msgs = append(msgs, msg)
		}
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].InternalDate < msgs[j].InternalDate })

	for _, msg := range msgs {
		id, err := s.describeShopeePayment(ctx, owner.ID, msg)
		if err != nil {
			logdr.Warn("Shopee email failed", "email_id", msg.Id, "error", err.Error())
			run.add(msg, synclog.OutcomeFailed, id, err)
			continue
		}
		if id == nil {
			logdr.Info("No transaction for this Shopee email yet", "email_id", msg.Id)
			continue
		}
		run.add(msg, synclog.OutcomeImported, id, nil)
	}
	return nil
}

// describeShopeePayment returns the updated transaction's id, or nil when none matches.
func (s *Service) describeShopeePayment(ctx context.Context, ownerID int, msg *gmail.Message) (*int64, error) {
	body, err := findHTMLBody(msg.Payload)
	if err != nil {
		return nil, fmt.Errorf("decode Shopee email: %w", err)
	}
	payment, err := parseShopeePayment(body)
	if err != nil {
		return nil, err
	}
	found, err := s.transactionService.DescribeExpense(ctx, ownerID, shopeeCardMerchant,
		payment.amount, payment.paidAt, payment.paidAt, payment.description())
	if err != nil || found == 0 {
		return nil, err
	}
	id := int64(found)
	if err := s.processedGmailRepository.RecordSuccess(ownerID, msg.Id, msg.InternalDate, &id); err != nil {
		return &id, fmt.Errorf("transaction %d described but email not recorded: %w", id, err)
	}
	return &id, nil
}

// findHTMLBody returns the first text/html body of a part or its children.
func findHTMLBody(part *gmail.MessagePart) (string, error) {
	if part == nil {
		return "", nil
	}
	if part.MimeType == "text/html" {
		return decodeMessageBody(part)
	}
	for _, child := range part.Parts {
		if body, err := findHTMLBody(child); err != nil || body != "" {
			return body, err
		}
	}
	return "", nil
}

func parseShopeePayment(htmlContent string) (shopeePayment, error) {
	var p shopeePayment
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
	if err != nil {
		return p, fmt.Errorf("read Shopee email: %w", err)
	}

	var paidAt, total string
	doc.Find("tr").Each(func(_ int, tr *goquery.Selection) {
		if tr.Find("table").Length() > 0 {
			return // layout row; its inner rows are visited on their own
		}
		cells := tr.ChildrenFiltered("td").Map(func(_ int, td *goquery.Selection) string {
			return strings.Join(strings.Fields(td.Text()), " ")
		})
		switch len(cells) {
		case 1:
			if m := shopeeItemPattern.FindStringSubmatch(cells[0]); m != nil {
				p.items = append(p.items, shopeeItem{name: m[1]})
			}
		case 2:
			switch cells[0] {
			case "Penjual:":
				if cells[1] != "" {
					p.sellers = append(p.sellers, cells[1])
				}
			case "Variasi:":
				if len(p.items) > 0 {
					p.items[len(p.items)-1].variation = cells[1]
				}
			case "Tanggal Pembayaran:":
				paidAt = cells[1]
			case "Total Dibayarkan:":
				total = cells[1]
			}
		}
	})

	if len(p.items) == 0 {
		return p, fmt.Errorf("no items found in Shopee email")
	}
	amount := shopeeAmountPattern.FindStringSubmatch(total)
	if amount == nil {
		return p, fmt.Errorf("invalid Shopee total %q", total)
	}
	p.amount = strings.NewReplacer(",", "", ".", "").Replace(amount[1])
	p.paidAt, err = time.Parse(string(LayoutDateTimeDDMMMYYYYHHMMSS), prerequisiteParseDate(paidAt))
	if err != nil {
		return p, fmt.Errorf("invalid Shopee payment date: %w", err)
	}
	return p, nil
}

// description is "item (Variasi: x); item (Variasi: y) - Penjual: seller".
func (p shopeePayment) description() string {
	names := make([]string, len(p.items))
	for i, item := range p.items {
		names[i] = item.name
		if item.variation != "" {
			names[i] += " (Variasi: " + item.variation + ")"
		}
	}
	suffix := ""
	if len(p.sellers) > 0 {
		suffix = " - Penjual: " + strings.Join(p.sellers, ", ")
	}
	return fitDescription(strings.Join(names, "; "), suffix)
}

// fitDescription joins text and suffix within maxDescriptionLength, cutting the
// text (the items) before the suffix (the seller).
func fitDescription(items, suffix string) string {
	text := []rune(items)
	if room := maxDescriptionLength - len([]rune(suffix)); room > 0 && len(text) > room {
		text = text[:room]
	}
	full := []rune(string(text) + suffix)
	if len(full) > maxDescriptionLength {
		full = full[:maxDescriptionLength]
	}
	return string(full)
}
