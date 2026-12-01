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
		{"double slash", "GET", "//health", nil, 404, `{"error":"not found"}`, ""},
		{"trailing slash", "GET", "/health/", nil, 404, `{"error":"not found"}`, ""},
		{"dot segments", "GET", "/health/../x", nil, 404, `{"error":"not found"}`, ""},
		{"wrong method", "POST", "/health", nil, 405, `{"error":"method not allowed"}`, "GET"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(fakeDB{err: tt.dbErr}, &fakePayer{}, &fakeLister{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func TestWriteJSONMarshalFailure(t *testing.T) {
	var logs strings.Builder
	rs := responder{log: slog.New(slog.NewTextHandler(&logs, nil))}
	rec := httptest.NewRecorder()
	rs.writeJSON(rec, 200, map[string]any{"bad": make(chan int)})
	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type = %q", ct)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != internalErrorBody {
		t.Fatalf("body = %q, want %q", got, internalErrorBody)
	}
	if !strings.Contains(logs.String(), "encode response") {
		t.Fatalf("marshal error not logged: %q", logs.String())
	}
}
