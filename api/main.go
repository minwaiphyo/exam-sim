package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", health)

	if os.Getenv("EXAMSIM_LOCAL_AUTH") == "true" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		db, err := pgxpool.New(ctx, "")
		if err == nil {
			err = db.Ping(ctx)
		}
		cancel()

		if err != nil {
			log.Fatal("Could not initialize local PostgreSQL")
		}
		defer db.Close()

		secureCookies := os.Getenv("EXAMSIM_COOKIE_SECURE") == "true"
		verification, err := configureVerification(secureCookies)
		if err != nil {
			log.Fatal(err)
		}
		publicOrigin, err := passwordResetOrigin(os.Getenv("EXAMSIM_PUBLIC_ORIGIN"), secureCookies)
		if err != nil {
			log.Fatal(err)
		}
		proxies, err := parseTrustedAuthProxies(os.Getenv("EXAMSIM_TRUSTED_AUTH_PROXIES"))
		if err != nil {
			log.Fatal(err)
		}
		auth := localAuth{
			db: db, secureCookies: secureCookies, publicOrigin: publicOrigin, verification: verification,
			trustedAuthProxies: proxies, rateMetrics: &authRateMetrics{throttled: make(map[string]int)},
		}
		auth.registerRoutes(mux)
		go auth.runPasswordResetWorker(context.Background())
		go auth.runAuthRateMaintenance(context.Background())
		auth.registerDashboardRoutes(mux)
		auth.registerAttemptRoutes(mux)
		if dir := os.Getenv("EXAMSIM_PDF_DIR"); dir != "" {
			if err := auth.registerImportRoutes(mux, dir); err != nil {
				log.Fatalf("Could not initialize PDF storage: %v", err)
			}
		}
	}

	addr := os.Getenv("EXAMSIM_API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	server := &http.Server{
		Addr: addr,
		// Reject cross-origin browser writes, including login and logout requests.
		Handler:           http.NewCrossOriginProtection().Handler(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("ExamSim API listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{\"status\":\"ok\"}\n")
}
