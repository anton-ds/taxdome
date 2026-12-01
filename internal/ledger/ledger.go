// Package ledger holds the read queries behind GET /firms and GET /payments.
// They need no transaction: each is one statement, and the page is a view, not
// a basis for decisions (money checks happen under locks in bulkpay).
package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RecentPaymentsLimit is how many payments Payments returns.
const RecentPaymentsLimit = 50

// Firm is one row of the firms table as the API shows it.
type Firm struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	UUID         string `json:"uuid"`
	BalanceCents int64  `json:"balance_cents"`
}

// Payment is one row of the payments table as the API shows it.
type Payment struct {
	ID          int64     `json:"id"`
	PayerFirmID int       `json:"payer_firm_id"`
	PayeeFirmID int       `json:"payee_firm_id"`
	AmountCents int64     `json:"amount_cents"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// Reader runs the read queries on a pool.
type Reader struct{ pool *pgxpool.Pool }

// New returns a Reader on pool.
func New(pool *pgxpool.Pool) *Reader { return &Reader{pool: pool} }

// Firms returns all firms ordered by id.
func (r *Reader) Firms(ctx context.Context) ([]Firm, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, name, uuid, balance_cents FROM firms ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("ledger: query firms: %w", err)
	}
	defer rows.Close()
	firms := []Firm{}
	for rows.Next() {
		var f Firm
		if err := rows.Scan(&f.ID, &f.Name, &f.UUID, &f.BalanceCents); err != nil {
			return nil, fmt.Errorf("ledger: scan firm: %w", err)
		}
		firms = append(firms, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: read firms: %w", err)
	}
	return firms, nil
}

// Payments returns the RecentPaymentsLimit newest payments, newest first. The
// result is never nil, so it encodes as [] when the table is empty.
func (r *Reader) Payments(ctx context.Context) ([]Payment, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, payer_firm_id, payee_firm_id, amount_cents, description, created_at
FROM payments ORDER BY id DESC LIMIT $1`, RecentPaymentsLimit)
	if err != nil {
		return nil, fmt.Errorf("ledger: query payments: %w", err)
	}
	defer rows.Close()
	payments := []Payment{}
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.PayerFirmID, &p.PayeeFirmID, &p.AmountCents, &p.Description, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("ledger: scan payment: %w", err)
		}
		p.CreatedAt = p.CreatedAt.UTC()
		payments = append(payments, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger: read payments: %w", err)
	}
	return payments, nil
}
