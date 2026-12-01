// Package bulkpay executes a validated bulk payment request against
// PostgreSQL in one transaction.
package bulkpay

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"taxdome/internal/payreq"
)

// MaxAttempts is the total number of tries of the transaction when it fails
// with a serialization failure or a deadlock.
const MaxAttempts = 3

var (
	// ErrInsufficientFunds: the payer's locked balance is below the total.
	ErrInsufficientFunds = errors.New("insufficient funds")
	// ErrBalanceOverflow: a credit would push a payee past the int64 range.
	ErrBalanceOverflow = errors.New("balance overflow")
	// ErrUnknownFirm matches every *UnknownFirmError.
	ErrUnknownFirm = errors.New("unknown firm")
)

// UnknownFirmError says which uuid of the request matched no firm.
type UnknownFirmError struct{ UUID string }

func (e *UnknownFirmError) Error() string { return "unknown firm: " + e.UUID }

// Is makes errors.Is(err, ErrUnknownFirm) work.
func (e *UnknownFirmError) Is(target error) bool { return target == ErrUnknownFirm }

// Service runs bulk payments. It keeps no state besides the pool, so any
// number of instances can serve the same database.
type Service struct{ pool *pgxpool.Pool }

// New returns a Service on pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Execute applies req atomically. A domain failure is returned as
// ErrInsufficientFunds, ErrBalanceOverflow or an *UnknownFirmError and leaves
// the database unchanged. Any other error is an internal failure.
func (s *Service) Execute(ctx context.Context, req *payreq.Request) error {
	return retry(ctx, MaxAttempts, func() error { return s.attempt(ctx, req) })
}

// retry runs fn up to attempts times in total, repeating only after a
// serialization failure (40001) or a deadlock (40P01) (PG-8).
func retry(ctx context.Context, attempts int, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil || !retryable(err) {
			return err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return fmt.Errorf("bulkpay: giving up after %d attempts: %w", attempts, err)
}

func retryable(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

type firm struct {
	id      int32
	balance int64
}

func (s *Service) attempt(ctx context.Context, req *payreq.Request) error {
	// Everything that needs no database is prepared before the transaction
	// begins (PG-3).
	uuids := distinctUUIDs(req)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("bulkpay: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit

	// One statement locks every firm in id order (PG-4), so two requests that
	// share firms queue up in the same order and cannot deadlock.
	rows, err := tx.Query(ctx,
		`SELECT id, uuid, balance_cents FROM firms WHERE uuid = ANY($1) ORDER BY id FOR UPDATE`, uuids)
	if err != nil {
		return fmt.Errorf("bulkpay: lock firms: %w", err)
	}
	firms := make(map[string]firm, len(uuids))
	var order []string // uuids by ascending id
	for rows.Next() {
		var f firm
		var uuid string
		if err := rows.Scan(&f.id, &uuid, &f.balance); err != nil {
			rows.Close()
			return fmt.Errorf("bulkpay: scan firm: %w", err)
		}
		firms[uuid] = f
		order = append(order, uuid)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("bulkpay: lock firms: %w", err)
	}

	// From here on only the locked values are used (PG-5, M-6).
	for _, u := range uuids {
		if _, ok := firms[u]; !ok {
			return &UnknownFirmError{UUID: u}
		}
	}
	payer := firms[req.PayerUUID]
	if payer.balance < req.TotalCents {
		return ErrInsufficientFunds
	}
	credits := make(map[string]int64, len(uuids))
	for _, p := range req.Payments {
		credits[p.PayeeUUID] += p.AmountCents // the sum is at most TotalCents
	}
	for u, c := range credits {
		if firms[u].balance > math.MaxInt64-c {
			return ErrBalanceOverflow
		}
	}

	// One insert for all payments, in request order. The identity ids follow
	// the order of ord.
	n := len(req.Payments)
	payees := make([]int32, n)
	amounts := make([]int64, n)
	descs := make([]string, n)
	for i, p := range req.Payments {
		payees[i], amounts[i], descs[i] = firms[p.PayeeUUID].id, p.AmountCents, p.Description
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description)
SELECT $1, t.payee, t.amount, t.descr
FROM unnest($2::int[], $3::bigint[], $4::text[]) WITH ORDINALITY AS t(payee, amount, descr, ord)
ORDER BY t.ord`, payer.id, payees, amounts, descs); err != nil {
		return fmt.Errorf("bulkpay: insert payments: %w", err)
	}

	// One update for every balance: the payer loses the total, each payee
	// gains the sum of its payments.
	ids := make([]int32, 0, len(order))
	deltas := make([]int64, 0, len(order))
	for _, u := range order {
		ids = append(ids, firms[u].id)
		if u == req.PayerUUID {
			deltas = append(deltas, -req.TotalCents)
		} else {
			deltas = append(deltas, credits[u])
		}
	}
	if _, err := tx.Exec(ctx, `
UPDATE firms f SET balance_cents = f.balance_cents + d.delta
FROM unnest($1::int[], $2::bigint[]) AS d(id, delta)
WHERE f.id = d.id`, ids, deltas); err != nil {
		return fmt.Errorf("bulkpay: update balances: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("bulkpay: commit: %w", err)
	}
	return nil
}

// distinctUUIDs lists the payer, then each payee once, in request order.
func distinctUUIDs(req *payreq.Request) []string {
	seen := map[string]bool{req.PayerUUID: true}
	out := []string{req.PayerUUID}
	for _, p := range req.Payments {
		if !seen[p.PayeeUUID] {
			seen[p.PayeeUUID] = true
			out = append(out, p.PayeeUUID)
		}
	}
	return out
}
