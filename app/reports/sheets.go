package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// The expense report is one spreadsheet that drfin creates and then updates.
// The token has the drive.file scope: it reaches only files drfin created.
const (
	clientSecretFile = "resources/drfin-secret.json"
	sheetsToken      = "tokens/sheets-report.json"
	sheetsIDFile     = "resources/sheets-report-id.txt"
	authorizeUsage   = "go run . -authorize-sheets"
	reportTitle      = "drfin expense report"
	moneyFormat      = "#,##0"
)

// ErrSheets messages are safe to show to the user.
var ErrSheets = errors.New("report not exported")

type ExportResult struct {
	URL     string `json:"url"`
	Rows    int    `json:"rows"`
	Created bool   `json:"created"`
}

type Service struct {
	repo *Repository
	mu   sync.Mutex // two clicks must not write the sheet at the same time
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func oauthConfig() (*oauth2.Config, error) {
	b, err := os.ReadFile(clientSecretFile)
	if err != nil {
		return nil, fmt.Errorf("read client secret: %w", err)
	}
	return google.ConfigFromJSON(b, sheets.DriveFileScope)
}

// AuthorizeSheets runs the interactive OAuth flow and stores the token. CLI only (see main.go).
func AuthorizeSheets() error {
	config, err := oauthConfig()
	if err != nil {
		return err
	}
	authURL := config.AuthCodeURL("", oauth2.AccessTypeOffline, oauth2.ApprovalForce)
	fmt.Printf("Sign in with the Google account that should own the expense report and open:\n%v\n", authURL)
	var code string
	fmt.Print("Enter the authorization code: ")
	if _, err := fmt.Scan(&code); err != nil {
		return err
	}
	tok, err := config.Exchange(context.Background(), code)
	if err != nil {
		return fmt.Errorf("unable to retrieve token: %w", err)
	}
	b, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	if err := os.MkdirAll("tokens", 0700); err != nil {
		return err
	}
	if err := os.WriteFile(sheetsToken, b, 0600); err != nil {
		return err
	}
	fmt.Printf("Saved token to %s\n", sheetsToken)
	return nil
}

// sheetsService builds a client from the stored token. It never prompts.
func sheetsService(ctx context.Context) (*sheets.Service, error) {
	b, err := os.ReadFile(sheetsToken)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: not authorized yet, run: %s", ErrSheets, authorizeUsage)
	}
	if err != nil {
		return nil, err
	}
	tok := &oauth2.Token{}
	if err := json.Unmarshal(b, tok); err != nil {
		return nil, fmt.Errorf("could not parse %s: %w", sheetsToken, err)
	}
	config, err := oauthConfig()
	if err != nil {
		return nil, err
	}
	return sheets.NewService(ctx, option.WithHTTPClient(config.Client(ctx, tok)))
}

// sheetsError logs a Google failure and returns a message for the user.
func sheetsError(err error) error {
	log.Printf("Sheets report: %v", err)
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) {
		return fmt.Errorf("%w: Google access expired, run: %s", ErrSheets, authorizeUsage)
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusForbidden {
		return fmt.Errorf("%w: Google refused access; check that the Google Sheets API is enabled for the drfin project", ErrSheets)
	}
	return fmt.Errorf("%w: Google Sheets could not be updated; see app.log", ErrSheets)
}

func isNotFound(err error) bool {
	var apiErr *googleapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
}

func savedID() (string, error) {
	raw, err := os.ReadFile(sheetsIDFile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf")), nil
}

// ExportToSheets writes every expense to the report, creating the spreadsheet
// on first use (or when it was deleted). Report tabs are formulas over the
// Expenses tab; the owner and period pickers keep their values between exports.
func (s *Service) ExportToSheets(ctx context.Context) (ExportResult, error) {
	var res ExportResult
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.repo.ListExpenses(ctx)
	if err != nil {
		return res, err
	}
	srv, err := sheetsService(ctx)
	if err != nil {
		return res, err
	}
	id, err := savedID()
	if err != nil {
		return res, err
	}

	var ss *sheets.Spreadsheet
	if id != "" {
		ss, err = srv.Spreadsheets.Get(id).Fields("spreadsheetId,spreadsheetUrl,sheets.properties").Context(ctx).Do()
		if isNotFound(err) {
			id, err = "", nil
		} else if err != nil {
			return res, sheetsError(err)
		}
	}
	if id == "" {
		ss, err = srv.Spreadsheets.Create(&sheets.Spreadsheet{Properties: &sheets.SpreadsheetProperties{
			Title: reportTitle, Locale: "en_US", TimeZone: "Asia/Jakarta",
		}}).Context(ctx).Do()
		if err != nil {
			return res, sheetsError(err)
		}
		id = ss.SpreadsheetId
		if err := os.WriteFile(sheetsIDFile, []byte(id+"\n"), 0600); err != nil {
			return res, err
		}
		res.Created = true
	}

	ids, added, err := ensureTabs(ctx, srv, ss)
	if err != nil {
		return res, sheetsError(err)
	}
	if err := writeExpenses(ctx, srv, id, ids["Expenses"], rows); err != nil {
		return res, sheetsError(err)
	}
	if err := writeReport(ctx, srv, id, ids, added); err != nil {
		return res, sheetsError(err)
	}

	res.URL = ss.SpreadsheetUrl
	res.Rows = len(rows)
	return res, nil
}
