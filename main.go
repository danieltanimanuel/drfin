package main

import (
	"drfin/app/api"
	"drfin/app/db"
	"io"
	"log"
	"log/slog"
	"os"

	_ "github.com/lib/pq"

	"drfin/app/assets"
	"drfin/app/gmail"
	"drfin/app/reports"
	"drfin/app/schedule"
	"flag"
)

func main() {

	authorize := flag.Int("authorize-owner", 0, "run the Gmail OAuth flow for this owner id and exit")
	authorizeCalendar := flag.Int("authorize-calendar", 0, "run the Google Calendar (read-only) OAuth flow for this owner id and exit")
	authorizeBondCalendar := flag.Bool("authorize-bond-calendar", false, "run the OAuth flow for the shared bond reminder calendar (can edit events) and exit")
	authorizeSheets := flag.Bool("authorize-sheets", false, "run the OAuth flow for the Google Sheets expense report (files drfin creates only) and exit")
	flag.Parse()
	if *authorize > 0 {
		if err := gmail.AuthorizeOwner(*authorize); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *authorizeCalendar > 0 {
		if err := schedule.AuthorizeOwner(*authorizeCalendar); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *authorizeBondCalendar {
		if err := assets.AuthorizeBondCalendar(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *authorizeSheets {
		if err := reports.AuthorizeSheets(); err != nil {
			log.Fatal(err)
		}
		return
	}

	file, err := os.OpenFile("app.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		panic(err)
	}
	defer file.Close()

	multi := io.MultiWriter(os.Stdout, file)

	logger := slog.New(slog.NewJSONHandler(multi, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
	slog.SetDefault(logger)
	db, err := db.InitiateDatabaseConnection()
	if err != nil {
		log.Panic(err)
		return
	}
	apiServer := api.NewAPIServer(db, "localhost:8080")
	err = apiServer.Run()
	if err != nil {
		log.Panic(err)
		return
	}
}
