package blog

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func simulateReset(t *testing.T, cfg Config, lines ...string) (bool, error) {
	t.Helper()
	var output strings.Builder
	i := 0
	ok, err := ResetPassword(t.Context(), cfg, &output, func(hidden bool) (string, error) {
		if hidden != (i >= 2) {
			t.Fatal("password prompts must be hidden")
		}
		if i >= len(lines) {
			return "", errors.New("private-detail")
		}
		i++
		return lines[i-1], nil
	})
	for _, sensitive := range []string{cfg.DatabaseURL, cfg.SQLiteFile, cfg.AdminPassword, cfg.AdminToken, "pbkdf2_sha256", "private-detail", "new-password"} {
		if sensitive != "" && (strings.Contains(output.String(), sensitive) || err != nil && strings.Contains(err.Error(), sensitive)) {
			t.Fatal("reset leaked sensitive details")
		}
	}
	if ok {
		kind := "SQLite"
		if cfg.DatabaseURL != "" {
			kind = "PostgreSQL"
		}
		for _, want := range []string{kind, "admin", "writer", "author"} {
			if !strings.Contains(output.String(), want) {
				t.Errorf("missing database or account details: %s", want)
			}
		}
	}
	return ok, err
}

func TestResetPassword(t *testing.T) {
	for _, kind := range []string{"SQLite", "PostgreSQL"} {
		t.Run(kind, func(t *testing.T) {
			cfg := testConfig(t)
			if kind == "PostgreSQL" {
				cfg.DatabaseURL = isolatedPostgres(t)
			}
			s, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			request(t, s, "POST", "/api/admin/users", testToken, object{"username": "writer", "password": "password8", "role": "author"}, 201)
			login := func(name, password string, code int) object {
				return request(t, s, "POST", "/api/auth/login", "", object{"username": name, "password": password}, code)
			}
			active := func(token string) bool {
				return request(t, s, "GET", "/api/auth/me", token, nil, 200)["authenticated"].(bool)
			}
			admin := login("admin", cfg.AdminPassword, 200)["token"].(string)
			writer := login("writer", "password8", 200)["token"].(string)
			ok, err := simulateReset(t, cfg, "", "y", "new-password", "new-password")
			if !ok || err != nil || active(admin) || !active(writer) {
				t.Fatalf("default admin reset or session isolation failed: %v", err)
			}
			login("admin", cfg.AdminPassword, 401)
			admin = login("admin", "new-password", 200)["token"].(string)
			login("writer", "password8", 200)
			ok, err = simulateReset(t, cfg, "writer", "Y", "new-password2", "new-password2")
			if !ok || err != nil || !active(admin) || active(writer) {
				t.Fatalf("explicit writer reset or session isolation failed: %v", err)
			}
			login("writer", "password8", 401)
			login("writer", "new-password2", 200)
		})
	}
}

func TestResetPasswordCancelledOrFailed(t *testing.T) {
	s := testServer(t)
	token := request(t, s, "POST", "/api/auth/login", "", object{"username": "admin", "password": s.cfg.AdminPassword}, 200)["token"].(string)
	hash := func() string {
		var h string
		if err := s.db.QueryRow("SELECT password_hash FROM blog_bloguser WHERE username='admin'").Scan(&h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	original := hash()
	if _, err := s.db.Exec(`CREATE TRIGGER fail_reset BEFORE UPDATE OF revoked_at ON blog_session BEGIN SELECT RAISE(ABORT,'private-detail'); END`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		lines     []string
		cancelled bool
	}{
		{"decline", []string{"admin", ""}, true},
		{"unknown", []string{"admin' OR 1=1 --", "y"}, false},
		{"interrupted", []string{"admin", "y", "new-password"}, false},
		{"short", []string{"admin", "y", "四个汉字", "四个汉字"}, false},
		{"blank", []string{"admin", "y", "        ", "        "}, false},
		{"mismatch", []string{"admin", "y", "new-password", "new-password2"}, false},
		{"rollback", []string{"admin", "y", "new-password", "new-password"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := simulateReset(t, s.cfg, tc.lines...)
			if ok || (err == nil) != tc.cancelled || hash() != original || request(t, s, "GET", "/api/auth/me", token, nil, 200)["authenticated"] != true {
				t.Fatalf("unexpected reset result or modified account: %v", err)
			}
		})
	}
}

func TestResetPasswordNeverCreatesDatabase(t *testing.T) {
	cfg := testConfig(t)
	for _, dsn := range []string{"", "private-detail"} {
		cfg.DatabaseURL = dsn
		if ok, err := simulateReset(t, cfg); ok || err == nil {
			t.Fatal("expected connection failure")
		}
		if _, err := os.Stat(cfg.SQLiteFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected database creation")
		}
	}
	cfg.DatabaseURL = ""
	if err := os.WriteFile(cfg.SQLiteFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := simulateReset(t, cfg); ok || err == nil {
		t.Fatal("empty file must not be initialized")
	}
	if info, err := os.Stat(cfg.SQLiteFile); err != nil || info.Size() != 0 {
		t.Fatal("reset modified empty database")
	}
}
