//go:build integration

package ledger

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taxdome/internal/db"
)

// newPool creates an empty, migrated database on the server named by
// TEST_DATABASE_URL and returns a pool on it.
func newPool(t *testing.T) *pgxpool.Pool {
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
	cfg := admin.Config().ConnConfig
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
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestFirmsOrderedByID(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	// Rows inserted out of order must still come back by id.
	if _, err := pool.Exec(ctx, `INSERT INTO firms (id, name, balance_cents, uuid) VALUES (0, 'Zero', 7, 'u0')`); err != nil {
		t.Fatal(err)
	}
	firms, err := New(pool).Firms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(firms) != 4 {
		t.Fatalf("got %d firms, want 4", len(firms))
	}
	for i, id := range []int{0, 1, 2, 3} {
		if firms[i].ID != id {
			t.Fatalf("firms[%d].ID = %d, want %d", i, firms[i].ID, id)
		}
	}
	if firms[1].Name != "Pinecrest CPA Group" || firms[1].BalanceCents != 5000000 {
		t.Fatalf("firms[1] = %+v", firms[1])
	}
}

func TestPaymentsEmptyIsNotNil(t *testing.T) {
	got, err := New(newPool(t)).Payments(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want empty non-nil slice", got)
	}
}

func TestPaymentsNewest50(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description)
SELECT 1, 2, g, 'n' || g FROM generate_series(1, 60) g`); err != nil {
		t.Fatal(err)
	}
	got, err := New(pool).Payments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != RecentPaymentsLimit {
		t.Fatalf("got %d payments, want %d", len(got), RecentPaymentsLimit)
	}
	for i, p := range got {
		if want := int64(60 - i); p.ID != want {
			t.Fatalf("payments[%d].ID = %d, want %d", i, p.ID, want)
		}
	}
	if got[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("created_at not UTC: %v", got[0].CreatedAt.Location())
	}
}
