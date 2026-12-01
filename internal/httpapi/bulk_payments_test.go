package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"taxdome/internal/bulkpay"
	"taxdome/internal/payreq"
)

type fakePayer struct {
	err   error
	calls int
	got   *payreq.Request
}

func (f *fakePayer) Execute(_ context.Context, req *payreq.Request) error {
	f.calls++
	f.got = req
	return f.err
}

const (
	payerUUID = "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41"
	payeeUUID = "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10"
)

func reqBody(payer, payee string) string {
	return fmt.Sprintf(`{"payer_firm_uuid":%q,"payments":[{"amount":"1200.75","payee_firm_uuid":%q,"description":"d"}]}`, payer, payee)
}

func post(t *testing.T, p Payer, body string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var logs strings.Builder
	h := New(fakeDB{}, p, &fakeLister{}, slog.New(slog.NewTextHandler(&logs, nil)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/bulk_payments", strings.NewReader(body)))
	return rec, logs.String()
}

func TestBulkPayments(t *testing.T) {
	huge := strings.Repeat("a", MaxBodyBytes+1)
	tests := []struct {
		name       string
		body       string
		payErr     error
		wantStatus int
		wantBody   string
		wantCalls  int
	}{
		{"created", reqBody(payerUUID, payeeUUID), nil, 201, `{"status":"created"}`, 1},
		{"malformed json", `{`, nil, 400, `{"error":"body must be a single JSON object"}`, 0},
		{"invalid utf-8", "\xff", nil, 400, `{"error":"body must be valid UTF-8"}`, 0},
		{"malformed field", strings.Replace(reqBody(payerUUID, payeeUUID), "1200.75", "1.234", 1), nil, 400,
			`{"error":"payments[0].amount must be a positive decimal with at most 2 decimal places"}`, 0},
		{"too large", huge, nil, 413, `{"error":"request body too large"}`, 0},
		{"self payment", reqBody(payerUUID, strings.ToUpper(payerUUID)), nil, 422, `{"error":"a firm cannot pay itself"}`, 0},
		{"unknown firm", reqBody(payerUUID, payeeUUID), &bulkpay.UnknownFirmError{UUID: payeeUUID}, 422,
			`{"error":"unknown firm: ` + payeeUUID + `"}`, 1},
		{"insufficient funds", reqBody(payerUUID, payeeUUID), bulkpay.ErrInsufficientFunds, 422, `{"error":"insufficient funds"}`, 1},
		{"balance overflow", reqBody(payerUUID, payeeUUID), fmt.Errorf("wrapped: %w", bulkpay.ErrBalanceOverflow), 422,
			`{"error":"payee balance would exceed the allowed maximum"}`, 1},
		{"timeout", reqBody(payerUUID, payeeUUID), fmt.Errorf("wrapped: %w", bulkpay.ErrTimeout), 503, `{"error":"request timed out"}`, 1},
		{"internal error", reqBody(payerUUID, payeeUUID), errors.New("pq: relation firms secret detail"), 500, `{"error":"internal error"}`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &fakePayer{err: tt.payErr}
			rec, logs := post(t, p, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("content type = %q", ct)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Fatalf("body = %q, want %q", got, tt.wantBody)
			}
			if p.calls != tt.wantCalls {
				t.Fatalf("Execute calls = %d, want %d", p.calls, tt.wantCalls)
			}
			if tt.wantStatus == 500 {
				if strings.Contains(rec.Body.String(), "secret") || !strings.Contains(logs, "secret detail") {
					t.Fatalf("cause must be logged and not sent; body %q logs %q", rec.Body, logs)
				}
			}
		})
	}
}

func TestBulkPaymentsPassesParsedRequest(t *testing.T) {
	p := &fakePayer{}
	post(t, p, reqBody(strings.ToUpper(payerUUID), payeeUUID))
	if p.got == nil || p.got.PayerUUID != payerUUID || p.got.TotalCents != 120075 {
		t.Fatalf("got %+v", p.got)
	}
}

func TestBulkPaymentsBodyLimitBoundary(t *testing.T) {
	// A body of exactly MaxBodyBytes is read in full; it is then rejected by
	// the parser as malformed, not by the size limit.
	rec, _ := post(t, &fakePayer{}, strings.Repeat(" ", MaxBodyBytes))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestBulkPaymentsWrongMethod(t *testing.T) {
	h := New(fakeDB{}, &fakePayer{}, &fakeLister{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(m, "/bulk_payments", nil))
		if rec.Code != 405 || rec.Header().Get("Allow") != "POST" ||
			rec.Header().Get("Content-Type") != "application/json" ||
			strings.TrimSpace(rec.Body.String()) != `{"error":"method not allowed"}` {
			t.Fatalf("%s: status %d allow %q body %q", m, rec.Code, rec.Header().Get("Allow"), rec.Body)
		}
	}
}

func TestBulkPaymentsOrigin(t *testing.T) {
	const refused = `{"error":"cross-origin request refused"}`
	tests := []struct {
		name       string
		origins    []string // nil: no Origin header
		wantStatus int
	}{
		{"no origin", nil, 201},
		{"same host and port", []string{"http://example.test:8080"}, 201},
		{"same host other case", []string{"http://EXAMPLE.test:8080"}, 201},
		{"other scheme same host", []string{"https://example.test:8080"}, 201},
		{"other host", []string{"http://evil.example"}, 403},
		{"other port", []string{"http://example.test:9999"}, 403},
		{"missing port", []string{"http://example.test"}, 403},
		{"null", []string{"null"}, 403},
		{"empty", []string{""}, 403},
		{"no host", []string{"http://"}, 403},
		{"no scheme", []string{"example.test:8080/x"}, 403},
		{"path after host", []string{"http://example.test:8080/x"}, 403},
		{"userinfo", []string{"http://evil.example@example.test:8080"}, 403},
		{"two headers", []string{"http://example.test:8080", "http://example.test:8080"}, 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs strings.Builder
			p := &fakePayer{}
			h := New(fakeDB{}, p, &fakeLister{}, slog.New(slog.NewTextHandler(&logs, nil)))
			req := httptest.NewRequest("POST", "http://example.test:8080/bulk_payments", strings.NewReader(reqBody(payerUUID, payeeUUID)))
			if tt.origins != nil {
				req.Header["Origin"] = tt.origins
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus != 403 {
				return
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("content type = %q", ct)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != refused {
				t.Fatalf("body = %q, want %q", got, refused)
			}
			if p.calls != 0 {
				t.Fatalf("Execute calls = %d, want 0", p.calls)
			}
			if !strings.Contains(logs.String(), "level=WARN") || strings.Contains(logs.String(), "level=ERROR") {
				t.Fatalf("want a Warn and no Error log, got %q", logs.String())
			}
		})
	}
}
