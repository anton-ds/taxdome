//go:build integration

package bulkpay

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taxdome/internal/db"
	"taxdome/internal/payreq"
)

const (
	pinecrest = "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41" // firm 1
	lopez     = "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10" // firm 2
	nair      = "e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25" // firm 3
)

// newDB creates an empty database on the server named by TEST_DATABASE_URL,
// applies the schema and seed, and returns a pool on it plus its URL.
func newDB(t *testing.T) (*pgxpool.Pool, string) {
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
	url := fmt.Sprintf("postgres://%s:%s@%s:%d/%s", cfg.User, cfg.Password, cfg.Host, cfg.Port, name)
	pool, err := pgxpool.New(ctx, url)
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
	return pool, url
}

func parse(t *testing.T, body string) *payreq.Request {
	t.Helper()
	req, err := payreq.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func balances(t *testing.T, pool *pgxpool.Pool) map[int32]int64 {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT id, balance_cents FROM firms ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int32]int64{}
	for rows.Next() {
		var id int32
		var b int64
		if err := rows.Scan(&id, &b); err != nil {
			t.Fatal(err)
		}
		out[id] = b
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func paymentCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM payments").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const sample = `{"payer_firm_uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","payments":[` +
	`{"amount":"6250","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Quarterly tax filing"},` +
	`{"amount":"5800.5","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Advisory retainer"},` +
	`{"amount":"1200.75","payee_firm_uuid":"8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10","description":"Bookkeeping cleanup, 3 clients"}]}`

func TestSampleRequest(t *testing.T) {
	ctx := context.Background()
	pool, _ := newDB(t)
	if err := New(pool).Execute(ctx, parse(t, sample)); err != nil {
		t.Fatal(err)
	}
	want := map[int32]int64{1: 3674875, 2: 170075, 3: 1405050}
	for id, b := range balances(t, pool) {
		if b != want[id] {
			t.Errorf("firm %d balance = %d, want %d", id, b, want[id])
		}
	}
	rows, err := pool.Query(ctx, "SELECT payer_firm_id, payee_firm_id, amount_cents, description FROM payments ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var payer, payee int32
		var amount int64
		var desc string
		if err := rows.Scan(&payer, &payee, &amount, &desc); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d|%d|%d|%s", payer, payee, amount, desc))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantRows := []string{"1|3|625000|Quarterly tax filing", "1|3|580050|Advisory retainer", "1|2|120075|Bookkeeping cleanup, 3 clients"}
	if fmt.Sprint(got) != fmt.Sprint(wantRows) {
		t.Fatalf("payments = %q, want %q", got, wantRows)
	}
}

func TestSamePayeeCreditedTheSum(t *testing.T) {
	pool, _ := newDB(t)
	body := fmt.Sprintf(`{"payer_firm_uuid":%q,"payments":[`+
		`{"amount":"1.01","payee_firm_uuid":%q,"description":"a"},`+
		`{"amount":"2.02","payee_firm_uuid":%q,"description":"b"},`+
		`{"amount":"3.03","payee_firm_uuid":%q,"description":"c"}]}`, pinecrest, lopez, lopez, lopez)
	if err := New(pool).Execute(context.Background(), parse(t, body)); err != nil {
		t.Fatal(err)
	}
	b := balances(t, pool)
	if b[1] != 5000000-606 || b[2] != 50000+606 || b[3] != 200000 {
		t.Fatalf("balances = %v", b)
	}
	if n := paymentCount(t, pool); n != 3 {
		t.Fatalf("payments = %d, want 3", n)
	}
}

func TestRejectionsChangeNothing(t *testing.T) {
	ctx := context.Background()
	pool, _ := newDB(t)
	// Put Lopez 100 cents below the int64 limit.
	if _, err := pool.Exec(ctx, "UPDATE firms SET balance_cents = $1 WHERE id = 2", int64(math.MaxInt64)-100); err != nil {
		t.Fatal(err)
	}
	// Two payments: one cent to first, then amount to second.
	pay := func(payer, first, second, amount string) string {
		return fmt.Sprintf(`{"payer_firm_uuid":%q,"payments":[`+
			`{"amount":"0.01","payee_firm_uuid":%q,"description":"ok"},`+
			`{"amount":%q,"payee_firm_uuid":%q,"description":"x"}]}`, payer, first, amount, second)
	}
	const missing = "00000000-0000-4000-8000-000000000000"
	// Nair holds 200000 cents.
	tests := []struct {
		name string
		body string
		is   error
	}{
		{"insufficient funds", pay(nair, pinecrest, pinecrest, "5000"), ErrInsufficientFunds},
		{"one cent above the balance", pay(nair, pinecrest, pinecrest, "2000"), ErrInsufficientFunds},
		{"unknown payee", pay(pinecrest, nair, missing, "1"), ErrUnknownFirm},
		{"unknown payer", pay(missing, nair, pinecrest, "1"), ErrUnknownFirm},
		// Lopez sits 100 cents below the int64 limit, so 1.01 overflows it.
		{"balance overflow", pay(pinecrest, nair, lopez, "1.01"), ErrBalanceOverflow},
	}
	before := balances(t, pool)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.body
			err := New(pool).Execute(ctx, parse(t, body))
			if !errors.Is(err, tt.is) {
				t.Fatalf("err = %v, want %v", err, tt.is)
			}
			after := balances(t, pool)
			for id, b := range before {
				if after[id] != b {
					t.Errorf("firm %d balance %d -> %d", id, b, after[id])
				}
			}
			if n := paymentCount(t, pool); n != 0 {
				t.Errorf("payments = %d, want 0", n)
			}
		})
	}
}

func TestUnknownFirmNamesTheUUID(t *testing.T) {
	pool, _ := newDB(t)
	const missing = "00000000-0000-4000-8000-000000000000"
	body := fmt.Sprintf(`{"payer_firm_uuid":%q,"payments":[{"amount":"1","payee_firm_uuid":%q,"description":""}]}`, pinecrest, missing)
	err := New(pool).Execute(context.Background(), parse(t, body))
	var u *UnknownFirmError
	if !errors.As(err, &u) || u.UUID != missing {
		t.Fatalf("err = %v", err)
	}
}

// instances opens n separate pools, each with its own connections, like n
// application instances on one database.
func instances(t *testing.T, url string, n int) []*Service {
	t.Helper()
	var out []*Service
	for i := 0; i < n; i++ {
		p, err := pgxpool.New(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		out = append(out, New(p))
	}
	return out
}

// TestConcurrentOverlappingFirms sends random requests among five firms from
// several instances at once. Payers and payees swap roles between requests, so
// the lock sets overlap in opposite orders. It asserts invariants only.
func TestConcurrentOverlappingFirms(t *testing.T) {
	ctx := context.Background()
	pool, url := newDB(t)
	extra := []string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"}
	for i, u := range extra {
		if _, err := pool.Exec(ctx, "INSERT INTO firms (id, name, balance_cents, uuid) VALUES ($1, $2, 100000, $3)", 4+i, "extra", u); err != nil {
			t.Fatal(err)
		}
	}
	uuids := append([]string{pinecrest, lopez, nair}, extra...)
	start := balances(t, pool)
	var startSum int64
	for _, b := range start {
		startSum += b
	}

	svcs := instances(t, url, 4)
	const workers, perWorker = 24, 25
	var accepted, rejected, failed int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w)))
			svc := svcs[w%len(svcs)]
			for i := 0; i < perWorker; i++ {
				payer := rng.Intn(len(uuids))
				req := &payreq.Request{PayerUUID: uuids[payer]}
				for k := 1 + rng.Intn(4); k > 0; k-- {
					payee := (payer + 1 + rng.Intn(len(uuids)-1)) % len(uuids)
					cents := int64(1 + rng.Intn(60000))
					req.Payments = append(req.Payments, payreq.Payment{PayeeUUID: uuids[payee], AmountCents: cents, Description: "c"})
					req.TotalCents += cents
				}
				err := svc.Execute(ctx, req)
				mu.Lock()
				switch {
				case err == nil:
					accepted++
				case errors.Is(err, ErrInsufficientFunds):
					rejected++
				default:
					failed++
					t.Errorf("unexpected error: %v", err)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if accepted == 0 || rejected == 0 {
		t.Logf("accepted=%d rejected=%d (the run exercised only one outcome)", accepted, rejected)
	}
	end := balances(t, pool)
	var endSum int64
	for id, b := range end {
		if b < 0 {
			t.Errorf("firm %d balance %d is negative", id, b)
		}
		endSum += b
	}
	if endSum != startSum {
		t.Errorf("sum of balances %d -> %d", startSum, endSum)
	}
	// Each balance equals its start plus the payments that reached the table.
	rows, err := pool.Query(ctx, `
SELECT f.id, f.balance_cents - COALESCE((SELECT sum(amount_cents) FROM payments WHERE payee_firm_id = f.id), 0)
                             + COALESCE((SELECT sum(amount_cents) FROM payments WHERE payer_firm_id = f.id), 0)
FROM firms f ORDER BY f.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int32
		var derived int64
		if err := rows.Scan(&id, &derived); err != nil {
			t.Fatal(err)
		}
		if derived != start[id] {
			t.Errorf("firm %d: balance minus payments = %d, start was %d", id, derived, start[id])
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if failed == 0 && accepted > 0 {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM payments").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n < int(accepted) {
			t.Errorf("payments = %d for %d accepted requests", n, accepted)
		}
	}
}

// TestConcurrentSamePayer sends identical requests from one payer that can
// afford exactly three of them; no other money flows into it.
func TestConcurrentSamePayer(t *testing.T) {
	ctx := context.Background()
	pool, url := newDB(t)
	// Pinecrest: 13251.25 per request, 3 affordable out of 5000000 / 1325125.
	req := parse(t, sample)
	svcs := instances(t, url, 4)
	const n = 20
	results := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- svcs[i%len(svcs)].Execute(ctx, req)
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrInsufficientFunds):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if max := int(5000000 / req.TotalCents); accepted > max || accepted != 3 {
		t.Fatalf("accepted = %d, want 3 (the payer affords %d)", accepted, max)
	}
	b := balances(t, pool)
	if b[1] != 5000000-3*1325125 || b[1] < 0 || b[1]+b[2]+b[3] != 5250000 {
		t.Fatalf("balances = %v", b)
	}
	if n := paymentCount(t, pool); n != 9 {
		t.Fatalf("payments = %d, want 9", n)
	}
}
