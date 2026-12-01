package bulkpay

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRetry(t *testing.T) {
	pg := func(code string) error { return fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: code}) }
	plain := errors.New("boom")
	tests := []struct {
		name      string
		errs      []error // result of each call, in order
		wantCalls int
		wantErr   error // matched with errors.Is; nil means success
	}{
		{"success", []error{nil}, 1, nil},
		{"serialization then success", []error{pg("40001"), nil}, 2, nil},
		{"deadlock then success", []error{pg("40P01"), pg("40001"), nil}, 3, nil},
		{"exhausted", []error{pg("40001"), pg("40001"), pg("40001"), nil}, 3, errRetryTest},
		{"other pg error", []error{pg("23514"), nil}, 1, errRetryTest},
		{"plain error", []error{plain, nil}, 1, plain},
		{"domain error", []error{ErrInsufficientFunds, nil}, 1, ErrInsufficientFunds},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			err := retry(context.Background(), MaxAttempts, func() error {
				e := tt.errs[calls]
				calls++
				return e
			})
			if calls != tt.wantCalls {
				t.Fatalf("calls = %d, want %d", calls, tt.wantCalls)
			}
			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("err = %v", err)
			case tt.wantErr == errRetryTest:
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) {
					t.Fatalf("err = %v, want a wrapped PgError", err)
				}
			case tt.wantErr != nil && !errors.Is(err, tt.wantErr):
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

var errRetryTest = errors.New("any pg error")

func TestUnknownFirmError(t *testing.T) {
	var err error = &UnknownFirmError{UUID: "u"}
	if !errors.Is(err, ErrUnknownFirm) || err.Error() != "unknown firm: u" {
		t.Fatalf("err = %v", err)
	}
}
