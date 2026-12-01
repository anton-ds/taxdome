// Package httpapi holds the HTTP handlers and the router.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"taxdome/internal/bulkpay"
	"taxdome/internal/payreq"
)

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Payer executes a validated bulk payment request.
type Payer interface {
	Execute(ctx context.Context, req *payreq.Request) error
}

// MaxBodyBytes is the largest accepted request body (4 MiB).
const MaxBodyBytes = 4194304

const pingTimeout = 2 * time.Second

const internalErrorBody = `{"error":"internal error"}`

type errorBody struct {
	Error string `json:"error"`
}

// responder writes every response, so all of them share one content type and
// one error shape. It holds the logger for failures it cannot report to the
// client.
type responder struct{ log *slog.Logger }

// New builds the router: the page on "/", the two read endpoints, health and
// bulk payments. Unknown paths and wrong methods get JSON errors too.
// A path that is not in clean form is answered with a JSON 404 before the mux
// sees it, because the mux would reply with its own HTML redirect.
func New(db Pinger, pay Payer, lister Lister, log *slog.Logger) http.Handler {
	rs := responder{log: log}
	csp, err := pageCSP(string(indexHTML))
	if err != nil {
		// The page is embedded at build time; a bad one is a programming error.
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", rs.page(csp))
	mux.HandleFunc("/firms", rs.firms(lister))
	mux.HandleFunc("/payments", rs.payments(lister))
	mux.HandleFunc("/health", rs.health(db))
	mux.HandleFunc("/bulk_payments", rs.bulkPayments(pay))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		rs.writeError(w, http.StatusNotFound, "not found")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Clean(r.URL.Path) != r.URL.Path {
			rs.writeError(w, http.StatusNotFound, "not found")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (rs responder) health(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			rs.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			rs.log.Error("health: database ping failed", "err", err)
			rs.writeError(w, http.StatusServiceUnavailable, "service unavailable")
			return
		}
		rs.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func (rs responder) bulkPayments(pay Payer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			rs.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !sameOrigin(r) {
			rs.log.Warn("bulk_payments: cross-origin request refused",
				"origin", r.Header.Values("Origin"), "host", r.Host)
			rs.writeError(w, http.StatusForbidden, "cross-origin request refused")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				rs.writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			rs.log.Warn("bulk_payments: read body", "err", err)
			rs.writeError(w, http.StatusBadRequest, "could not read request body")
			return
		}
		req, err := payreq.Parse(body)
		if err == nil {
			err = pay.Execute(r.Context(), req)
		}
		if err != nil {
			status, msg := rs.mapError(err)
			rs.writeError(w, status, msg)
			return
		}
		rs.writeJSON(w, http.StatusCreated, map[string]string{"status": "created"})
	}
}

// sameOrigin reports whether the request may go on: it has no Origin header,
// or exactly one whose host and port equal the Host header (case-insensitive,
// scheme ignored, no default ports added). Origin: null, an empty value,
// several headers and anything that is not scheme://host[:port] are refused.
// It stops a page on another origin from posting through a visitor's browser;
// it is not authentication.
func sameOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	if len(origins) > 1 {
		return false
	}
	scheme, authority, ok := strings.Cut(origins[0], "://")
	if !ok || !validScheme(scheme) || authority == "" ||
		strings.ContainsAny(authority, "/?#@\\ \t") {
		return false
	}
	return strings.EqualFold(authority, r.Host)
}

// validScheme follows RFC 3986: a letter, then letters, digits, "+", "-", ".".
func validScheme(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

// mapError is the one place where domain errors become status codes and
// client messages. Anything it does not know is logged and answered with a
// generic 500 (H-6).
func (rs responder) mapError(err error) (int, string) {
	var unknown *bulkpay.UnknownFirmError
	switch {
	case errors.Is(err, payreq.ErrMalformed):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, payreq.ErrUnprocessable):
		return http.StatusUnprocessableEntity, "a firm cannot pay itself"
	case errors.As(err, &unknown):
		return http.StatusUnprocessableEntity, unknown.Error()
	case errors.Is(err, bulkpay.ErrInsufficientFunds):
		return http.StatusUnprocessableEntity, "insufficient funds"
	case errors.Is(err, bulkpay.ErrTimeout):
		rs.log.Warn("bulk_payments: timed out", "err", err)
		return http.StatusServiceUnavailable, "request timed out"
	case errors.Is(err, bulkpay.ErrBalanceOverflow):
		return http.StatusUnprocessableEntity, "payee balance would exceed the allowed maximum"
	}
	rs.log.Error("bulk_payments: failed", "err", err)
	return http.StatusInternalServerError, "internal error"
}

func (rs responder) writeError(w http.ResponseWriter, status int, msg string) {
	rs.writeJSON(w, status, errorBody{Error: msg})
}

// writeJSON marshals before touching the response, so a value that cannot be
// encoded becomes a generic 500 instead of a truncated body with status 200.
func (rs responder) writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		rs.log.Error("encode response", "err", err)
		status = http.StatusInternalServerError
		b = []byte(internalErrorBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(b, '\n')); err != nil {
		// Usually the client went away; nothing more can be sent.
		rs.log.Warn("write response", "err", err)
	}
}
