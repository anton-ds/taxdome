//go:build integration

package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newDB creates an empty database on the server named by TEST_DATABASE_URL
// (a URL for any database of that server) and returns a pool on it.
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test`")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg := admin.Config().ConnConfig.Copy()
	cfg.Database = name
	pool, err := pgxpool.New(ctx, fmt.Sprintf("postgres://%s:%s@%s:%d/%s", cfg.User, cfg.Password, cfg.Host, cfg.Port, name))
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close()
	})
	return pool
}

func TestMigrateSeedsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE firms SET balance_cents = 4999999 WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var n int
	var bal int64
	if err := pool.QueryRow(ctx, "SELECT count(*), max(balance_cents) FILTER (WHERE id = 1) FROM firms").Scan(&n, &bal); err != nil {
		t.Fatal(err)
	}
	if n != 3 || bal != 4999999 {
		t.Fatalf("firms = %d, balance of 1 = %d; want 3 and 4999999", n, bal)
	}
}

func TestMigrateConcurrent(t *testing.T) {
	ctx := context.Background()
	pool := newDB(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- Migrate(ctx, pool)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migrate: %v", err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM firms").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("firms = %d, want 3", n)
	}
}

func TestSchemaConstraints(t *testing.T) {
	ctx := context.Background()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const (
		notNull = "23502"
		fk      = "23503"
		unique  = "23505"
		check   = "23514"
	)
	tests := []struct {
		name string
		sql  string
		code string
	}{
		{"negative balance", "UPDATE firms SET balance_cents = -1 WHERE id = 1", check},
		{"null firm name", "INSERT INTO firms (id, name, balance_cents, uuid) VALUES (9, NULL, 0, gen_random_uuid()::text)", notNull},
		{"null firm balance", "INSERT INTO firms (id, name, balance_cents, uuid) VALUES (9, 'x', NULL, gen_random_uuid()::text)", notNull},
		{"duplicate uuid", "INSERT INTO firms (id, name, balance_cents, uuid) VALUES (9, 'x', 0, '3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41')", unique},
		{"duplicate firm id", "INSERT INTO firms (id, name, balance_cents, uuid) VALUES (1, 'x', 0, gen_random_uuid()::text)", unique},
		{"payment to self", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 1, 100, 'x')", check},
		{"zero amount", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 0, 'x')", check},
		{"negative amount", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, -5, 'x')", check},
		{"unknown payer", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (99, 2, 100, 'x')", fk},
		{"unknown payee", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 99, 100, 'x')", fk},
		{"null description", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, NULL)", notNull},
		{"description of 501 ASCII characters", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, repeat('a', 501))", check},
		{"description of 501 multi-byte characters", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, repeat('я', 501))", check},
		{"null amount", "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, NULL, 'x')", notNull},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tt.code {
				t.Fatalf("err = %v, want SQLSTATE %s", err, tt.code)
			}
		})
	}

	// A valid payment is accepted and gets created_at and an id from the database.
	var id int64
	var created time.Time
	err := pool.QueryRow(ctx, "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, 'ok') RETURNING id, created_at").Scan(&id, &created)
	if err != nil || id == 0 || created.IsZero() {
		t.Fatalf("valid payment: id=%d created=%v err=%v", id, created, err)
	}
}

func TestDescriptionLimitCountsCharacters(t *testing.T) {
	ctx := context.Background()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	// 500 two-byte characters are 1000 bytes: only a character limit accepts them.
	for _, c := range []string{"a", "я"} {
		_, err := pool.Exec(ctx, "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, repeat($1, 500))", c)
		if err != nil {
			t.Fatalf("500 x %q: %v", c, err)
		}
	}
}

func TestColumnTypes(t *testing.T) {
	ctx := context.Background()
	pool := newDB(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ table, column, want string }{
		{"firms", "uuid", "text"},
		{"payments", "id", "bigint"},
	}
	for _, tt := range tests {
		var got string
		err := pool.QueryRow(ctx, "SELECT data_type FROM information_schema.columns WHERE table_name = $1 AND column_name = $2", tt.table, tt.column).Scan(&got)
		if err != nil || got != tt.want {
			t.Fatalf("%s.%s = %q (err %v), want %q", tt.table, tt.column, got, err, tt.want)
		}
	}
}
