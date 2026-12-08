package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"example.com/orbit/backend/internal/config"
	"example.com/orbit/backend/internal/storage/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "up" && os.Args[1] != "down") {
		fmt.Fprintln(os.Stderr, "usage: migrate up|down (down removes instance identity)")
		os.Exit(2)
	}
	c, err := config.Load(os.Getenv)
	if err != nil {
		fail()
	}
	defer clear(c.MFAEncryptionKey)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, c.DatabaseURL)
	if err != nil {
		fail()
	}
	defer pool.Close()
	if (postgres.Store{Pool: pool}).Migrate(ctx, os.Args[1] == "down") != nil {
		fail()
	}
	fmt.Println("migration completed")
}

func fail() {
	fmt.Fprintln(os.Stderr, "migration failed; verify configuration and database availability")
	os.Exit(1)
}
