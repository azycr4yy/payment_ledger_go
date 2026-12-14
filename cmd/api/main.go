package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/azycr4yy/payment_ledger_go/internal/httpapi"
	"github.com/azycr4yy/payment_ledger_go/internal/store"
)

func main() {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	addr := ":" + port

	pool, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		log.Fatalf("create pool: %v", err)
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("ping database: %v", err)
	}

	st := store.New(pool)
	srv := httpapi.NewServer(st)

	log.Println("listening on", addr)
	err = http.ListenAndServe(addr, srv.Routes())
	log.Fatal(err)
}
