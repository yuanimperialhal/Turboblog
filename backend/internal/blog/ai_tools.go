package blog

import (
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"
)

// agentTool is deliberately separate from the administrator APIs. Only
// published article fields are available, even with a valid service token.
func (s *Server) agentTool(w http.ResponseWriter, r *http.Request) error {
	auth := r.Header.Get("Authorization")
	if strings.TrimSpace(s.cfg.AgentToken) == "" ||
		subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+s.cfg.AgentToken)) != 1 {
		return fail(http.StatusUnauthorized, "Unauthorized")
	}
	body, err := s.body(r)
	if err != nil {
		return err
	}
	name := field(body, "name")
	switch name {
	case "search_knowledge", "get_article", "search_articles", "get_latest_posts", "get_article_categories":
	default:
		return fail(http.StatusBadRequest, "Unknown tool")
	}
	args, ok := body["arguments"].(object)
	if !ok && body["arguments"] != nil {
		return fail(http.StatusBadRequest, "Invalid tool arguments")
	}
	scope, ok := body["slug"].(string)
	if !ok && body["slug"] != nil {
		return fail(http.StatusBadRequest, "Invalid article scope")
	}
	scope = strings.TrimSpace(scope)
	target, ok := args["slug"].(string)
	if !ok && args["slug"] != nil {
		return fail(http.StatusBadRequest, "Invalid article scope")
	}
	target = strings.TrimSpace(target)
	sources := []aiSource{}
	result := object{"sources": sources}
	if scope != "" && target != "" && scope != target {
		return reply(w, http.StatusOK, result)
	}
	scope = first(scope, target)
	query := questionText(args["query"])
	if name == "get_article" && scope == "" || (name == "search_articles" || name == "search_knowledge") && query == "" {
		return reply(w, http.StatusOK, result)
	}
	limit := maxAISources
	if n, ok := args["limit"].(float64); ok && n >= 1 && n < float64(limit) {
		limit = int(n)
	}
	if name == "search_knowledge" {
		hits, _, err := s.knowledge(r.Context(), []string{query}, scope)
		if err != nil {
			return err
		}
		result["sources"] = hits[:min(len(hits), limit)]
		return reply(w, http.StatusOK, result)
	}
	filter := ""
	if name == "search_articles" {
		filter = query
	}
	posts, err := s.posts(false, filter)
	if err != nil {
		return err
	}
	categories := []string{}
	for _, p := range posts {
		if p.Status != "published" || (scope != "" && p.Slug != scope) {
			continue
		}
		source := articleSource(p)
		switch name {
		case "get_article":
			result["article"] = object{"slug": p.Slug, "title": p.Title, "content": clipped(p.Content, s.cfg.AIMaxContext), "excerpt": p.Excerpt, "tags": p.Tags}
		case "get_article_categories":
			source.Tags = p.Tags
			categories = append(categories, source.Tags...)
		}
		sources = append(sources, source)
		if len(sources) == limit {
			break
		}
	}
	if name == "get_article_categories" {
		slices.Sort(categories)
		result["categories"] = slices.Compact(categories)
	}
	result["sources"] = sources
	return reply(w, http.StatusOK, result)
}
