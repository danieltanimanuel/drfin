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
	"golang.org/x/net/html"
	"google.golang.org/api/gmail/v1"
)

// Tokopedia emails create no transaction: like Shopee, they describe a card payment
// that the BCA email already imported. The order email only comes when the order is
// completed, days after the payment, and has no payment date, so it matches the
// oldest Expense with its amount in the window before the email. The water bill
// email has the payment time and matches that day only.
const (
	tokopediaSender          = "noreply@tokopedia.com"
	tokopediaCardMerchant    = "TOKOPEDIA"
	tokopediaOrderPrefix     = "Pesanan Selesai"
	tokopediaWaterBill       = "Selamat, pembayaran tagihan air Anda BERHASIL"
	tokopediaWaterBillSearch = "pembayaran tagihan air"
	tokopediaWindow          = 30 * 24 * time.Hour
	layoutTokopediaWaterBill = "2 Jan 2006 15:04"
)

var tokopediaQuantityPattern = regexp.MustCompile(`^(\d+)\s*x$`)

// tokopediaPayment is what one email says about the card payment.
type tokopediaPayment struct {
	from, to    time.Time // trade date range of the Expense
	amount      string    // whole rupiah, digits only
	description string
}

func isTokopediaOrder(msg *gmail.Message) bool {
	return isFromTokopedia(msg) && strings.HasPrefix(extractMailTitle(msg), tokopediaOrderPrefix+":")
}

func isTokopediaWaterBill(msg *gmail.Message) bool {
	return isFromTokopedia(msg) && strings.EqualFold(strings.TrimSpace(extractMailTitle(msg)), tokopediaWaterBill)
}

func isTokopediaEmail(msg *gmail.Message) bool {
	return isTokopediaOrder(msg) || isTokopediaWaterBill(msg)
}

func isFromTokopedia(msg *gmail.Message) bool {
	return strings.Contains(strings.ToLower(headerValue(msg, "From")), tokopediaSender)
}

// describeTokopediaPayments replaces the description of Tokopedia card payments with
// the order or bill details. It never moves the checkpoint; one bad email does not
// stop the others.
func (s *Service) describeTokopediaPayments(ctx context.Context, owner owners.Owner, run *runLog) error {
	if run.srv == nil {
		return nil // authorization failed; the run already records why
	}
	query := fmt.Sprintf(`after:%d from:%s (subject:"%s" OR subject:"%s")`,
		time.Now().Add(-tokopediaWindow).Unix(), tokopediaSender, tokopediaOrderPrefix, tokopediaWaterBillSearch)
	list, err := listMessages(run.srv, "me", query)
	if err != nil {
		return fmt.Errorf("list Tokopedia emails: %w", err)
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
			return fmt.Errorf("fetch Tokopedia email %s: %w", m.Id, err)
		}
		if isTokopediaEmail(msg) {
			msgs = append(msgs, msg)
		}
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].InternalDate < msgs[j].InternalDate })

	for _, msg := range msgs {
		id, err := s.describeTokopediaPayment(ctx, owner.ID, msg)
		if err != nil {
			logdr.Warn("Tokopedia email failed", "email_id", msg.Id, "error", err.Error())
			run.add(msg, synclog.OutcomeFailed, id, err)
			continue
		}
		if id == nil {
			logdr.Info("No transaction for this Tokopedia email yet", "email_id", msg.Id)
			continue
		}
		run.add(msg, synclog.OutcomeImported, id, nil)
	}
	return nil
}

// describeTokopediaPayment returns the updated transaction's id, or nil when none matches.
func (s *Service) describeTokopediaPayment(ctx context.Context, ownerID int, msg *gmail.Message) (*int64, error) {
	body, err := findHTMLBody(msg.Payload)
	if err != nil {
		return nil, fmt.Errorf("decode Tokopedia email: %w", err)
	}
	lines, err := htmlTextLines(body)
	if err != nil {
		return nil, fmt.Errorf("read Tokopedia email: %w", err)
	}
	var payment tokopediaPayment
	if isTokopediaWaterBill(msg) {
		payment, err = parseTokopediaWaterBill(lines)
	} else {
		payment, err = parseTokopediaOrder(lines, time.UnixMilli(msg.InternalDate))
	}
	if err != nil {
		return nil, err
	}
	found, err := s.transactionService.DescribeExpense(ctx, ownerID, tokopediaCardMerchant,
		payment.amount, payment.from, payment.to, payment.description)
	if err != nil || found == 0 {
		return nil, err
	}
	id := int64(found)
	if err := s.processedGmailRepository.RecordSuccess(ownerID, msg.Id, msg.InternalDate, &id); err != nil {
		return &id, fmt.Errorf("transaction %d described but email not recorded: %w", id, err)
	}
	return &id, nil
}

// htmlTextLines returns the visible text nodes of an HTML document in order,
// with whitespace collapsed and empty ones left out.
func htmlTextLines(htmlContent string) ([]string, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlContent))
	if err != nil {
		return nil, err
	}
	var lines []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "head" || n.Data == "style" || n.Data == "script") {
			return
		}
		if n.Type == html.TextNode {
			if text := strings.Join(strings.Fields(n.Data), " "); text != "" {
				lines = append(lines, text)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range doc.Nodes {
		walk(n)
	}
	return lines, nil
}

// parseTokopediaOrder reads a "Pesanan Selesai" email: the shop after "Toko:",
// each item (the line before its "1 x" line) and "Total belanja".
func parseTokopediaOrder(lines []string, emailAt time.Time) (tokopediaPayment, error) {
	var p tokopediaPayment
	var shops, items []string
	var total string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case line == "Toko:" && i+1 < len(lines):
			i++
			shops = append(shops, lines[i])
		case len(shops) > 0 && i > 0 && tokopediaQuantityPattern.MatchString(line):
			name := lines[i-1]
			if q := tokopediaQuantityPattern.FindStringSubmatch(line)[1]; q != "1" {
				name += " (" + q + "x)"
			}
			items = append(items, name)
		case line == "Total belanja" && i+1 < len(lines):
			total = lines[i+1]
		}
		if total != "" {
			break // the rest are recommendations
		}
	}
	if len(items) == 0 {
		return p, fmt.Errorf("no items found in Tokopedia email")
	}
	amount, err := tokopediaAmount(total)
	if err != nil {
		return p, err
	}
	p.amount = amount
	p.to = emailAt
	p.from = emailAt.Add(-tokopediaWindow)
	p.description = fitDescription(strings.Join(items, "; "), " - Toko: "+strings.Join(shops, ", "))
	return p, nil
}

// parseTokopediaWaterBill reads the label/value pairs of a water bill email.
// The customer's name, address and number are left out of the description.
func parseTokopediaWaterBill(lines []string) (tokopediaPayment, error) {
	var p tokopediaPayment
	var paidAt, company, period, total string
	for i := 0; i+1 < len(lines); i++ {
		switch lines[i] {
		case "Tanggal":
			paidAt = lines[i+1]
		case "Nama PAM":
			company = lines[i+1]
		case "Rincian Tagihan :":
			period = lines[i+1]
		case "Total Bayar":
			total = lines[i+1]
		}
	}
	amount, err := tokopediaAmount(total)
	if err != nil {
		return p, err
	}
	date, err := time.Parse(layoutTokopediaWaterBill, prerequisiteParseDate(paidAt))
	if err != nil {
		return p, fmt.Errorf("invalid Tokopedia payment date: %w", err)
	}
	if company == "" {
		return p, fmt.Errorf("no water company found in Tokopedia email")
	}
	p.amount = amount
	p.from, p.to = date, date
	desc := "Tagihan Air PDAM " + company
	if period != "" {
		desc += " - " + period
	}
	p.description = fitDescription(desc, "")
	return p, nil
}

// tokopediaAmount turns "Rp124.649" into "124649".
func tokopediaAmount(text string) (string, error) {
	m := shopeeAmountPattern.FindStringSubmatch(text)
	if m == nil {
		return "", fmt.Errorf("invalid Tokopedia total %q", text)
	}
	return strings.NewReplacer(",", "", ".", "").Replace(m[1]), nil
}
