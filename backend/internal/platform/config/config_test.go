package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
	}{
		{"defaults with db", map[string]string{"DATABASE_URL": "postgres://x"}, false},
		{"missing db", map[string]string{}, true},
		{"bad env", map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "prod"}, true},
		{"dev login outside local", map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "AUTH_DEV_LOGIN_ENABLED": "true", "JWT_PRIVATE_KEY_FILE": "/k.pem"}, true},
		{"staging needs jwt key", map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging"}, true},
		{"staging with key", map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "staging", "JWT_PRIVATE_KEY_FILE": "/k.pem"}, false},
		{"dev login local", map[string]string{"DATABASE_URL": "postgres://x", "AUTH_DEV_LOGIN_ENABLED": "true"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"DATABASE_URL", "APP_ENV", "AUTH_DEV_LOGIN_ENABLED", "JWT_PRIVATE_KEY_FILE"} {
				t.Setenv(k, tt.env[k])
			}
			c, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && c.Addr != ":8080" {
				t.Errorf("Addr default = %q", c.Addr)
			}
		})
	}
}
