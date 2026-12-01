package payreq

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const (
	payer = "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41"
	lopez = "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10"
	nair  = "e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25"
)

func pay(amount, payee, desc string) string {
	return fmt.Sprintf(`{"amount":%s,"payee_firm_uuid":%s,"description":%s}`, amount, payee, desc)
}

func q(s string) string { return `"` + s + `"` }

func body(payerJSON string, payments ...string) string {
	return fmt.Sprintf(`{"payer_firm_uuid":%s,"payments":[%s]}`, payerJSON, strings.Join(payments, ","))
}

func one(amount string) string { return body(q(payer), pay(q(amount), q(lopez), q("d"))) }

func kindOf(err error) string {
	switch {
	case errors.Is(err, ErrMalformed) && errors.Is(err, ErrUnprocessable):
		return "both"
	case errors.Is(err, ErrMalformed):
		return "malformed"
	case errors.Is(err, ErrUnprocessable):
		return "unprocessable"
	case err == nil:
		return "none"
	}
	return "other"
}

func TestSampleRequest(t *testing.T) {
	in := body(q(payer),
		pay(q("6250"), q(nair), q("Annual filing")),
		pay(q("5800.5"), q(nair), q("Audit support")),
		pay(q("1200.75"), q(lopez), q("Bookkeeping cleanup, 3 clients")))
	req, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{625000, 580050, 120075}
	if len(req.Payments) != 3 {
		t.Fatalf("got %d payments", len(req.Payments))
	}
	for i, c := range want {
		if req.Payments[i].AmountCents != c {
			t.Errorf("payment %d = %d, want %d", i, req.Payments[i].AmountCents, c)
		}
	}
	if req.TotalCents != 1325125 {
		t.Errorf("total = %d, want 1325125", req.TotalCents)
	}
	if req.PayerUUID != payer || req.Payments[2].PayeeUUID != lopez || req.Payments[2].Description != "Bookkeeping cleanup, 3 clients" {
		t.Errorf("unexpected fields: %+v", req)
	}
}

func TestSelfPaymentMixedCase(t *testing.T) {
	in := body(q("3F1C9A2E-7B4D-4C1E-9A55-2D8E6F0B7C41"), pay(q("1"), q(payer), q("x")))
	_, err := Parse([]byte(in))
	if !errors.Is(err, ErrUnprocessable) || errors.Is(err, ErrMalformed) {
		t.Fatalf("err = %v, want unprocessable", err)
	}
}

func TestSelfPayment(t *testing.T) {
	tests := []struct {
		name, in, kind, msg string
	}{
		{"same case", body(q(payer), pay(q("1"), q(lopez), q("")), pay(q("1"), q(payer), q(""))), "unprocessable", "payments[1].payee_firm_uuid"},
		{"payee upper", body(q(payer), pay(q("1"), q(strings.ToUpper(payer)), q(""))), "unprocessable", "payments[0]"},
		{"malformed wins", body(q(payer), pay(q("1"), q(payer), q("")), pay(q("0"), q(lopez), q(""))), "malformed", "payments[1].amount"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.in))
			if kindOf(err) != tt.kind {
				t.Fatalf("kind = %s (%v), want %s", kindOf(err), err, tt.kind)
			}
			if !strings.Contains(err.Error(), tt.msg) {
				t.Fatalf("message %q lacks %q", err, tt.msg)
			}
		})
	}
}

func TestAmountAccepted(t *testing.T) {
	tests := []struct {
		in   string
		want int64
	}{
		{"300", 30000}, {"5800.5", 580050}, {"1200.75", 120075}, {"0.50", 50},
		{"007", 700}, {"0.01", 1}, {"0.5", 50}, {"1.0", 100},
		{"92233720368547758.07", 9223372036854775807},
		{"000000000000000000000000000001", 100},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			req, err := Parse([]byte(one(tt.in)))
			if err != nil {
				t.Fatal(err)
			}
			if got := req.Payments[0].AmountCents; got != tt.want {
				t.Fatalf("cents = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAmountRejected(t *testing.T) {
	for _, in := range []string{
		"", "5.", ".5", "1.234", "-1", "+1", "1e3", " 1", "1 ", "1,5", "٣", "1.٣", "0x10", "1..5", "1.5.5", "NaN", ".",
		"0", "0.0", "0.00", "000",
		"92233720368547758.08", "92233720368547759", "99999999999999999999999999", "92233720368547758.99",
	} {
		t.Run(in, func(t *testing.T) {
			_, err := Parse([]byte(one(in)))
			if kindOf(err) != "malformed" {
				t.Fatalf("kind = %s (%v), want malformed", kindOf(err), err)
			}
			if !strings.Contains(err.Error(), "payments[0].amount") {
				t.Fatalf("message %q does not name the field", err)
			}
		})
	}
}

func TestTotalOverflow(t *testing.T) {
	big := pay(q("92233720368547758.07"), q(lopez), q(""))
	_, err := Parse([]byte(body(q(payer), big, big)))
	if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "total") {
		t.Fatalf("err = %v", err)
	}
	// Total exactly at the limit is fine.
	req, err := Parse([]byte(body(q(payer),
		pay(q("92233720368547758.06"), q(lopez), q("")), pay(q("0.01"), q(lopez), q("")))))
	if err != nil || req.TotalCents != 9223372036854775807 {
		t.Fatalf("req = %+v, err = %v", req, err)
	}
}

func TestUUIDs(t *testing.T) {
	good := []string{payer, strings.ToUpper(payer), "3F1c9A2e-7b4d-4C1e-9a55-2d8E6f0b7c41"}
	for _, u := range good {
		req, err := Parse([]byte(body(q(u), pay(q("1"), q(lopez), q("")))))
		if err != nil || req.PayerUUID != payer {
			t.Errorf("%q: req=%+v err=%v", u, req, err)
		}
		req, err = Parse([]byte(body(q(payer), pay(q("1"), q(strings.ToUpper(lopez)), q("")))))
		if err != nil || req.Payments[0].PayeeUUID != lopez {
			t.Errorf("payee upper: req=%+v err=%v", req, err)
		}
	}
	bad := []string{
		"", "{" + payer + "}", "urn:uuid:" + payer, strings.ReplaceAll(payer, "-", ""),
		" " + payer, payer + " ", payer[:35], payer + "0", "3f1c9a2e_7b4d-4c1e-9a55-2d8e6f0b7c41",
		"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c4g", "3f1c9a2e7-b4d-4c1e-9a55-2d8e6f0b7c41",
		"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c4é",
	}
	for _, u := range bad {
		t.Run(u, func(t *testing.T) {
			_, err := Parse([]byte(body(q(u), pay(q("1"), q(lopez), q("")))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payer_firm_uuid") {
				t.Errorf("payer: %v", err)
			}
			_, err = Parse([]byte(body(q(payer), pay(q("1"), q(u), q("")))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments[0].payee_firm_uuid") {
				t.Errorf("payee: %v", err)
			}
		})
	}
}

func TestDescription(t *testing.T) {
	tests := []struct {
		name string
		desc string // JSON literal
		ok   bool
	}{
		{"empty", `""`, true},
		{"500 runes", q(strings.Repeat("я", 500)), true},
		{"501 runes", q(strings.Repeat("я", 501)), false},
		{"500 emoji", q(strings.Repeat("😀", 500)), true},
		{"501 ascii", q(strings.Repeat("a", 501)), false},
		{"NUL escape", `"a\u0000b"`, false},
		{"other control", `"a\u0001b\n"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(body(q(payer), pay(q("1"), q(lopez), tt.desc))))
			if tt.ok && err != nil {
				t.Fatal(err)
			}
			if !tt.ok {
				if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments[0].description") {
					t.Fatalf("err = %v", err)
				}
			}
		})
	}
}

func TestDescriptionKeptAndNotEchoed(t *testing.T) {
	const d = " spaced \"quoted\" Ünï  "
	req, err := Parse([]byte(body(q(payer), pay(q("1"), q(lopez), `" spaced \"quoted\" Ünï  "`))))
	if err != nil || req.Payments[0].Description != d {
		t.Fatalf("req=%+v err=%v", req, err)
	}
	secret := "SECRET-" + strings.Repeat("x", 600)
	_, err = Parse([]byte(body(q(payer), pay(q("1"), q(lopez), q(secret)))))
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err = %v", err)
	}
}

func TestPaymentCount(t *testing.T) {
	mk := func(n int) string {
		ps := make([]string, n)
		for i := range ps {
			ps[i] = pay(q("1"), q(lopez), q(""))
		}
		return body(q(payer), ps...)
	}
	req, err := Parse([]byte(mk(1000)))
	if err != nil || len(req.Payments) != 1000 || req.TotalCents != 100000 {
		t.Fatalf("1000: err=%v", err)
	}
	for _, n := range []int{0, 1001} {
		_, err := Parse([]byte(mk(n)))
		if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments") {
			t.Errorf("%d: %v", n, err)
		}
	}
}

func TestMalformedBodies(t *testing.T) {
	p := pay(q("1"), q(lopez), q("d"))
	tests := []struct{ name, in, field string }{
		{"empty", ``, "body"},
		{"whitespace", ` `, "body"},
		{"invalid json", `{`, "body"},
		{"null", `null`, "body"},
		{"array", `[]`, "body"},
		{"string", `"x"`, "body"},
		{"number", `1`, "body"},
		{"trailing garbage", body(q(payer), p) + ` x`, "body"},
		{"second object", body(q(payer), p) + `{}`, "body"},
		{"missing payer", `{"payments":[` + p + `]}`, "payer_firm_uuid"},
		{"null payer", body(`null`, p), "payer_firm_uuid"},
		{"number payer", body(`5`, p), "payer_firm_uuid"},
		{"missing payments", `{"payer_firm_uuid":"` + payer + `"}`, "payments"},
		{"null payments", `{"payer_firm_uuid":"` + payer + `","payments":null}`, "payments"},
		{"object payments", `{"payer_firm_uuid":"` + payer + `","payments":{}}`, "payments"},
		{"string payments", `{"payer_firm_uuid":"` + payer + `","payments":"x"}`, "payments"},
		{"null item", body(q(payer), `null`), "payments[0]"},
		{"string item", body(q(payer), p, `"x"`), "payments[1]"},
		{"array item", body(q(payer), `[]`), "payments[0]"},
		{"missing amount", body(q(payer), `{"payee_firm_uuid":"`+lopez+`","description":"d"}`), "payments[0].amount"},
		{"null amount", body(q(payer), pay(`null`, q(lopez), q("d"))), "payments[0].amount"},
		{"number amount", body(q(payer), pay(`1200.75`, q(lopez), q("d"))), "payments[0].amount"},
		{"integer amount", body(q(payer), pay(`5`, q(lopez), q("d"))), "payments[0].amount"},
		{"bool amount", body(q(payer), pay(`true`, q(lopez), q("d"))), "payments[0].amount"},
		{"missing payee", body(q(payer), `{"amount":"1","description":"d"}`), "payments[0].payee_firm_uuid"},
		{"null payee", body(q(payer), pay(q("1"), `null`, q("d"))), "payments[0].payee_firm_uuid"},
		{"number payee", body(q(payer), pay(q("1"), `1`, q("d"))), "payments[0].payee_firm_uuid"},
		{"missing description", body(q(payer), `{"amount":"1","payee_firm_uuid":"`+lopez+`"}`), "payments[0].description"},
		{"null description", body(q(payer), p, pay(q("1"), q(lopez), `null`)), "payments[1].description"},
		{"number description", body(q(payer), pay(q("1"), q(lopez), `7`)), "payments[0].description"},
		{"array description", body(q(payer), pay(q("1"), q(lopez), `[]`)), "payments[0].description"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.in))
			if kindOf(err) != "malformed" {
				t.Fatalf("kind = %s (%v), want malformed", kindOf(err), err)
			}
			if !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("message %q does not name %q", err, tt.field)
			}
		})
	}
}

func TestAccepted(t *testing.T) {
	// Same payee twice, unknown fields, surrounding whitespace.
	in := "\n " + `{"extra":1,"payer_firm_uuid":"` + payer + `","payments":[` +
		`{"amount":"1","payee_firm_uuid":"` + lopez + `","description":"a","x":null},` +
		`{"amount":"2","payee_firm_uuid":"` + lopez + `","description":"b"}]}` + " \n"
	req, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if req.TotalCents != 300 || len(req.Payments) != 2 {
		t.Fatalf("req = %+v", req)
	}
}

func TestErrorKindsAreExclusive(t *testing.T) {
	if errors.Is(ErrMalformed, ErrUnprocessable) || errors.Is(ErrUnprocessable, ErrMalformed) {
		t.Fatal("sentinels must be distinct")
	}
	_, err := Parse([]byte(`{`))
	var e *Error
	if !errors.As(err, &e) {
		t.Fatal("errors.As to *Error failed")
	}
}

func TestInvalidUTF8(t *testing.T) {
	valid := body(q(payer), pay(q("1"), q(lopez), q("d")))
	tests := []struct{ name, in string }{
		{"lone 0xff", "\xff"},
		{"0xff in description", body(q(payer), pay(q("1"), q(lopez), "\"a\xffb\""))},
		{"truncated sequence in description", body(q(payer), pay(q("1"), q(lopez), "\"a\xe2\x82\""))},
		{"overlong encoding", body(q(payer), pay(q("1"), q(lopez), "\"\xc0\xaf\""))},
		{"encoded surrogate", body(q(payer), pay(q("1"), q(lopez), "\"\xed\xa0\x80\""))},
		{"invalid byte in unknown field", strings.Replace(valid, `{"payer`, "{\"x\":\"\xff\",\"payer", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.in))
			if kindOf(err) != "malformed" {
				t.Fatalf("kind = %s (%v), want malformed", kindOf(err), err)
			}
		})
	}
}

func TestLoneSurrogateEscape(t *testing.T) {
	bad := []string{
		`\ud800`, `\udbff`, `\udc00`, `\udfff`, `\uD800`, `a\ud800b`,
		`\ud800\ud800`, `\udc00\ud800`, `\ud800A`, `\ud800\n`, `\ud800\\ude00`,
		`😀\ud83d`, `\ude00\ud83d`,
	}
	for _, s := range bad {
		t.Run(s, func(t *testing.T) {
			_, err := Parse([]byte(body(q(payer), pay(q("1"), q(lopez), q(s)))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments[0].description") {
				t.Fatalf("description: %v", err)
			}
			_, err = Parse([]byte(body(q(payer), pay(q(s), q(lopez), q("")))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments[0].amount") {
				t.Fatalf("amount: %v", err)
			}
			_, err = Parse([]byte(body(q(payer), pay(q("1"), q(s), q("")))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payments[0].payee_firm_uuid") {
				t.Fatalf("payee: %v", err)
			}
			_, err = Parse([]byte(body(q(s), pay(q("1"), q(lopez), q("")))))
			if kindOf(err) != "malformed" || !strings.Contains(err.Error(), "payer_firm_uuid") {
				t.Fatalf("payer: %v", err)
			}
		})
	}
}

func TestReplacementCharacterKept(t *testing.T) {
	tests := []struct{ name, lit, want string }{
		{"raw U+FFFD", "\"a�b\"", "a�b"},
		{"escaped U+FFFD", `"a�b"`, "a�b"},
		{"escaped upper-case", `"�"`, "�"},
		{"valid pair", `"😀"`, "😀"},
		{"escaped backslash then u", `"\\ud800"`, `\ud800`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := Parse([]byte(body(q(payer), pay(q("1"), q(lopez), tt.lit))))
			if err != nil {
				t.Fatal(err)
			}
			if got := req.Payments[0].Description; got != tt.want {
				t.Fatalf("description = %q, want %q", got, tt.want)
			}
		})
	}
}
