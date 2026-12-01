package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestURL(t *testing.T) {
	tests := []struct {
		name                       string
		host, port, user, password string
		dbName                     string
		wantHost                   string
		wantPort                   uint16
	}{
		{"plain", "db", "5432", "app", "secret", "payments", "db", 5432},
		{"special password", "db", "5432", "app", "p@ss/w:rd%40 #?", "payments", "db", 5432},
		{"special user", "db", "5432", "a@b:c", "x", "payments", "db", 5432},
		{"ipv6 host", "::1", "5433", "app", "p@ss", "payments", "::1", 5433},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := pgx.ParseConfig(URL(tt.host, tt.port, tt.user, tt.password, tt.dbName))
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			if cfg.User != tt.user || cfg.Password != tt.password || cfg.Host != tt.wantHost ||
				cfg.Database != tt.dbName || cfg.Port != tt.wantPort {
				t.Fatalf("got user=%q password=%q host=%q port=%d db=%q", cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.Database)
			}
		})
	}
}
