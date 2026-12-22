package api

import (
	"context"
	"database/sql"
	"embed"
	"log"
	"net/http"

	"drfin/app/accountgroups"
	"drfin/app/accounts"
	"drfin/app/assets"
	"drfin/app/bucketlist"
	"drfin/app/categories"
	"drfin/app/categoryrules"
	"drfin/app/dashboard"
	"drfin/app/gmail"
	"drfin/app/lastemail"
	"drfin/app/owners"
	"drfin/app/processedgmail"
	"drfin/app/receivables"
	"drfin/app/reports"
	"drfin/app/schedule"
	"drfin/app/shared/renderer"
	"drfin/app/synclog"
	"drfin/app/transactions"
	"drfin/app/transactiontypes"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

var tmplFS embed.FS

type APIServer struct {
	db   *sql.DB
	addr string
}

func NewAPIServer(db *sql.DB, addr string) *APIServer {
	return &APIServer{
		db:   db,
		addr: addr,
	}
}

func DRFINHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Retrieve the X-Request-ID header if it exists
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			// If not provided, generate a new UUID
			requestID = uuid.New().String()
		}

		// Log the request ID
		log.Printf("Request ID: %s", requestID)

		// Add the request ID to the request's context
		ctx := r.Context()
		ctx = context.WithValue(ctx, "requestID", requestID)
		r = r.WithContext(ctx)

		// Continue with the next handler
		next.ServeHTTP(w, r)
	})
}

func (apis *APIServer) Run() error {
	log.Println("Starting Application DRFIN...")

	router := mux.NewRouter()
	router.Use(DRFINHandler)

	rend := renderer.NewRenderer("./app")

	log.Println("Assigning handlers...")
	// Initialize categories
	categoryRepository := categories.NewRepository(apis.db)
	categoryService := categories.NewService(categoryRepository)
	categoryHandler := categories.NewHandler(categoryService)

	// Initialize accountsGroups
	accountgroupsRepository := accountgroups.NewRepository(apis.db)
	accountgroupsService := accountgroups.NewService(accountgroupsRepository)
	accountgroupsHandler := accountgroups.NewHandler(accountgroupsService)

	// Initialize Transaction Types
	transactiontypesRepository := transactiontypes.NewRepository(apis.db)
	transactiontypesService := transactiontypes.NewService(transactiontypesRepository)
	transactiontypesHandler := transactiontypes.NewHandler(transactiontypesService)

	// Initialize Accounts
	accountsRepository := accounts.NewRepository(apis.db)
	accountsService := accounts.NewService(accountsRepository)
	accountsHandler := accounts.NewHandler(accountsService, rend)

	// Initialize Receivables
	receivablesRepository := receivables.NewRepository(apis.db)
	receivablesHandler := receivables.NewHandler(receivablesRepository, accountsService)

	// Initialize Assets
	assetsRepository := assets.NewRepository(apis.db)
	assetsService := assets.NewService(assetsRepository)
	assetsHandler := assets.NewHandler(assetsService)

	// Initialize Bucket List
	bucketlistHandler := bucketlist.NewHandler(bucketlist.NewService(bucketlist.NewRepository(apis.db), assetsService))

	// Initialize Transactions
	transactionsRepository := transactions.NewRepository(apis.db)
	transactionsService := transactions.NewService(transactionsRepository, accountsRepository, transactiontypesRepository, categoryRepository, receivablesRepository, assetsRepository)
	transactionsHandler := transactions.NewHandler(transactionsService)

	// Initialize last email
	lastEmailRepository := lastemail.NewRepository(apis.db)

	// Initialize processed gmail
	processedGmailRepository := processedgmail.NewRepository(apis.db)

	// Initialize Gmail
	ownersRepository := owners.NewRepository(apis.db)
	categoryrulesRepository := categoryrules.NewRepository(apis.db)
	gmailService := gmail.NewService(transactionsService, accountsService, lastEmailRepository, processedGmailRepository, ownersRepository, categoryrulesRepository, synclog.NewRepository(apis.db))
	gmailHandler := gmail.NewHandler(gmailService)

	// Initialize Category Rules
	categoryrulesService := categoryrules.NewService(categoryrulesRepository, categoryService, transactionsService)
	categoryrulesHandler := categoryrules.NewHandler(categoryrulesService)

	// Initialize Schedule (Google Calendar import)
	scheduleHandler := schedule.NewHandler(schedule.NewService(schedule.NewRepository(apis.db), ownersRepository), rend)

	// Initialize Reports (Google Sheets expense report)
	reportsHandler := reports.NewHandler(reports.NewService(reports.NewRepository(apis.db)))

	dashboardHandler := dashboard.NewHandler(accountsService, transactionsService, categoryService, transactiontypesService, ownersRepository, categoryrulesService, rend)

	// Register routes with specific methods (GET, POST, PUT, DELETE)
	categoryHandler.RegisterHandler(router)
	accountgroupsHandler.RegisterHandler(router)
	accountsHandler.RegisterHandler(router)
	transactiontypesHandler.RegisterHandler(router)
	transactionsHandler.RegisterHandler(router)
	receivablesHandler.RegisterHandler(router)
	assetsHandler.RegisterHandler(router)
	gmailHandler.RegisterHandler(router)
	categoryrulesHandler.RegisterHandler(router)
	scheduleHandler.RegisterHandler(router)
	bucketlistHandler.RegisterHandler(router)
	reportsHandler.RegisterHandler(router)
	dashboardHandler.RegisterHandler(router)

	// Serve static files via router
	router.PathPrefix("/static/").Handler(
		http.StripPrefix("/static/", http.FileServer(http.Dir("app/static"))),
	)
	log.Println("DRFIN Application Started...")

	// Start the HTTP server with the specified address and router
	err := http.ListenAndServe(apis.addr, router)
	return err
}
