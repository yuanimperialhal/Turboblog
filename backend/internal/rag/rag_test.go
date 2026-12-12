package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func config() Config {
	return Config{EmbeddingURL: "https://model.invalid/embeddings", EmbeddingKey: "fake", EmbeddingModel: "embed",
		Dimensions: 2, ChunkSize: 100, Overlap: 10, TopK: 10, TopN: 2, Timeout: time.Second}
}

func TestDisabledAndInvalid(t *testing.T) {
	svc, err := New(t.Context(), nil, Config{})
	if err != nil || svc != nil {
		t.Fatal("no embedding should be disabled")
	}
	svc.Close()
	for _, change := range []func(*Config){
		func(c *Config) { c.EmbeddingModel = "" }, func(c *Config) { c.EmbeddingURL = "file:///invalid" },
		func(c *Config) { c.Dimensions = 0 }, func(c *Config) { c.Overlap = c.ChunkSize },
		func(c *Config) { c.TopN = c.TopK + 1 }, func(c *Config) { c.Timeout = 0 },
	} {
		c := config()
		change(&c)
		if c.validate() == nil {
			t.Fatal("invalid config accepted")
		}
	}
}

func TestMarkdownChunks(t *testing.T) {
	text := "第一段文字\n\n第二段文字和后续的说明🌳内容"
	chunks := split(text, 10, 2)
	if len(chunks) < 3 || strings.TrimSpace(chunks[0]) != "第一段文字" {
		t.Fatalf("paragraph boundary: %q", chunks)
	}
	if !strings.HasPrefix(chunks[1], "文字") {
		t.Errorf("paragraph overlap lost: %q", chunks)
	}
	for _, chunk := range chunks {
		if !strings.Contains(text, chunk) || !utf8.ValidString(chunk) || utf8.RuneCountInString(chunk) > 10 || strings.TrimSpace(chunk) == "" {
			t.Fatalf("not an original passage: %q", chunk)
		}
	}
	if got := strings.Join(split("123456789", 5, 2), "|"); got != "12345|45678|789" {
		t.Fatal(got)
	}
	if len(split(" \n ", 5, 1)) != 0 {
		t.Error("blank document")
	}
}

func TestFixedDimensionsAndRedactedFailures(t *testing.T) {
	c := config()
	var mode string
	var calls int
	s := &Service{cfg: c, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		b, _ := io.ReadAll(r.Body)
		if mode == "denied" {
			res := response("secret credentials")
			res.StatusCode = 401
			return res, nil
		}
		if strings.Contains(string(b), "dimensions") {
			res := response(`{"error":{"message":"unsupported dimensions parameter: secret"}}`)
			res.StatusCode = 422
			return res, nil
		}
		if mode == "bad width" {
			return response(`{"data":[{"embedding":[1,2,3]}]}`), nil
		}
		return response(`{"data":[{"embedding":[2,1]}]}`), nil
	})}}
	run := func() error { _, err := s.embed(t.Context(), []string{"甲"}); return err }
	if err := run(); err != nil || calls != 2 {
		t.Errorf("fixed dimension provider: %v", err)
	}
	mode = "denied"
	calls = 0
	if err := run(); err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "secret") || calls != 1 {
		t.Errorf("unexpected auth error %v", err)
	}
	mode = "bad width"
	if err := run(); err == nil || !strings.Contains(err.Error(), "got 3") || !strings.Contains(err.Error(), "expected 2") {
		t.Errorf("missing dimension diagnostic %v", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	return f(r)
}
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func TestEmbeddingContract(t *testing.T) {
	c := config()
	var answer string
	s := &Service{cfg: c, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Input      []string
			Model      string
			Dimensions int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Authorization") != "Bearer fake" || r.Method != "POST" || body.Model != "embed" || body.Dimensions != 2 || strings.Join(body.Input, "-") != "甲-乙" {
			t.Errorf("unexpected request: %+v", body)
		}
		return response(answer), nil
	})}}
	run := func() ([]string, error) { return s.embed(t.Context(), []string{"甲", "乙"}) }
	answer = `{"data":[{"index":1,"embedding":[2,1]},{"index":0,"embedding":[1,2]}]}`
	if vectors, err := run(); err != nil || fmt.Sprint(vectors) != "[[1,2] [2,1]]" {
		t.Fatal(vectors, err)
	}
	for _, answer = range []string{`{}`, `{"data":[{"embedding":[1,2]}]}`,
		`{"data":[{"index":0,"embedding":[1,2]},{"index":0,"embedding":[1,2]}]}`,
		`{"data":[{"index":0,"embedding":[1]},{"index":1,"embedding":[1,2]}]}`,
		`{"data":[{"index":0,"embedding":[0,0]},{"index":1,"embedding":[1,2]}]}`,
	} {
		if _, err := run(); err == nil {
			t.Fatalf("accepted malformed vectors %s", answer)
		}
	}
}

func TestRerankAndFallback(t *testing.T) {
	c := config()
	c.RerankURL = "https://rank.invalid"
	c.RerankModel = "rank"
	c.RerankKey = "other"
	answer := `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.2}]}`
	s := &Service{cfg: c, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer other" || strings.Contains(string(body), "embedding") || !strings.Contains(string(body), `"documents":["甲","乙"]`) {
			t.Errorf("invalid rerank request %s", body)
		}
		return response(answer), nil
	})}}
	hits := []candidate{{Hit: Hit{Text: "甲"}}, {Hit: Hit{Text: "乙"}}}
	run := func() []candidate { return s.rerank(context.Background(), "问题", hits) }
	if got := run(); got[0].Text != "乙" || got[0].Score != 0.9 {
		t.Fatal(got)
	}
	for _, answer = range []string{"", `{"results":[{"index":9}]}`, `{"results":[{"index":1},{"index":1}]}`} {
		if got := run(); len(got) != 2 || got[0].Text != "甲" {
			t.Fatalf("did not fall back: %+v", got)
		}
	}
}
