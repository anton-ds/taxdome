package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"taxdome/internal/ledger"
)

type fakeLister struct {
	firms    []ledger.Firm
	payments []ledger.Payment
	err      error
}

func (f *fakeLister) Firms(context.Context) ([]ledger.Firm, error)       { return f.firms, f.err }
func (f *fakeLister) Payments(context.Context) ([]ledger.Payment, error) { return f.payments, f.err }

func serve(t *testing.T, l Lister, method, path string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var logs strings.Builder
	h := New(fakeDB{}, &fakePayer{}, l, slog.New(slog.NewTextHandler(&logs, nil)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec, logs.String()
}

func TestListEndpoints(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 15, 30, 0, time.UTC)
	l := &fakeLister{
		firms:    []ledger.Firm{{ID: 1, Name: "Pinecrest", UUID: "u1", BalanceCents: 5000000}},
		payments: []ledger.Payment{{ID: 9, PayerFirmID: 1, PayeeFirmID: 2, AmountCents: 120075, Description: "d", CreatedAt: at}},
	}
	tests := []struct {
		name, path, want string
		lister           *fakeLister
	}{
		{"firms", "/firms", `{"firms":[{"id":1,"name":"Pinecrest","uuid":"u1","balance_cents":5000000}]}`, l},
		{"payments", "/payments",
			`{"payments":[{"id":9,"payer_firm_id":1,"payee_firm_id":2,"amount_cents":120075,"description":"d","created_at":"2026-12-01T00:15:30Z"}]}`, l},
		{"payments empty", "/payments", `{"payments":[]}`, &fakeLister{payments: []ledger.Payment{}}},
		{"firms empty", "/firms", `{"firms":[]}`, &fakeLister{firms: []ledger.Firm{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, _ := serve(t, tt.lister, "GET", tt.path)
			if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("status %d type %q", rec.Code, rec.Header().Get("Content-Type"))
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.want {
				t.Fatalf("body = %s\nwant   %s", got, tt.want)
			}
		})
	}
}

func TestListEndpointsDatabaseFailure(t *testing.T) {
	for _, path := range []string{"/firms", "/payments"} {
		rec, logs := serve(t, &fakeLister{err: errors.New("pq: relation secret detail")}, "GET", path)
		if rec.Code != 500 || rec.Header().Get("Content-Type") != "application/json" ||
			strings.TrimSpace(rec.Body.String()) != `{"error":"internal error"}` {
			t.Fatalf("%s: status %d body %q", path, rec.Code, rec.Body)
		}
		if !strings.Contains(logs, "secret detail") {
			t.Fatalf("%s: cause not logged: %q", path, logs)
		}
	}
}

func TestListEndpointsWrongMethod(t *testing.T) {
	for _, path := range []string{"/firms", "/payments"} {
		for _, m := range []string{"POST", "PUT", "DELETE"} {
			rec, _ := serve(t, &fakeLister{}, m, path)
			if rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" ||
				rec.Header().Get("Content-Type") != "application/json" ||
				strings.TrimSpace(rec.Body.String()) != `{"error":"method not allowed"}` {
				t.Fatalf("%s %s: status %d allow %q body %q", m, path, rec.Code, rec.Header().Get("Allow"), rec.Body)
			}
		}
	}
}

func TestPage(t *testing.T) {
	rec, _ := serve(t, &fakeLister{}, "GET", "/")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("content type = %q", ct)
	}
	if v := rec.Header().Get("X-Content-Type-Options"); v != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", v)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "connect-src 'self'", "base-uri 'none'", "form-action 'none'", "frame-ancestors 'none'", "script-src 'sha256-", "style-src 'sha256-"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("CSP allows unsafe-inline: %q", csp)
	}
	body := rec.Body.String()
	for _, want := range []string{"<h2>Firms</h2>", "<h2>Bulk payment</h2>", "<h2>Recent payments</h2>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
}

func TestPageCSPMatchesEmbeddedBlocks(t *testing.T) {
	csp, err := pageCSP(string(indexHTML))
	if err != nil {
		t.Fatal(err)
	}
	script, _ := inlineBlock(string(indexHTML), "script")
	style, _ := inlineBlock(string(indexHTML), "style")
	if !strings.Contains(csp, "script-src "+sha256Source(script)+";") || !strings.Contains(csp, "style-src "+sha256Source(style)+";") {
		t.Fatalf("CSP %q does not carry the block hashes", csp)
	}
	if _, err := pageCSP("<script>a</script><script>b</script><style>c</style>"); err == nil {
		t.Fatal("two script elements must be rejected")
	}
}

func TestPageHeadAndWrongMethod(t *testing.T) {
	rec, _ := serve(t, &fakeLister{}, "HEAD", "/")
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: status %d, %d body bytes", rec.Code, rec.Body.Len())
	}
	rec, _ = serve(t, &fakeLister{}, "POST", "/")
	if rec.Code != 405 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("POST /: status %d type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestPageScriptAvoidsHTMLSinks(t *testing.T) {
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(string(indexHTML), bad) {
			t.Fatalf("page contains %q", bad)
		}
	}
}

func TestUnknownPathStillJSON404(t *testing.T) {
	for _, path := range []string{"/nope", "/index.html", "/firms/1"} {
		rec, _ := serve(t, &fakeLister{}, "GET", path)
		if rec.Code != 404 || rec.Header().Get("Content-Type") != "application/json" ||
			strings.TrimSpace(rec.Body.String()) != `{"error":"not found"}` {
			t.Fatalf("%s: status %d type %q body %q", path, rec.Code, rec.Header().Get("Content-Type"), rec.Body)
		}
	}
}
