package blog

import (
	"context"
	"strings"
	"testing"
	"time"

	"turboblog/internal/rag"
)

func TestKnowledgeCurrentPublicHitsOnly(t *testing.T) {
	s := testServer(t)
	const topic = "怎样让个人博客更轻量"
	const scope = "continuous-notes"
	const snippet = "一个想法、一段引用、一次失败的排查"
	request(t, s, "POST", "/api/posts", testToken, object{
		"slug": "private", "title": "机密", "content": "隐藏段落", "status": "draft",
	}, 201)
	search := func(ctx context.Context, q, slug string) ([]rag.Hit, error) {
		if _, ok := ctx.Deadline(); !ok || q != topic || slug != scope {
			t.Fatal(q, slug)
		}
		return []rag.Hit{
			{Slug: "private", Text: "隐藏段落"},
			{Slug: "light-personal-blog", Text: "写作入口"},
			{Slug: scope, Text: "过期片段"},
			{Slug: scope, Title: "错误标题", Text: snippet},
			{Slug: scope, Text: snippet},
		}, nil
	}
	sources, _, err := s.retrieve(context.Background(), []string{topic}, scope, search)
	if err != nil || len(sources) != 1 || sources[0].Title != "关于持续记录" || len(sources[0].Passages) != 1 ||
		!strings.Contains(localAnswer(sources), snippet) {
		t.Fatal(sources, err)
	}
	failSearch := func(context.Context, string, string) ([]rag.Hit, error) { return nil, context.DeadlineExceeded }
	sources, _, err = s.retrieve(context.Background(), []string{topic}, "", failSearch)
	if err != nil || len(sources) == 0 || sources[0].Slug != "light-personal-blog" {
		t.Fatal(sources, err)
	}
}

func TestKnowledgeIncludesCurrentFollowUp(t *testing.T) {
	s := testServer(t)
	s.cfg.AITimeout = 90 * time.Second
	if s.aiTimeout() != s.cfg.AITimeout {
		t.Error("AI timeout was overridden")
	}
	queries := []string{"个人博客为什么要轻量", "那数据库怎么迁移呢？"}
	search := func(ctx context.Context, query, slug string) ([]rag.Hit, error) {
		if query != strings.Join(queries, "\n") {
			t.Errorf("missing follow-up: %q", query)
		}
		return nil, nil
	}
	if _, _, err := s.retrieve(context.Background(), queries, "", search); err != nil {
		t.Fatal(err)
	}
}
