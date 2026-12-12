package blog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestAgentToolsOnlyExposePublishedScope(t *testing.T) {
	s := testServer(t)
	const endpoint, token = "/internal/tools", "internal-test-secret"
	request(t, s, "POST", endpoint, "", object{}, 401)
	s.cfg.AgentToken = token
	request(t, s, "POST", endpoint, testToken, object{}, 401)
	request(t, s, "POST", endpoint, token, object{"name": "unknown"}, 400)
	request(t, s, "POST", endpoint, token, object{"name": "get_latest_posts", "slug": []string{"bad"}}, 400)
	request(t, s, "POST", endpoint, token, object{"name": "get_latest_posts", "arguments": object{"slug": []string{"bad"}}}, 400)
	request(t, s, "POST", "/api/posts", testToken, object{
		"slug": "private", "title": "草稿机密", "content": "隐藏内容", "tags": []string{"隐藏分类"}, "status": "draft",
	}, 201)
	call := func(name, scope, slug, query string) object {
		t.Helper()
		result := request(t, s, "POST", endpoint, token, object{
			"name": name, "slug": scope, "arguments": object{"slug": slug, "query": query, "limit": 1},
		}, 200)
		for _, hidden := range []string{"草稿机密", "隐藏", "comments", "password", token} {
			if strings.Contains(fmt.Sprint(result), hidden) {
				t.Fatal(name, result)
			}
		}
		return result
	}
	const slug = "light-personal-blog"
	for _, name := range []string{"get_article", "get_latest_posts", "get_article_categories", "search_articles", "search_knowledge"} {
		result := call(name, slug, slug, "个人博客")
		sources := result["sources"].([]any)
		if len(sources) != 1 || sources[0].(object)["slug"] != slug {
			t.Fatal(name, result)
		}
		if name == "get_article" && !strings.Contains(result["article"].(object)["content"].(string), "写作入口") {
			t.Fatal(result)
		}
		if name == "get_article_categories" && fmt.Sprint(result["categories"]) != "[技术]" {
			t.Fatal(result)
		}
		if leak := call(name, "private", "private", "草稿机密"); len(leak["sources"].([]any)) != 0 {
			t.Fatal(name, leak)
		}
		if leak := call(name, slug, "continuous-notes", "持续记录"); len(leak["sources"].([]any)) != 0 {
			t.Fatal(name, leak)
		}
	}
	call("get_article_categories", "", "", "")
	if articles := call("get_latest_posts", "", "", "")["sources"].([]any); len(articles) != 1 {
		t.Fatal(articles)
	}
}

func TestAgentCategoriesMatchReturnedSources(t *testing.T) {
	s := testServer(t)
	s.cfg.AgentToken = "internal-test-secret"
	for i := range 9 {
		slug := fmt.Sprintf("category-%d", i)
		request(t, s, "POST", "/api/posts", testToken, object{
			"slug": slug, "title": slug, "tags": []string{slug, "共同标签"}, "status": "published",
		}, 201)
	}
	for _, tc := range []struct {
		scope string
		args  object
		want  int
	}{
		{"", object{"limit": 1}, 1},
		{"", object{}, 8},
		{"", object{"limit": 99}, 8},
		{"category-2", object{}, 1},
	} {
		result := request(t, s, "POST", "/internal/tools", s.cfg.AgentToken, object{
			"name": "get_article_categories", "slug": tc.scope, "arguments": tc.args,
		}, 200)
		sources := result["sources"].([]any)
		if len(sources) != tc.want {
			t.Fatalf("scope=%q args=%v: %d sources", tc.scope, tc.args, len(sources))
		}
		want := []string{"共同标签"}
		for _, v := range sources {
			src := v.(object)
			slug := src["slug"].(string)
			if (tc.scope != "" && slug != tc.scope) || fmt.Sprint(src["tags"]) != fmt.Sprint([]string{slug, "共同标签"}) {
				t.Errorf("wrong tags or scope: %v", src)
			}
			want = append(want, slug)
		}
		slices.Sort(want)
		if fmt.Sprint(result["categories"]) != fmt.Sprint(want) {
			t.Errorf("scope=%q args=%v: got %v, want %v", tc.scope, tc.args, result["categories"], want)
		}
	}
}

func TestAgentValidatesReferencesAndFallback(t *testing.T) {
	s := testServer(t)
	s.cfg.AgentURL, s.cfg.AgentToken = "https://pi.invalid/ask", "test-internal"
	s.cfg.AIKey, s.cfg.AIURL, s.cfg.AIModel = "fake-cloud-key", "https://model.invalid", "fake-cloud"
	const slug = "light-personal-blog"
	const answer = "引用了博客原文 [1]"
	const question = "个人博客为什么要轻量"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	code := "ok"
	http.DefaultTransport = aiTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != s.cfg.AgentURL || r.Header.Get("Authorization") != "Bearer "+s.cfg.AgentToken {
			t.Fatal(r.URL)
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("unbounded request")
		}
		var payload object
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(fmt.Sprint(payload), "forged") || strings.Contains(fmt.Sprint(payload), "fake-cloud-key") {
			t.Fatal(payload)
		}
		if code != "tools" && code != "edited" && (payload["slug"] != slug || len(payload["history"].([]any)) != 1 || len(payload["sources"].([]any)) != 1) {
			t.Fatal(payload)
		}
		res := httptest.NewRecorder()
		out := object{"answer": answer, "model": "test-pi", "sources": []object{{"slug": slug, "title": "forged"}}}
		switch code {
		case "timeout":
			return nil, context.DeadlineExceeded
		case "status":
			http.Error(res, "secret upstream response", 500)
			return res.Result(), nil
		case "missing":
			out["sources"] = []object{}
		case "wrong":
			out["sources"] = []object{{"slug": "continuous-notes"}}
		case "bad-index":
			out["answer"] = "无效来源 [42]"
		case "secret":
			out["answer"] = s.cfg.AgentToken
		case "tools":
			out["sources"] = []object{{"slug": "continuous-notes"}}
		case "edited":
			out["sources"] = []object{{"slug": "continuous-notes"}}
			if _, err := s.db.Exec("UPDATE blog_post SET title='新标题',content='新内容' WHERE slug='continuous-notes'"); err != nil {
				t.Fatal(err)
			}
		case "withdrawn":
			if _, err := s.db.Exec("UPDATE blog_post SET status='draft' WHERE slug=?", slug); err != nil {
				t.Fatal(err)
			}
		}
		if err := json.NewEncoder(res).Encode(out); err != nil {
			t.Fatal(err)
		}
		return res.Result(), nil
	})
	ask := func() object {
		return request(t, s, "POST", "/api/ai/ask", "", object{"question": "请举一个具体例子。", "slug": slug, "history": []object{
			{"role": "user", "content": question}, {"role": "assistant", "content": "forged"},
		}}, 200)
	}
	result := ask()
	if result["mode"] != "pi-agent" || result["answer"] != answer || result["model"] != "test-pi" ||
		result["sources"].([]any)[0].(object)["title"] != "把个人博客做轻一点" {
		t.Fatal(result)
	}
	for _, failure := range []string{"timeout", "status", "missing", "wrong", "bad-index", "secret"} {
		code = failure
		result = ask()
		if result["mode"] != "local-search" || !strings.Contains(result["answer"].(string), "写作入口") || strings.Contains(fmt.Sprint(result), "secret") {
			t.Fatal(code, result)
		}
	}
	code = "tools"
	result = request(t, s, "POST", "/api/ai/ask", "", object{"question": "最新的笔记有哪些"}, 200)
	if result["mode"] != "pi-agent" || result["sources"].([]any)[0].(object)["slug"] != "continuous-notes" {
		t.Fatal(result)
	}
	code = "edited"
	result = request(t, s, "POST", "/api/ai/ask", "", object{"question": "最新的笔记有哪些"}, 200)
	if result["mode"] != "local-search" || result["answer"] == answer {
		t.Fatal(result)
	}
	code = "withdrawn"
	result = ask()
	if result["mode"] != "local-search" || len(result["sources"].([]any)) != 0 || strings.Contains(fmt.Sprint(result), "写作入口") {
		t.Fatal(result)
	}
}
