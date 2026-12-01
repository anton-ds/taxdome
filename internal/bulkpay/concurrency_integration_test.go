//go:build integration

package bulkpay

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"taxdome/internal/payreq"
)

// runBound is how long a concurrent test may take in total. A stuck lock must
// fail the test, not hang it.
const runBound = 2 * time.Minute

// deadlockTracer counts statements that PostgreSQL aborted with a deadlock
// (SQLSTATE 40P01). It is a pgx query tracer installed on every connection of
// every test instance, so it sees the error the moment the driver receives it,
// including a deadlock that the retry in Execute would hide. It does not rely
// on pg_stat_database, which lags behind.
type deadlockTracer struct{ n atomic.Int64 }

func (*deadlockTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (d *deadlockTracer) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	var pgErr *pgconn.PgError
	if errors.As(data.Err, &pgErr) && pgErr.Code == "40P01" {
		d.n.Add(1)
	}
}

// instances opens n separate pools, each with its own connections, like n
// application instances on one database. The tracer counts their deadlocks.
func instances(t *testing.T, url string, n int) ([]*Service, *deadlockTracer) {
	t.Helper()
	tracer := &deadlockTracer{}
	var out []*Service
	for i := 0; i < n; i++ {
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		cfg.ConnConfig.Tracer = tracer
		p, err := pgxpool.NewWithConfig(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		out = append(out, New(p, testDeadline))
	}
	return out, tracer
}

type outcome struct{ accepted, rejected int64 }

// runWorkers starts workers goroutines together; each sends perWorker
// requests made by gen through one of the instances. Any error other than
// success or insufficient funds is reported and counts as neither.
func runWorkers(t *testing.T, svcs []*Service, workers, perWorker int,
	gen func(rng *rand.Rand) *payreq.Request) outcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runBound)
	defer cancel()
	var accepted, rejected atomic.Int64
	var wg sync.WaitGroup
	startGate := make(chan struct{})
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(w)))
			svc := svcs[w%len(svcs)]
			<-startGate
			for i := 0; i < perWorker; i++ {
				switch err := svc.Execute(ctx, gen(rng)); {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, ErrInsufficientFunds):
					rejected.Add(1)
				default:
					t.Errorf("unexpected Execute error: %v", err)
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	close(startGate)
	select {
	case <-done:
	case <-time.After(runBound):
		t.Fatalf("workers did not finish within %v", runBound)
	}
	return outcome{accepted.Load(), rejected.Load()}
}

// checkInvariants asserts what must hold after any run: no negative balance
// (M-I1), a constant sum (M-I2), each balance equal to its start plus the
// committed rows of payments, and no deadlock seen by the driver.
func checkInvariants(t *testing.T, pool *pgxpool.Pool, start map[int32]int64, tracer *deadlockTracer) {
	t.Helper()
	ctx := context.Background()
	var startSum, endSum int64
	for _, b := range start {
		startSum += b
	}
	for id, b := range balances(t, pool) {
		if b < 0 {
			t.Errorf("firm %d balance %d is negative", id, b)
		}
		endSum += b
	}
	if endSum != startSum {
		t.Errorf("sum of balances %d -> %d", startSum, endSum)
	}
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
	if n := tracer.n.Load(); n != 0 {
		t.Errorf("%d deadlocks (40P01) occurred; a retry may have hidden them", n)
	}
}

func req(payer string, payments ...payreq.Payment) *payreq.Request {
	r := &payreq.Request{PayerUUID: payer, Payments: payments}
	for _, p := range payments {
		r.TotalCents += p.AmountCents
	}
	return r
}

func pay(payee string, cents int64) payreq.Payment {
	return payreq.Payment{PayeeUUID: payee, AmountCents: cents, Description: "c"}
}

// TestConcurrentOpposingTransfers has firms A and B pay each other at the same
// time, the classic deadlock pattern for per-row locking in request order.
// Both have enough money for every request, so each must succeed.
func TestConcurrentOpposingTransfers(t *testing.T) {
	pool, url := newDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "UPDATE firms SET balance_cents = 1000000 WHERE id IN (1, 2)"); err != nil {
		t.Fatal(err)
	}
	start := balances(t, pool)
	svcs, tracer := instances(t, url, 4)
	const workers, perWorker = 40, 10 // 400 requests, half each way
	var seq atomic.Int64
	out := runWorkers(t, svcs, workers, perWorker, func(rng *rand.Rand) *payreq.Request {
		payer, payee := pinecrest, lopez
		if seq.Add(1)%2 == 0 {
			payer, payee = lopez, pinecrest
		}
		return req(payer, pay(payee, int64(1+rng.Intn(100))))
	})
	if out.accepted != workers*perWorker || out.rejected != 0 {
		t.Errorf("accepted=%d rejected=%d, want every one of %d accepted", out.accepted, out.rejected, workers*perWorker)
	}
	checkInvariants(t, pool, start, tracer)
	if n := paymentCount(t, pool); int64(n) != out.accepted {
		t.Errorf("payments = %d for %d accepted requests of one payment each", n, out.accepted)
	}
}

// TestConcurrentOverlappingFirms sends random requests among five firms from
// several instances at once. Payers and payees swap roles between requests, so
// the lock sets overlap in opposite orders. Both outcomes must occur.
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
	svcs, tracer := instances(t, url, 4)
	out := runWorkers(t, svcs, 24, 25, randomRequest(uuids, 4, 60000))
	if out.accepted == 0 || out.rejected == 0 {
		t.Errorf("accepted=%d rejected=%d: the run exercised only one outcome", out.accepted, out.rejected)
	}
	checkInvariants(t, pool, start, tracer)
	if n := paymentCount(t, pool); int64(n) < out.accepted {
		t.Errorf("payments = %d for %d accepted requests", n, out.accepted)
	}
}

// TestConcurrentManyFirms does the same among 30 firms with up to 8 payees per
// request, so a firm is payer in some requests and payee in others, and the
// lock sets overlap partially in many different ways.
func TestConcurrentManyFirms(t *testing.T) {
	ctx := context.Background()
	pool, url := newDB(t)
	uuids := []string{pinecrest, lopez, nair}
	for i := 4; i <= 30; i++ {
		u := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		if _, err := pool.Exec(ctx, "INSERT INTO firms (id, name, balance_cents, uuid) VALUES ($1, 'many', 200000, $2)", i, u); err != nil {
			t.Fatal(err)
		}
		uuids = append(uuids, u)
	}
	start := balances(t, pool)
	svcs, tracer := instances(t, url, 6)
	out := runWorkers(t, svcs, 36, 25, randomRequest(uuids, 8, 40000))
	if out.accepted == 0 {
		t.Errorf("no request was accepted (rejected=%d)", out.rejected)
	}
	checkInvariants(t, pool, start, tracer)
	if n := paymentCount(t, pool); int64(n) < out.accepted {
		t.Errorf("payments = %d for %d accepted requests", n, out.accepted)
	}
}

// randomRequest picks a payer and 1..maxPayees payees (repeats allowed, never
// the payer) among uuids, each payment 1..maxCents cents.
func randomRequest(uuids []string, maxPayees int, maxCents int) func(*rand.Rand) *payreq.Request {
	return func(rng *rand.Rand) *payreq.Request {
		payer := rng.Intn(len(uuids))
		var ps []payreq.Payment
		for k := 1 + rng.Intn(maxPayees); k > 0; k-- {
			payee := (payer + 1 + rng.Intn(len(uuids)-1)) % len(uuids)
			ps = append(ps, pay(uuids[payee], int64(1+rng.Intn(maxCents))))
		}
		return req(uuids[payer], ps...)
	}
}

// TestExecuteDeadline holds the payer's row from another connection; Execute
// must give up with ErrTimeout and change nothing.
func TestExecuteDeadline(t *testing.T) {
	ctx := context.Background()
	pool, _ := newDB(t)
	before := balances(t, pool)

	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT 1 FROM firms WHERE id = 1 FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	begin := time.Now()
	err = New(pool, 300*time.Millisecond).Execute(ctx, parse(t, sample))
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the cause context.DeadlineExceeded in the chain", err)
	}
	if d := time.Since(begin); d > 10*time.Second {
		t.Errorf("Execute took %v with a 300ms deadline", d)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for id, b := range balances(t, pool) {
		if b != before[id] {
			t.Errorf("firm %d balance %d -> %d", id, before[id], b)
		}
	}
	if n := paymentCount(t, pool); n != 0 {
		t.Errorf("payments = %d, want 0", n)
	}
	// The lock is free again: the same request now succeeds.
	if err := New(pool, testDeadline).Execute(ctx, parse(t, sample)); err != nil {
		t.Fatalf("after the lock was released: %v", err)
	}
}

// TestWrongTotalIsInternalError: a request whose TotalCents is not the sum of
// its payments is refused before any write.
func TestWrongTotalIsInternalError(t *testing.T) {
	pool, _ := newDB(t)
	r := parse(t, sample)
	r.TotalCents--
	err := New(pool, testDeadline).Execute(context.Background(), r)
	if err == nil || isDomain(err) || errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want an internal error", err)
	}
	want := map[int32]int64{1: 5000000, 2: 50000, 3: 200000}
	for id, b := range balances(t, pool) {
		if b != want[id] {
			t.Errorf("firm %d balance = %d, want %d", id, b, want[id])
		}
	}
	if n := paymentCount(t, pool); n != 0 {
		t.Errorf("payments = %d, want 0", n)
	}
}

// TestDeadlockTracerSeesDeadlock proves the detector used above works: two
// transactions lock two firms in opposite order, and the tracer must count the
// deadlock PostgreSQL reports.
func TestDeadlockTracerSeesDeadlock(t *testing.T) {
	ctx := context.Background()
	_, url := newDB(t)
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	tracer := &deadlockTracer{}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	lock := func(tx pgx.Tx, id int) error {
		_, err := tx.Exec(ctx, "SELECT 1 FROM firms WHERE id = $1 FOR UPDATE", id)
		return err
	}
	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback(ctx) }()
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	if err := lock(tx1, 1); err != nil {
		t.Fatal(err)
	}
	if err := lock(tx2, 2); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 1)
	go func() { errs <- lock(tx1, 2) }()
	time.Sleep(300 * time.Millisecond) // let tx1 start waiting; only the order of events, not a result, depends on it
	err2 := lock(tx2, 1)
	_ = tx2.Rollback(ctx)
	err1 := <-errs
	if err1 == nil && err2 == nil {
		t.Fatal("no deadlock was raised")
	}
	if n := tracer.n.Load(); n != 1 {
		t.Fatalf("tracer counted %d deadlocks, want 1", n)
	}
}
