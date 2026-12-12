package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresLifecycle(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil {
		t.Fatal("bad TEST_DATABASE_URL")
	}
	schema := fmt.Sprintf("test_rag_%d", time.Now().UnixNano())
	cfg.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec(`CREATE TABLE blog_post (
  id text PRIMARY KEY,title text,slug text,content text,updated_at timestamptz DEFAULT now(),status text);
  INSERT INTO blog_post(id,title,slug,content,status) VALUES
  ('a','甲','one','需要索引','published'),
  ('b','乙','two','绝密草稿','draft')`)
	c := config()
	c.MinSimilarity = 0.35
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var fail, hideDuringRank, slowRank atomic.Bool
	fail.Store(true)
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/rerank" {
			if slowRank.Swap(false) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			if hideDuringRank.Swap(false) {
				if _, e := db.Exec("UPDATE blog_post SET status='draft' WHERE id='a'"); e != nil {
					t.Error(e)
				}
			}
			return response(`{"results":[{"index":0,"relevance_score":0.9}]}`), nil
		}
		var body struct {
			Input      []string
			Dimensions int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Input) != 1 {
			t.Error("invalid batch")
			return response("{}"), nil
		}
		if strings.Contains(body.Input[0], "绝密") {
			t.Error("draft sent to upstream")
		}
		if fail.Load() && body.Input[0] != "问题" {
			return response("{}"), nil
		}
		v := "[1,0]"
		if body.Dimensions == 3 {
			v = "[1,0,1]"
		}
		if body.Input[0] == "无关查询" {
			v = "[0.1,1,0]"
		}
		return response(`{"data":[{"index":0,"embedding":` + v + `}]}`), nil
	})
	c.RerankModel = "mock"
	c.RerankURL = "https://model.invalid/rerank"
	var svc *Service
	start := func() {
		t.Helper()
		svc, err = New(t.Context(), db, c)
		if err != nil {
			t.Fatal(err)
		}
	}
	defer func() { svc.Close() }()
	wait := func(sql string) {
		t.Helper()
		for until := time.Now().Add(12 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
			var ok bool
			if err := db.QueryRow(sql).Scan(&ok); err != nil {
				t.Fatal(err)
			}
			if ok {
				return
			}
		}
		t.Fatal("timeout waiting for", sql)
	}
	search := func(slug string) []Hit {
		t.Helper()
		hits, err := svc.Search(t.Context(), "问题", slug)
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	const ready = `SELECT count(*)=1 FROM embedding_tasks WHERE state='ready'`
	start()
	wait(`SELECT count(*)=1 FROM embedding_tasks WHERE state='retry' AND attempts>0`)
	wait(`SELECT count(*)=1 FROM embedding_tasks WHERE last_error='wrong embedding count'`)
	svc.Close()
	fail.Store(false)
	start()
	wait(ready)
	if got := search(""); len(got) != 1 || got[0].Slug != "one" || got[0].Text != "需要索引" {
		t.Fatalf("missing published passage: %+v", got)
	}
	if len(search("two")) > 0 {
		t.Fatal("scope ignored")
	}
	slowRank.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if hits, err := svc.Search(ctx, "问题", "one"); err != nil || len(hits) != 1 || hits[0].Text != "需要索引" {
		t.Fatalf("slow reranker prevented vector fallback: %v %v", hits, err)
	}
	svc.Close()
	exec("UPDATE blog_post SET content='新版本',updated_at=clock_timestamp() WHERE id='a'")
	fail.Store(true)
	start()
	wait(`SELECT count(*)=1 FROM embedding_tasks WHERE state='retry'`)
	if len(search("")) > 0 {
		t.Fatal("old revision still visible")
	}
	fail.Store(false)
	wait(ready)
	if got := search(""); len(got) != 1 || got[0].Text != "新版本" {
		t.Fatal(got)
	}
	svc.Close()
	c.EmbeddingModel = "new-model"
	c.Dimensions = 3
	start()
	wait(`SELECT count(*)=1 FROM post_chunks WHERE vector_dims(embedding)=3`)
	if hits, err := svc.Search(t.Context(), "无关查询", ""); err != nil || len(hits) > 0 {
		t.Fatal("irrelevant citations", hits, err)
	}
	if got := search("one"); len(got) != 1 || got[0].Text != "新版本" {
		t.Fatal(got)
	}
	hideDuringRank.Store(true)
	if len(search("")) > 0 {
		t.Fatal("article hidden during rerank returned")
	}
	wait(`SELECT count(*)=0 FROM post_chunks`)
	exec("UPDATE blog_post SET status='published', content='其他文章' WHERE id='b'")
	wait(ready)
	if got := search("two"); len(got) != 1 || got[0].Text != "其他文章" {
		t.Fatal(got)
	}
	exec("DELETE FROM blog_post WHERE id='b'")
	if len(search("")) > 0 {
		t.Fatal("deleted article still returned")
	}
	wait(`SELECT count(*)=0 FROM embedding_tasks`)
}
