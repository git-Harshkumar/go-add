package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPgStoreInsertAdd runs against a real Postgres. Set TEST_DATABASE_URL to
// a database this test may create tables in, for example:
//
//	TEST_DATABASE_URL=postgres://addapp:addapp@127.0.0.1:5432/addapp go test ./...
func TestPgStoreInsertAdd(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set, skipping the real-database test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	schema, err := os.ReadFile("migrations/0001_create_additions.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := pool.Exec(ctx, string(schema)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}

	store := &PgStore{pool: pool}

	// 0.1 + 0.2 must come back as 0.3, not 0.30000000000000004: the sum is
	// computed in numeric by Postgres, not in binary floating point.
	row, err := store.InsertAdd(ctx, 0.1, 0.2)
	if err != nil {
		t.Fatalf("InsertAdd: %v", err)
	}
	if row.Result != 0.3 {
		t.Fatalf("result = %v, want 0.3", row.Result)
	}
	if row.ID == 0 {
		t.Fatal("no id returned")
	}

	var storedA, storedB, storedResult string
	err = pool.QueryRow(ctx,
		`SELECT a::text, b::text, result::text FROM additions WHERE id = $1`, row.ID,
	).Scan(&storedA, &storedB, &storedResult)
	if err != nil {
		t.Fatalf("read back row: %v", err)
	}
	if storedA != "0.1000000000" || storedB != "0.2000000000" || storedResult != "0.3000000000" {
		t.Fatalf("stored row = %s, %s, %s; want 0.1000000000, 0.2000000000, 0.3000000000",
			storedA, storedB, storedResult)
	}

	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// A failed write must come back as an error, not a zero-value row.
	deadCtx, deadCancel := context.WithCancel(ctx)
	deadCancel()
	if _, err := store.InsertAdd(deadCtx, 1, 2); err == nil {
		t.Fatal("InsertAdd with a cancelled context returned no error")
	}
}
