package blog

import (
	"context"
	"slices"
	"strings"
	"time"

	"turboblog/internal/rag"
)

const maxAISources = 8

type knowledgeSearch func(context.Context, string, string) ([]rag.Hit, error)

func (s *Server) knowledge(ctx context.Context, questions []string, scope string) ([]aiSource, []Post, error) {
	var search knowledgeSearch
	if s.rag != nil {
		search = s.rag.Search
	}
	return s.retrieve(ctx, questions, scope, search)
}

func (s *Server) retrieve(ctx context.Context, questions []string, scope string, search knowledgeSearch) ([]aiSource, []Post, error) {
	var hits []rag.Hit
	if search != nil {
		// Keep part of the overall budget available for generation.
		searchCtx, cancel := context.WithTimeout(ctx, min(8*time.Second, s.aiTimeout()/2))
		results, err := search(searchCtx, strings.Join(questions, "\n"), scope)
		cancel()
		if err == nil {
			hits = results
		}
	}
	// Re-read public posts after the embedding/reranking request. A removed
	// or overwritten chunk must never be supplied to the model.
	posts, err := s.postsContext(ctx, false, "")
	if err != nil {
		return nil, nil, err
	}
	local := findSources(posts, questions, scope)
	if len(hits) == 0 {
		return local, posts, nil
	}
	current := publicBySlug(posts, scope)
	byTitle := aiByTitle.FindStringSubmatch(questions[0])
	sources := make([]aiSource, 0, maxAISources)
	index := make(map[string]int)
	for _, hit := range hits {
		p, ok := current[hit.Slug]
		text := strings.TrimSpace(hit.Text)
		if !ok || text == "" || !strings.Contains(p.Content, text) || (byTitle != nil && byTitle[1] != p.Title) {
			continue
		}
		i, exists := index[p.Slug]
		if !exists {
			if len(sources) >= maxAISources {
				continue
			}
			i = len(sources)
			index[p.Slug] = i
			sources = append(sources, sourceFor(p))
		}
		passage := aiPassage{"正文", clipped(text, 1200), 1}
		if len(sources[i].Passages) < 2 && !slices.Contains(sources[i].Passages, passage) {
			sources[i].Passages = append(sources[i].Passages, passage)
		}
	}
	for _, source := range local {
		if _, exists := index[source.Slug]; !exists && len(sources) < maxAISources {
			sources = append(sources, source)
		}
	}
	return sources, posts, nil
}

func publicBySlug(posts []Post, scope string) map[string]Post {
	current := make(map[string]Post)
	for _, p := range posts {
		if p.Status == "published" && (scope == "" || p.Slug == scope) {
			current[p.Slug] = p
		}
	}
	return current
}

func sourceFor(p Post) aiSource {
	return aiSource{Title: p.Title, Slug: p.Slug, URL: "/post/" + p.Slug, Excerpt: p.Excerpt}
}

func articleSource(p Post) aiSource {
	source := sourceFor(p)
	label, snippet := "摘要", p.Excerpt
	if snippet == "" {
		label, snippet = "正文", p.Content
	}
	if snippet == "" {
		label, snippet = "标题", p.Title
	}
	source.Passages = []aiPassage{{label, clipped(snippet, 500), 1}}
	return source
}
