package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PgStore is the real Store. The sum is computed by Postgres from the same
// numeric values it stores, so the number the caller sees is the number that
// was written.
type PgStore struct {
	pool *pgxpool.Pool
}

const insertAddSQL = `
INSERT INTO additions (a, b, result)
VALUES ($1::numeric, $2::numeric, $1::numeric + $2::numeric)
RETURNING id, a::text, b::text, result::text, created_at`

// InsertAdd writes the row and returns it. Any failure is returned to the
// caller; nothing is written and no result is produced.
func (s *PgStore) InsertAdd(ctx context.Context, a, b float64) (Addition, error) {
	var (
		row        Addition
		aText      string
		bText      string
		resultText string
	)

	err := s.pool.QueryRow(ctx, insertAddSQL, numericArg(a), numericArg(b)).
		Scan(&row.ID, &aText, &bText, &resultText, &row.CreatedAt)
	if err != nil {
		return Addition{}, fmt.Errorf("insert addition: %w", err)
	}

	if row.A, err = strconv.ParseFloat(aText, 64); err != nil {
		return Addition{}, fmt.Errorf("parse a: %w", err)
	}
	if row.B, err = strconv.ParseFloat(bText, 64); err != nil {
		return Addition{}, fmt.Errorf("parse b: %w", err)
	}
	if row.Result, err = strconv.ParseFloat(resultText, 64); err != nil {
		return Addition{}, fmt.Errorf("parse result: %w", err)
	}
	return row, nil
}

// Ping checks the database connection, for /healthz.
func (s *PgStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// numericArg renders a float as a plain decimal string so Postgres does the
// arithmetic in numeric instead of binary floating point.
func numericArg(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
