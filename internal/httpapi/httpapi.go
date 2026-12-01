// Package httpapi holds the HTTP handlers and the router.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path"
	"time"
)

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

const pingTimeout = 2 * time.Second

const internalErrorBody = `{"error":"internal error"}`

type errorBody struct {
	Error string `json:"error"`
}

// responder writes every response, so all of them share one content type and
// one error shape. It holds the logger for failures it cannot report to the
// client.
type responder struct{ log *slog.Logger }

// New builds the router. Unknown paths and wrong methods get JSON errors too.
// A path that is not in clean form is answered with a JSON 404 before the mux
// sees it, because the mux would reply with its own HTML redirect.
func New(db Pinger, log *slog.Logger) http.Handler {
	rs := responder{log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", rs.health(db))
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
