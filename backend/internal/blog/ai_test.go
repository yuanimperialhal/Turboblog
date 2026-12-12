package blog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestAskPublicSearch(t *testing.T) {
	s := testServer(t)
	ask := func(question string) object {
		return request(t, s, "POST", "/api/ai/ask", "", object{"question": question}, 200)
	}
	invalid := request(t, s, "POST", "/api/ai/ask", "", object{"question": "  问 "}, 400)
	if invalid["error"] != "Question is too short" {
		t.Fatal(invalid)
	}
	missing := ask("完全不存在的关键词xyzxyz")
	if sources, ok := missing["sources"].([]any); !ok || len(sources) != 0 {
		t.Fatal(missing)
	}
	local := ask("个人博客为什么要轻量")
	if local["mode"] != "local-search" || !strings.Contains(local["answer"].(string), "轻") {
		t.Fatal(local)
	}
	source := local["sources"].([]any)[0].(object)
	if source["url"] != "/post/light-personal-blog" || source["score"] != nil || len(source["passages"].([]any)) == 0 {
		t.Fatal(source)
	}
	if answer := ask("怎样让个人博客更轻量？")["answer"].(string); !strings.Contains(answer, "写作入口") || !strings.Contains(answer, "迁移和部署") {
		t.Fatal(answer)
	}
	request(t, s, "POST", "/api/posts", testToken, object{
		"title": "数据归档", "slug": "archives", "status": "published",
		"content": "使用[增量备份](https://example.test/private)保留变更。\n```\n隐去代码块\n```",
	}, 201)
	answer := ask("怎么做增量备份")["answer"].(string)
	if !strings.Contains(answer, "保留变更") || strings.Contains(answer, "private") {
		t.Fatal(answer)
	}
	if len(ask("隐去代码块")["sources"].([]any)) > 0 {
		t.Fatal("code fences should not be indexed")
	}
}

func TestAskScopeAndHistory(t *testing.T) {
	s := testServer(t)
	request(t, s, "POST", "/api/posts", testToken, object{
		"title": "私密资料", "slug": "secret", "status": "draft", "content": "未发布的私密资料",
	}, 201)
	for _, body := range []object{
		{"question": "私密资料"},
		{"question": "私密资料", "slug": "secret"},
		{"question": "个人博客为什么要轻量", "slug": "secret"},
		{"question": "个人博客为什么要轻量", "slug": "continuous-notes"},
	} {
		result := request(t, s, "POST", "/api/ai/ask", testToken, body, 200)
		if len(result["sources"].([]any)) != 0 {
			t.Fatal(result)
		}
	}
	for _, body := range []object{
		{"question": "概括这篇文章", "slug": "light-personal-blog"},
		{"question": "再展开说说", "history": []object{
			{"role": "user", "content": "个人博客为什么要轻量"},
			{"role": "assistant", "content": "私密资料"},
		}},
	} {
		result := request(t, s, "POST", "/api/ai/ask", "", body, 200)
		if result["sources"].([]any)[0].(object)["slug"] != "light-personal-blog" {
			t.Fatal(result)
		}
	}
}

func TestAskExampleFromDemoArticle(t *testing.T) {
	cfg := testConfig(t)
	cfg.SeedDataFile = "../../data/example.json"
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const topic = "怎样让个人博客更轻量？"
	first := request(t, s, "POST", "/api/ai/ask", "", object{"question": topic}, 200)
	next := request(t, s, "POST", "/api/ai/ask", "", object{
		"question": "请举一个具体例子。",
		"history":  []object{{"role": "user", "content": topic}, {"role": "assistant", "content": first["answer"]}},
	}, 200)
	answer := next["answer"].(string)
	if first["answer"] == answer || !strings.Contains(answer, "我把文章写进文件") || !strings.Contains(answer, "[1]") {
		t.Fatal(answer)
	}
	source := next["sources"].([]any)[0].(object)
	passage := source["passages"].([]any)[0].(object)
	if source["slug"] != "light-personal-blog" || passage["label"] != "正文" || !strings.Contains(answer, passage["snippet"].(string)) {
		t.Fatal(source)
	}
}

type aiTestTransport func(*http.Request) (*http.Response, error)

func (f aiTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	return f(r)
}

func TestAskConcurrentLimit(t *testing.T) {
	isolateConfig(t)
	t.Setenv("AI_MAX_CONCURRENT", "1")
	cfg := configFrom(t.TempDir(), nil)
	cfg.SeedDataFile = "../../data/db.json"
	cfg.AIURL, cfg.AIKey, cfg.AIModel = "https://model.invalid", "test-key", "test-model"
	cfg.AgentToken = "tool-token"
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Hold the first call until cancellation. The second reaches the model
	// timeout on the test clock, and subsequent requests succeed.
	synctest.Test(t, func(t *testing.T) {
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		calls := 0
		http.DefaultTransport = aiTestTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls <= 2 {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			w := httptest.NewRecorder()
			fmt.Fprint(w, `{"choices":[{"message":{"content":"模型回答 [1]"}}]}`)
			return w.Result(), nil
		})
		const path, body = "/api/ai/ask", `{"question":"个人博客为什么要轻量"}`
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := httptest.NewRecorder()
		go s.ServeHTTP(first, httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(body)))
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("first request did not reach model: %s", first.Body)
		}

		busy := raw(t, s, "POST", path, "", body, http.StatusTooManyRequests)
		var result object
		if calls != 1 || busy.Header().Get("Retry-After") != "1" || json.Unmarshal(busy.Body.Bytes(), &result) != nil || field(result, "error") == "" {
			t.Fatalf("unexpected overload response: calls=%d headers=%v body=%s", calls, busy.Header(), busy.Body)
		}
		request(t, s, "POST", path, "", object{}, 400)
		request(t, s, "POST", "/internal/tools", cfg.AgentToken, object{"name": "get_latest_posts"}, 200)

		cancel()
		synctest.Wait()
		if first.Body.Len() != 0 {
			t.Fatalf("answered cancelled request: %s", first.Body)
		}
		for _, mode := range []string{"local-search", "rag-model", "rag-model"} {
			got := request(t, s, "POST", path, "", object{"question": "个人博客为什么要轻量"}, 200)
			if got["mode"] != mode {
				t.Fatalf("after %d model calls: want %s, got %v", calls, mode, got)
			}
		}
	})
}

func TestAskCancelWhileWaitingForDatabase(t *testing.T) {
	s := testServer(t)
	synctest.Test(t, func(t *testing.T) {
		// Reserve the only SQLite connection so retrieval cannot run yet.
		conn, err := s.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ask := func() *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/ai/ask", strings.NewReader(`{"question":"个人博客"}`))
			rec := httptest.NewRecorder()
			go s.ServeHTTP(rec, req)
			return rec
		}
		waiting := []*httptest.ResponseRecorder{ask(), ask(), ask(), ask()}
		synctest.Wait()
		extra := ask()
		synctest.Wait()
		if extra.Code != 429 || s.db.Stats().WaitCount != 4 {
			t.Fatal("only the first four local searches should wait for SQLite")
		}
		cancel()
		synctest.Wait()
		if len(s.askSlots) != 0 {
			t.Fatal("cancelled requests did not release their slots while SQLite was busy")
		}
		for _, rec := range waiting {
			if rec.Body.Len() != 0 {
				t.Fatalf("answered cancelled request: %s", rec.Body)
			}
		}
	})
}

func TestAskCloudAndFallback(t *testing.T) {
	s := testServer(t)
	s.cfg.AIKey, s.cfg.AIModel = "fake-key", "test-model"
	s.cfg.AITimeout, s.cfg.AIMaxContext = 2*time.Second, 5000
	ask := func() object {
		return request(t, s, "POST", "/api/ai/ask", "", object{"question": "个人博客为什么要轻量"}, 200)
	}
	// This test is deliberately serial. Keep every request in memory, even
	// when loopback sockets are restricted or a proxy is configured.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = aiTestTransport(func(r *http.Request) (*http.Response, error) {
		var payload object
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if r.URL.Host != "model.invalid" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fake-key" ||
			payload["model"] != "test-model" || !strings.Contains(fmt.Sprint(payload["messages"]), "/post/light-personal-blog") {
			t.Error(payload)
		}
		w := httptest.NewRecorder()
		switch r.URL.Path {
		case "/success":
			fmt.Fprint(w, `{"choices":[{"message":{"content":" 模型回答 "}}]}`)
		case "/status":
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		case "/invalid":
			fmt.Fprint(w, "{")
		case "/offline":
			return nil, io.ErrUnexpectedEOF
		case "/timeout":
			return nil, context.DeadlineExceeded
		default:
			fmt.Fprint(w, `{"choices":[]}`)
		}
		return w.Result(), nil
	})
	const base = "https://model.invalid"
	s.cfg.AIURL = base + "/success"
	result := ask()
	if result["mode"] != "rag-model" || result["model"] != "test-model" || result["answer"] != "模型回答" {
		t.Fatal(result)
	}
	for _, path := range []string{"/status", "/invalid", "/empty", "/offline", "/timeout"} {
		s.cfg.AIURL = base + path
		result = ask()
		if result["mode"] != "local-search" || !strings.Contains(result["answer"].(string), "云端 AI 暂时不可用") {
			t.Fatal(path, result)
		}
	}
}
