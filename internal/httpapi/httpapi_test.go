package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func TestRoutes(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		dbErr      error
		wantStatus int
		wantBody   string
		wantAllow  string
	}{
		{"health ok", "GET", "/health", nil, 200, `{"status":"ok"}`, ""},
		{"health db down", "GET", "/health", errors.New("dial tcp 10.0.0.1:5432: refused"), 503, `{"error":"service unavailable"}`, ""},
		{"unknown path", "GET", "/nope", nil, 404, `{"error":"not found"}`, ""},
		{"wrong method", "POST", "/health", nil, 405, `{"error":"method not allowed"}`, "GET"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(fakeDB{err: tt.dbErr}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("content type = %q", ct)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Fatalf("body = %q, want %q", got, tt.wantBody)
			}
			if a := rec.Header().Get("Allow"); a != tt.wantAllow {
				t.Fatalf("Allow = %q, want %q", a, tt.wantAllow)
			}
		})
	}
}
