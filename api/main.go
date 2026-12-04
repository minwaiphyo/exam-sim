package main

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"log"
	"net/http"
	"os"
	"time"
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
			log.Fatal("Could not connect to local PostgreSQL")
		}
		defer db.Close()

		auth := localAuth{db: db}
		mux.HandleFunc("POST /api/auth/signup", auth.signup)
		mux.HandleFunc("POST /api/auth/login", auth.login)
	}

	addr := os.Getenv("EXAMSIM_API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("ExamSim API listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{\"status\":\"ok\"}\n")
}
