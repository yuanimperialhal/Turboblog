package blog

import (
	"strings"
	"testing"
)

func TestChatsUnavailableInSQLite(t *testing.T) {
	s := testServer(t)
	request(t, s, "GET", "/api/chats", testToken, nil, 404)
}

func TestChatSnapshots(t *testing.T) {
	cfg := testConfig(t)
	cfg.DatabaseURL = isolatedPostgres(t)
	cfg.BodyLimit = 1 << 20
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const api = "/api/chats"
	request(t, s, "GET", api, "", nil, 401)
	request(t, s, "GET", api, testToken, nil, 401)
	login := func(name, role string) string {
		if name != "admin" {
			request(t, s, "POST", "/api/admin/users", testToken, object{"username": name, "password": "test-password", "role": role}, 201)
		}
		return request(t, s, "POST", "/api/auth/login", "", object{"username": name, "password": "test-password"}, 200)["token"].(string)
	}
	admin := login("admin", "admin")
	author := login("writer", "author")
	reviewer := login("reviewer", "reviewer")
	request(t, s, "GET", api, reviewer, nil, 403)
	const question = "仅个人可见"
	pair := []object{{"role": "user", "content": question}, {"role": "assistant", "content": "私人副本"}}
	payload := object{"title": "中文对话", "messages": pair}
	saved := request(t, s, "POST", api, author, payload, 201)["chat"].(object)
	id := saved["id"].(string)
	detail := api + "/" + id
	if saved["title"] != "中文对话" {
		t.Fatal("lost title")
	}
	if got := request(t, s, "GET", api, admin, nil, 200)["chats"].([]any); len(got) != 0 {
		t.Fatal("cross-account list")
	}
	request(t, s, "GET", detail, admin, nil, 404)
	request(t, s, "DELETE", detail, admin, nil, 404)
	if got := request(t, s, "GET", api, author, nil, 200)["chats"].([]any); len(got) != 1 {
		t.Fatal("expected own snapshot")
	}
	messages := request(t, s, "GET", detail, author, nil, 200)["messages"].([]any)
	if len(messages) != 2 || messages[0].(object)["content"] != question || messages[1].(object)["role"] != "assistant" {
		t.Fatal("snapshot changed")
	}
	if rec := raw(t, s, "GET", detail, author, "", 200); rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("private response must not be cached")
	}
	if rec := raw(t, s, "GET", "/api/posts?q="+question, "", "", 200); strings.Contains(rec.Body.String(), question) {
		t.Fatal("chat indexed as a post")
	}
	for _, body := range []object{
		{}, {"title": "empty", "messages": []object{}}, {"title": "bad", "messages": pair[:1]},
		{"title": "bad", "messages": []object{pair[1], pair[0]}},
		{"title": "bad", "messages": make([]object, 62)},
		{"title": "bad", "messages": pair, "userId": "admin"},
	} {
		request(t, s, "POST", api, author, body, 400)
	}
	raw(t, s, "POST", api, author, strings.Repeat("x", (256<<10)+1), 413)
	request(t, s, "DELETE", detail, author, nil, 200)
	request(t, s, "GET", detail, author, nil, 404)
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM chat_messages WHERE session_id=$1", id).Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned chat messages")
	}
	for n := 0; n < 50; n++ {
		request(t, s, "POST", api, author, payload, 201)
	}
	request(t, s, "POST", api, author, payload, 409)
	request(t, s, "POST", api, admin, payload, 201)
	request(t, s, "POST", "/api/auth/logout", author, nil, 200)
	request(t, s, "GET", api, author, nil, 401)
}
