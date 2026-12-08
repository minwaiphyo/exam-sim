package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/minwaiphyo/exam-sim/api/db"
)

func main() {
	if err := migrate(); err != nil {
		log.Fatalf("Database migration failed: %v", err)
	}
	log.Print("Database migrations are up to date")
}

func migrate() error {
	conn, err := sql.Open("pgx", "")
	if err != nil {
		return err
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return db.Migrate(ctx, conn)
}
