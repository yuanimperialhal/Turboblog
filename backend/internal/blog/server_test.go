package blog

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testToken = "test-admin-token"

func testConfig(t *testing.T) Config {
	t.Helper()
	root := t.TempDir()
	return Config{
		SQLiteFile: filepath.Join(root, "blog.sqlite"), SeedDataFile: "../../data/db.json",
		UploadDir: filepath.Join(root, "uploads"), DistDir: filepath.Join(root, "dist"),
		AdminToken: testToken, AdminPassword: "test-password",
		BodyLimit: 1024, ImageLimit: 32, RateWindow: time.Minute, RateMax: 2, CaptchaFailures: 2,
		SensitiveWords: []string{"广告", "spam"}, AITimeout: time.Second, AIMaxContext: 5000,
	}
}

func testServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func raw(t *testing.T, s *Server, method, target, token, body string, code int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != code || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("%s %s: got %d %s, want %d with CORS", method, target, rec.Code, rec.Body, code)
	}
	return rec
}

func request(t *testing.T, s *Server, method, target, token string, body any, code int) object {
	t.Helper()
	var b []byte
	if body != nil {
		var err error
		b, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	rec := raw(t, s, method, target, token, string(b), code)
	var result object
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if code >= 400 && result["error"] == nil {
		t.Fatalf("missing error: %v", result)
	}
	return result
}

func TestSchemaAndSeed(t *testing.T) {
	cfg := testConfig(t)
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{"PRAGMA foreign_keys": "1", "PRAGMA journal_mode": "wal", "SELECT count(*) FROM blog_post": "4", "SELECT count(*) FROM blog_bloguser": "1", "SELECT count(*) FROM blog_comment": "3", "SELECT count(*) FROM blog_session": "0"} {
		var got string
		if err = s.db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: %q %v", query, got, err)
		}
	}
	if _, err = s.db.Exec("DELETE FROM blog_post WHERE slug='123456'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(request(t, s, "GET", "/api/posts", "", nil, 200)["posts"].([]any)); got != 3 {
		t.Errorf("reseeded posts: %d", got)
	}
	if _, err = s.db.Exec("DROP INDEX blog_session_token_hash_idx"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err = New(cfg); err == nil || !strings.Contains(err.Error(), "token_hash") {
		t.Fatal(err)
	}
}

func TestPartialSchemaRejected(t *testing.T) {
	cfg := testConfig(t)
	db, err := sql.Open("sqlite3", cfg.SQLiteFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE blog_post(id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = New(cfg); err == nil || !strings.Contains(err.Error(), "blog_post") {
		t.Fatal(err)
	}
}

func TestAPI(t *testing.T) {
	s := testServer(t)
	s.cfg.PublicURL = "https://blog.example.org"
	if request(t, s, "GET", "/api/site", "", nil, 200)["publicUrl"] != s.cfg.PublicURL || !strings.Contains(raw(t, s, "GET", "/robots.txt", "", "", 200).Body.String(), s.cfg.PublicURL) {
		t.Fatal("public URL override")
	}
	s.cfg.PublicURL = ""
	if request(t, s, "GET", "/api/site", "", nil, 200)["publicUrl"] != "http://localhost:5173" {
		t.Fatal("persisted override")
	}
	if request(t, s, "GET", "/api/health", "", nil, 200)["service"] != "study-blog-api" {
		t.Fatal("wrong health")
	}
	if request(t, s, "GET", "/api/site", "", nil, 200)["title"] != "Turbo Blog" {
		t.Fatal("wrong title")
	}
	if strings.Contains(raw(t, s, "GET", "/api/storage", "", "", 200).Body.String(), s.cfg.SQLiteFile) {
		t.Fatal("path leaked")
	}
	for _, pair := range [][2]string{{"PUT", "/api/health"}, {"GET", "/api/missing"}} {
		request(t, s, pair[0], pair[1], "", nil, 404)
	}
	raw(t, s, "OPTIONS", "/any/path", "", "", 204)
	for _, b := range []string{"{", "[]", "null", "{}{}", "\xff"} {
		if !strings.Contains(raw(t, s, "POST", "/api/auth/login", "", b, 400).Body.String(), "Invalid JSON body") {
			t.Fatal(b)
		}
	}
	if !strings.Contains(raw(t, s, "POST", "/api/auth/login", "", strings.Repeat(" ", 1025), 400).Body.String(), "Body is too large") {
		t.Fatal("no limit")
	}
	if _, err := s.db.Exec("DELETE FROM blog_sitesetting"); err != nil {
		t.Fatal(err)
	}
	if request(t, s, "GET", "/api/site", "", nil, 500)["error"] != "Internal server error" {
		t.Fatal("unsafe error")
	}
}

func TestDjangoPassword(t *testing.T) {
	// Vector generated independently with Python hashlib.pbkdf2_hmac.
	const encoded = "pbkdf2_sha256$1000000$knownsalt$24NHMhbwnKJJboznQI+Zew4KZKFQG18uP0JK+yiZxVI="
	if !verifyPassword("secret", encoded) || verifyPassword("wrong", encoded) || verifyPassword("secret", "!") {
		t.Fatal("unexpected password result")
	}
}

func TestAuth(t *testing.T) {
	s := testServer(t)
	login := func(body object, code int) object { return request(t, s, "POST", "/api/auth/login", "", body, code) }
	login(object{"token": "dev-token"}, 401)
	admin := login(object{"username": "admin", "password": "test-password"}, 200)["token"].(string)
	authenticated := func(token string) bool {
		return request(t, s, "GET", "/api/auth/me", token, nil, 200)["authenticated"].(bool)
	}
	if !authenticated(admin) || authenticated("") {
		t.Fatal("auth")
	}
	request(t, s, "POST", "/api/admin/users", admin, object{"username": "x", "password": "short"}, 400)
	u := object{"username": "reviewer", "password": "password8", "role": "reviewer"}
	request(t, s, "POST", "/api/admin/users", admin, u, 201)
	request(t, s, "POST", "/api/admin/users", admin, u, 409)
	reviewer := login(u, 200)["token"].(string)
	request(t, s, "POST", "/api/admin/users", reviewer, object{"username": "another", "password": "randomlongpassword"}, 403)
	request(t, s, "POST", "/api/posts", reviewer, object{"title": "reviewer 可写"}, 201)
	request(t, s, "POST", "/api/auth/logout", admin, nil, 200)
	if authenticated(admin) {
		t.Fatal("session survived logout")
	}
	token := login(object{"token": testToken}, 200)["token"].(string)
	if _, err := s.db.Exec("UPDATE blog_session SET expires_at='2020-01-01 00:00:00' WHERE token_hash=?", digest(token)); err != nil {
		t.Fatal(err)
	}
	if authenticated(token) {
		t.Fatal("expired session")
	}
}

func TestNoDefaultCredentials(t *testing.T) {
	cfg := testConfig(t)
	cfg.AdminPassword = ""
	cfg.AdminToken = ""
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, token := range []string{"", "dev-token"} {
		request(t, s, "POST", "/api/auth/login", "", object{"token": token, "username": "admin", "password": token}, 401)
		request(t, s, "POST", "/api/posts", token, object{"title": "x"}, 401)
	}
}

func TestConfiguredPasswordOnly(t *testing.T) {
	cfg := testConfig(t)
	cfg.AdminToken = ""
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	request(t, s, "POST", "/api/auth/login", "", object{"username": "admin", "password": cfg.AdminPassword}, 200)
	request(t, s, "POST", "/api/auth/login", "", object{"token": "dev-token"}, 401)
	request(t, s, "POST", "/api/auth/login", "", object{"token": ""}, 401)
	request(t, s, "POST", "/api/posts", "dev-token", nil, 401)
}

func TestReadingMinutesAcrossPostResponses(t *testing.T) {
	s := testServer(t)
	const list = "/api/posts"
	const detail = list + "/reading-time"
	for _, tc := range []struct {
		method, target, content string
		code                    int
		minutes                 float64
	}{
		{"POST", list, strings.Repeat("字", 301), 201, 2},
		{"PUT", detail, "修改后", 200, 1},
	} {
		body := object{"slug": "reading-time", "content": tc.content, "readingMinutes": 99}
		saved := request(t, s, tc.method, tc.target, testToken, body, tc.code)["post"].(object)
		fetched := request(t, s, "GET", detail, "", nil, 200)["post"].(object)
		listed := request(t, s, "GET", list+"?q=reading-time", "", nil, 200)["posts"].([]any)[0].(object)
		for name, post := range map[string]object{"saved": saved, "detail": fetched, "list": listed} {
			if got := post["readingMinutes"]; got != tc.minutes {
				t.Errorf("%s %s readingMinutes=%v, want %v", tc.method, name, got, tc.minutes)
			}
		}
	}
}

func TestPosts(t *testing.T) {
	for _, item := range []struct{ size, want int }{{0, 1}, {300, 1}, {301, 2}} {
		if got := (Post{Content: strings.Repeat("字", item.size)}).summary()["readingMinutes"]; got != item.want {
			t.Errorf("size=%d minutes=%v", item.size, got)
		}
	}
	s := testServer(t)
	const url = "/api/posts"
	request(t, s, "POST", url, "", nil, 401)
	data := object{"title": "中文 路径", "tags": []string{"测试"}, "content": "正文", "excerpt": "摘要"}
	p := request(t, s, "POST", url, testToken, data, 201)["post"].(object)
	if p["slug"] != "中文-路径" {
		t.Fatal(p)
	}
	request(t, s, "POST", url, testToken, data, 409)
	get := func(token string) []any {
		return request(t, s, "GET", url+"?status=all&q=测试", token, nil, 200)["posts"].([]any)
	}
	if len(get("")) != 1 || get("")[0].(object)["content"] != nil {
		t.Fatal("search")
	}
	byID := url + "/" + p["id"].(string)
	request(t, s, "PUT", byID, testToken, object{"status": "draft"}, 200)
	if len(get("")) != 0 || len(get(testToken)) != 1 {
		t.Fatal("draft visibility")
	}
	request(t, s, "GET", url+"/中文-路径", "", nil, 404)
	request(t, s, "GET", url+"/中文-路径", testToken, nil, 200)
	updated := request(t, s, "PUT", byID, testToken, object{"title": "重新发布"}, 200)["post"].(object)
	if updated["content"] != "" || updated["excerpt"] != "" || updated["publishedAt"] != p["publishedAt"] {
		t.Fatal(updated)
	}
	request(t, s, "DELETE", url+"/light-personal-blog", testToken, nil, 200)
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM blog_comment").Scan(&n); err != nil || n != 0 {
		t.Fatal(err, n)
	}
}

func TestConditionalPostUpdates(t *testing.T) {
	s := testServer(t)
	const url = "/api/posts/123456"
	get := func() object { return request(t, s, "GET", url, testToken, nil, 200)["post"].(object) }
	for _, stamp := range []string{"2024-01-02 03:04:05.123000", "2024-01-02 03:04:05.456789"} {
		if _, err := s.db.Exec("UPDATE blog_post SET updated_at=? WHERE slug='123456'", stamp); err != nil {
			t.Fatal(err)
		}
		version := get()["updatedAt"]
		saved := request(t, s, "PUT", url, testToken, object{"expectedUpdatedAt": version, "content": "新版本"}, 200)["post"].(object)
		stale := request(t, s, "PUT", url, testToken, object{"expectedUpdatedAt": version, "content": "旧草稿"}, 409)
		if stale["error"] != "Post has changed" || get()["content"] != "新版本" || saved["updatedAt"] != get()["updatedAt"] {
			t.Fatal("stale draft overwrote a newer revision")
		}
	}
	request(t, s, "PUT", url, testToken, object{"expectedUpdatedAt": nil}, 400)
	version := get()["updatedAt"]
	results := make(chan int, 2)
	for _, text := range []string{"first", "second"} {
		go func() {
			body, _ := json.Marshal(object{"expectedUpdatedAt": version, "content": text})
			req := httptest.NewRequest("PUT", url, strings.NewReader(string(body)))
			req.Header.Set("Authorization", "Bearer "+testToken)
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)
			results <- rec.Code
		}()
	}
	a, b := <-results, <-results
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatalf("concurrent writes returned %d and %d", a, b)
	}
	request(t, s, "PUT", url, testToken, object{"content": "legacy"}, 200)
	if get()["content"] != "legacy" {
		t.Fatal("legacy update failed")
	}
}

func TestComments(t *testing.T) {
	s := testServer(t)
	captcha := func(text string) object {
		c := request(t, s, "GET", "/api/captcha", "", nil, 200)["captcha"].(object)
		var a, b int
		if _, err := fmt.Sscanf(c["question"].(string), "%d + %d = ?", &a, &b); err != nil {
			t.Fatal(err)
		}
		return object{"captchaId": c["id"], "captchaAnswer": fmt.Sprint(a + b), "content": text}
	}
	const post = "/api/posts/123456"
	send := func(body object, code int) object { return request(t, s, "POST", post+"/comments", "", body, code) }
	c := captcha("x")
	if send(c, 400)["error"] != "Comment is too short" || send(c, 400)["error"] != "Captcha verification failed" {
		t.Fatal("captcha reuse")
	}
	c = captcha("有效评论")
	answer := c["captchaAnswer"]
	c["captchaAnswer"] = "wrong"
	send(c, 400)
	send(c, 400)
	c["captchaAnswer"] = answer
	send(c, 400)
	send(captcha("广告内容"), 400)
	comment := send(captcha("有效评论"), 201)["comment"].(object)
	send(captcha("第二条有效评论"), 201)
	send(captcha("第三条有效评论"), 429)
	proxy := httptest.NewRequest("POST", "/", nil)
	proxy.Header.Set("X-Forwarded-For", "203.0.113.9")
	if s.checkRate(proxy) == nil {
		t.Fatal("untrusted forwarded IP")
	}
	s.cfg.TrustProxy = true
	if err := s.checkRate(proxy); err != nil {
		t.Fatal(err)
	}
	count := func(token string) int {
		return len(request(t, s, "GET", post, token, nil, 200)["post"].(object)["comments"].([]any))
	}
	if count("") != 0 || count(testToken) != 2 {
		t.Fatal("pending visibility")
	}
	const list = "/api/admin/comments"
	request(t, s, "GET", list, "", nil, 401)
	if len(request(t, s, "GET", list, testToken, nil, 200)["comments"].([]any)) != 2 {
		t.Fatal("pending list")
	}
	url := list + "/" + comment["id"].(string)
	request(t, s, "PUT", url, testToken, object{"status": "other"}, 400)
	request(t, s, "PUT", url, testToken, object{"status": "approved"}, 200)
	if count("") != 1 {
		t.Fatal("approval")
	}
	request(t, s, "PUT", url, testToken, object{"status": "rejected"}, 200)
	if count("") != 0 {
		t.Fatal("rejection")
	}
	request(t, s, "DELETE", url, testToken, nil, 200)
	request(t, s, "DELETE", url, testToken, nil, 404)
}

func TestUploadsAndSPA(t *testing.T) {
	s := testServer(t)
	const url = "/api/uploads"
	request(t, s, "POST", url, "", nil, 401)
	for _, data := range []string{"", "eA==", "%%%", strings.Repeat("abcd", 16)} {
		request(t, s, "POST", url, testToken, object{"type": "image/png", "data": data}, 400)
	}
	request(t, s, "POST", url, testToken, object{"type": "text/plain", "data": "eA=="}, 400)
	png := "\x89PNG\r\n\x1a\nvalid"
	image := request(t, s, "POST", url, testToken, object{"name": "../../pic.png", "type": "image/png", "data": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(png))}, 201)["image"].(object)
	if raw(t, s, "GET", image["url"].(string), "", "", 200).Body.String() != png {
		t.Fatal("upload mismatch")
	}
	if err := os.MkdirAll(filepath.Join(s.cfg.DistDir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.cfg.DistDir, "art"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"index.html", "assets/main.js", "art/avatar.png"} {
		if err := os.WriteFile(filepath.Join(s.cfg.DistDir, file), []byte(file), 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw(t, s, "GET", "/assets/avatar-blue-anime.png", "", "", 200)
	for _, path := range []string{"/", "/editor/x", "/post/path", "/another-client-route", "/assets/main.js", "/docs", "/openapi.json"} {
		raw(t, s, "GET", path, "", "", 200)
	}
	for _, path := range []string{"/.env", "/.git/config", "/backend/data", "/app/main", "/legacy", "/LEGACY/app/main", "/docs/private", "/DOCS/subpage", "/missing.js", "/assets/uploads/%2e%2e/blog.sqlite", "/assets/uploads/%5c..%5cblog.sqlite"} {
		raw(t, s, "GET", path, "", "", 404)
	}
}
