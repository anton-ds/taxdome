package bulkpay

import (
	"context"
	"math"
	"testing"

	"taxdome/internal/payreq"
)

// A nil pool proves the refusal happens before the database is touched.
func TestExecuteRefusesWrongTotal(t *testing.T) {
	pay := func(c int64) payreq.Payment { return payreq.Payment{PayeeUUID: "b", AmountCents: c} }
	tests := []struct {
		name string
		req  *payreq.Request
	}{
		{"total too low", &payreq.Request{PayerUUID: "a", TotalCents: 5, Payments: []payreq.Payment{pay(3), pay(3)}}},
		{"total too high", &payreq.Request{PayerUUID: "a", TotalCents: 7, Payments: []payreq.Payment{pay(3), pay(3)}}},
		{"sum overflows", &payreq.Request{PayerUUID: "a", TotalCents: math.MaxInt64, Payments: []payreq.Payment{pay(math.MaxInt64), pay(1)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := New(nil, 0).Execute(context.Background(), tt.req)
			if err == nil || isDomain(err) {
				t.Fatalf("err = %v, want an internal error", err)
			}
		})
	}
}
