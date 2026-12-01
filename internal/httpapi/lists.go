package httpapi

import (
	"context"
	"net/http"

	"taxdome/internal/ledger"
)

// Lister reads the data shown by GET /firms and GET /payments.
type Lister interface {
	Firms(ctx context.Context) ([]ledger.Firm, error)
	Payments(ctx context.Context) ([]ledger.Payment, error)
}

func (rs responder) firms(l Lister) http.HandlerFunc {
	return rs.list(func(ctx context.Context) (any, error) {
		firms, err := l.Firms(ctx)
		return map[string]any{"firms": firms}, err
	}, "firms")
}

func (rs responder) payments(l Lister) http.HandlerFunc {
	return rs.list(func(ctx context.Context) (any, error) {
		payments, err := l.Payments(ctx)
		return map[string]any{"payments": payments}, err
	}, "payments")
}

// list is the shared thin handler of the two read endpoints.
func (rs responder) list(read func(context.Context) (any, error), what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			rs.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		body, err := read(r.Context())
		if err != nil {
			rs.log.Error("list "+what+": read failed", "err", err)
			rs.writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		rs.writeJSON(w, http.StatusOK, body)
	}
}
