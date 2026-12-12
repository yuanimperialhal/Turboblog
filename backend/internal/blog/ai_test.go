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
