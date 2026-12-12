package blog

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidPostgresDoesNotUseSQLiteOrLeakDSN(t *testing.T) {
	cfg := testConfig(t)
	cfg.DatabaseURL = "postgresql://tester:secret-not-for-logs@localhost:bad/test"
	s, err := New(cfg)
	if s != nil {
		s.Close()
	}
	if err == nil || strings.Contains(err.Error(), "secret-not-for-logs") {
		t.Fatal("DATABASE_URL must fail without exposing credentials")
	}
	if _, err = os.Stat(cfg.SQLiteFile); !os.IsNotExist(err) {
		t.Fatal("unexpected SQLite fallback")
	}
}

func TestMigrationRequiresBothEndpoints(t *testing.T) {
	cfg := testConfig(t)
	if _, err := MigrateSQLite(context.Background(), cfg.SQLiteFile, ""); err == nil {
		t.Fatal("missing destination accepted")
	}
	if _, err := MigrateSQLite(context.Background(), "", "postgresql://localhost/bogus"); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, err := MigrateSQLite(context.Background(), cfg.SQLiteFile, "postgresql://localhost/bogus"); err == nil {
		t.Fatal("nonexistent source accepted")
	}
	if _, err := os.Stat(cfg.SQLiteFile); !os.IsNotExist(err) {
		t.Fatal("missing file created")
	}
}

// TEST_DATABASE_URL must point to a dedicated database. Never consult app or
// .env settings, and keep every table in a freshly generated private schema.
func isolatedPostgres(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	db, err := connectPostgres(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "blog_test_" + randomHex(12)
	if _, err := db.Exec("CREATE SCHEMA " + name); err != nil {
		db.Close()
		t.Fatal("failed to create test schema")
	}
	t.Cleanup(func() {
		defer db.Close()
		if _, err := db.Exec("DROP SCHEMA " + name + " CASCADE"); err != nil {
			t.Error("failed to drop test schema")
		}
	})
	query := u.Query()
	query.Set("search_path", name+",public")
	u.RawQuery = query.Encode()
	return u.String()
}

func TestPostgresBusinessAPI(t *testing.T) {
	cfg := testConfig(t)
	cfg.DatabaseURL = isolatedPostgres(t)
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	storage := request(t, s, "GET", "/api/storage", "", nil, 200)
	if storage["adapter"] != "go-postgres" || storage["postgresReady"] != true || storage["file"] != "" {
		t.Fatal("wrong storage metadata")
	}
	if len(request(t, s, "GET", "/api/posts", "", nil, 200)["posts"].([]any)) != 4 {
		t.Fatal("seed")
	}
	token := request(t, s, "POST", "/api/auth/login", "", object{"username": "admin", "password": "test-password"}, 200)["token"].(string)
	request(t, s, "POST", "/api/admin/users", token, object{"username": "tester", "password": "password8"}, 201)
	body := object{"title": "PG 文章", "slug": "pg", "tags": []string{"测试"}, "status": "draft"}
	p := request(t, s, "POST", "/api/posts", token, body, 201)["post"].(object)
	request(t, s, "POST", "/api/posts", token, body, 409)
	const post = "/api/posts/pg"
	request(t, s, "GET", post, "", nil, 404)
	update := object{"title": "PG", "expectedUpdatedAt": p["updatedAt"], "content": "新版本"}
	request(t, s, "PUT", post, token, update, 200)
	request(t, s, "PUT", post, token, update, 409)
	if got := request(t, s, "GET", "/api/posts?q=新版本", "", nil, 200)["posts"].([]any); len(got) != 1 {
		t.Fatal("search")
	}
	submit := func(code int) object {
		c := request(t, s, "GET", "/api/captcha", "", nil, 200)["captcha"].(object)
		var a, b int
		if _, err := fmt.Sscanf(c["question"].(string), "%d + %d = ?", &a, &b); err != nil {
			t.Fatal(err)
		}
		v := object{"captchaId": c["id"], "captchaAnswer": a + b, "content": "测试内容"}
		res := request(t, s, "POST", post+"/comments", "", v, code)
		request(t, s, "POST", post+"/comments", "", v, 400)
		return res
	}
	comment := submit(201)["comment"].(object)
	submit(201)
	submit(429)
	const list = "/api/admin/comments"
	if len(request(t, s, "GET", list, token, nil, 200)["comments"].([]any)) != 2 {
		t.Fatal("pending comments")
	}
	target := list + "/" + comment["id"].(string)
	request(t, s, "PUT", target, token, object{"status": "approved"}, 200)
	if got := request(t, s, "GET", post, "", nil, 200)["post"].(object); got["commentCount"] != float64(1) {
		t.Fatal("approved count")
	}
	request(t, s, "DELETE", target, token, nil, 200)
	request(t, s, "DELETE", post, token, nil, 200)
	request(t, s, "POST", "/api/auth/logout", token, nil, 200)
	request(t, s, "GET", list, token, nil, 401)
	if _, err := os.Stat(cfg.SQLiteFile); !os.IsNotExist(err) {
		t.Fatal("SQLite touched")
	}
}

func TestPostgresRejectsIncompatibleSchema(t *testing.T) {
	cfg := testConfig(t)
	cfg.DatabaseURL = isolatedPostgres(t)
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("ALTER TABLE blog_post DROP CONSTRAINT blog_post_slug_key"); err != nil {
		s.Close()
		t.Fatal(err)
	}
	s.Close()
	if invalid, err := New(cfg); err == nil {
		invalid.Close()
		t.Fatal("missing slug uniqueness accepted")
	}
}

func TestPostgresMigration(t *testing.T) {
	dsn := isolatedPostgres(t)
	cfg := testConfig(t)
	cfg.SQLiteFile = filepath.Join(t.TempDir(), "旧 库#1.sqlite")
	src, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(t, src, "POST", "/api/auth/login", "", object{"token": testToken}, 200)
	request(t, src, "POST", "/api/posts", testToken, object{"slug": "old-draft", "status": "draft", "content": "旧草稿"}, 201)
	src.Close()
	digestFile := func() [32]byte {
		b, err := os.ReadFile(cfg.SQLiteFile)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	before := digestFile()
	if migrated, err := MigrateSQLite(t.Context(), cfg.SQLiteFile, dsn); err != nil || !migrated {
		t.Fatal("first migration", err)
	}
	cfg.DatabaseURL = dsn
	dst, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	request(t, dst, "GET", "/api/posts/old-draft", "", nil, 404)
	request(t, dst, "PUT", "/api/posts/old-draft", testToken, object{"content": "新编辑", "status": "draft"}, 200)
	if migrated, err := MigrateSQLite(t.Context(), cfg.SQLiteFile, dsn); err != nil || migrated {
		t.Fatal("repeat migration", err)
	}
	if got := request(t, dst, "GET", "/api/posts/old-draft", testToken, nil, 200)["post"].(object); got["content"] != "新编辑" {
		t.Fatal("overwrote target")
	}
	for table, want := range map[string]int{"blog_post": 5, "blog_bloguser": 1, "blog_comment": 3, "blog_sitesetting": 1, "blog_session": 0} {
		var n int
		if err := dst.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Fatal(table, n, err)
		}
	}
	request(t, dst, "POST", "/api/auth/login", "", object{"username": "admin", "password": "test-password"}, 200)
	if before != digestFile() {
		t.Fatal("source changed")
	}
	other := testConfig(t)
	s, err := New(other)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := MigrateSQLite(t.Context(), other.SQLiteFile, dsn); err == nil {
		t.Fatal("accepted another source")
	}
}

func TestPostgresRejectNonEmptyTargetAndRollback(t *testing.T) {
	cfg := testConfig(t)
	cfg.DatabaseURL = isolatedPostgres(t)
	target, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	src, err := New(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := MigrateSQLite(t.Context(), src.cfg.SQLiteFile, cfg.DatabaseURL); err == nil {
		t.Fatal("accepted existing data")
	}
	if _, err := src.db.Exec("UPDATE blog_comment SET content=?", "invalid\x00text"); err != nil {
		t.Fatal(err)
	}
	dsn := isolatedPostgres(t)
	if _, err := MigrateSQLite(t.Context(), src.cfg.SQLiteFile, dsn); err == nil {
		t.Fatal("invalid text should abort")
	}
	db, err := connectPostgres(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema()").Scan(&n); err != nil || n != 0 {
		t.Fatal("partial import", n, err)
	}
}
