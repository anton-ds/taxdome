package config

import "testing"

func TestFromEnv(t *testing.T) {
	full := map[string]string{"DB_USER": "u", "DB_PASSWORD": "p", "DB_NAME": "n"}
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		addr    string
	}{
		{"defaults", full, false, ":8080"},
		{"missing user", map[string]string{"DB_PASSWORD": "p", "DB_NAME": "n"}, true, ""},
		{"missing password", map[string]string{"DB_USER": "u", "DB_NAME": "n"}, true, ""},
		{"missing name", map[string]string{"DB_USER": "u", "DB_PASSWORD": "p"}, true, ""},
		{"custom addr", map[string]string{"DB_USER": "u", "DB_PASSWORD": "p", "DB_NAME": "n", "APP_ADDR": ":9"}, false, ":9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := FromEnv(func(k string) string { return tt.env[k] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.Addr != tt.addr {
				t.Fatalf("addr = %q, want %q", c.Addr, tt.addr)
			}
		})
	}
}
