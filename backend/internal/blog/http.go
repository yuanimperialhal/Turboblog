package blog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"turboblog/internal/rag"
)

type Server struct {
	cfg      Config
	db       *sql.DB
	rag      *rag.Service
	mux      *http.ServeMux
	askSlots chan struct{}
}

type object = map[string]any
type endpoint func(http.ResponseWriter, *http.Request) error

func New(c Config) (*Server, error) {
	db, err := openDatabase(c)
	if err != nil {
		return nil, err
	}
	if c.AIMaxConcurrent <= 0 {
		c.AIMaxConcurrent = defaultAIMaxConcurrent
	}
	s := &Server{cfg: c, db: db, mux: http.NewServeMux(), askSlots: make(chan struct{}, c.AIMaxConcurrent)}
	if c.DatabaseURL != "" {
		if err := s.registerChats(); err != nil {
			db.Close()
			return nil, errors.New("chat initialization failed; check PostgreSQL schema and permissions")
		}
		s.rag, err = rag.New(context.Background(), db, c.RAG)
		if err != nil {
			db.Close()
			return nil, errors.New("retrieval initialization failed; check pgvector and embedding settings")
		}
	}
	s.routes()
	return s, nil
}

func (s *Server) Close() error {
	if s.rag != nil {
		s.rag.Close()
	}
	return s.db.Close()
}

type apiError struct {
	code    int
	message string
}

func (e *apiError) Error() string { return e.message }

func fail(code int, msg string) error { return &apiError{code, msg} }

func reply(w http.ResponseWriter, code int, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, err = w.Write(b)
	return err
}

func (s *Server) body(r *http.Request) (object, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, int64(s.cfg.BodyLimit)+1))
	if len(b) > s.cfg.BodyLimit {
		return nil, fail(400, "Body is too large")
	}
	if err == nil && len(b) == 0 {
		return object{}, nil
	}
	var data object
	if err != nil || !utf8.Valid(b) || json.Unmarshal(b, &data) != nil || data == nil {
		return nil, fail(400, "Invalid JSON body")
	}
	return data, nil
}

func field(data object, key string) string {
	value, _ := data[key].(string)
	return value
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.ContentLength > int64(s.cfg.BodyLimit) {
		reply(w, 400, object{"error": "Body is too large"})
		return
	}
	for _, part := range strings.Split(r.URL.Path, "/") {
		if strings.HasPrefix(part, ".") || strings.ContainsAny(part, "\\:\x00") {
			reply(w, 404, object{"error": "Route not found"})
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func wrap(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			var e *apiError
			if !errors.As(err, &e) {
				// Driver and network errors may include credentials or request data.
				log.Printf("request failed: %s (%T)", r.Pattern, err)
				e = &apiError{500, "Internal server error"}
			}
			reply(w, e.code, object{"error": e.message})
		}
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /internal/tools", wrap(s.agentTool))
	s.mux.HandleFunc("/internal/", wrap(func(http.ResponseWriter, *http.Request) error { return fail(404, "Route not found") }))
	paths := object{}
	var docs strings.Builder
	docs.WriteString(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Turbo Blog API</title><h1>Turbo Blog API</h1><p>带锁的接口需提供 Authorization: Bearer &lt;token&gt;。<a href="/openapi.json">OpenAPI JSON</a></p><ul>`)
	for _, route := range []struct {
		pattern   string
		handler   endpoint
		protected bool
	}{
		{"GET /api/health", s.info, false},
		{"GET /api/storage", s.info, false},
		{"GET /api/site", s.info, false},
		{"POST /api/ai/ask", s.ask, false},
		{"POST /api/auth/login", s.login, false},
		{"GET /api/auth/me", s.me, false},
		{"POST /api/auth/logout", s.logout, false},
		{"POST /api/admin/users", s.createUser, true},
		{"GET /api/posts", s.listPosts, false},
		{"GET /api/posts/{key}", s.detail, false},
		{"POST /api/posts", s.savePost, true},
		{"PUT /api/posts/{key}", s.savePost, true},
		{"DELETE /api/posts/{key}", s.deletePost, true},
		{"GET /api/captcha", s.captcha, false},
		{"POST /api/posts/{key}/comments", s.comment, false},
		{"GET /api/admin/comments", s.listComments, true},
		{"PUT /api/admin/comments/{id}", s.review, true},
		{"DELETE /api/admin/comments/{id}", s.deleteComment, true},
		{"POST /api/uploads", s.upload, true},
		{"GET /api/rss.xml", s.feed, false}, {"GET /rss.xml", s.feed, false},
		{"GET /api/sitemap.xml", s.feed, false}, {"GET /sitemap.xml", s.feed, false},
		{"GET /api/robots.txt", s.feed, false}, {"GET /robots.txt", s.feed, false},
	} {
		method, path, _ := strings.Cut(route.pattern, " ")
		fn := route.handler
		op := object{"responses": object{"default": object{"description": "Response"}}}
		lock := ""
		if route.protected {
			fn = s.protected(fn)
			op["security"] = []object{{"bearerAuth": []string{}}}
			lock = " 🔒"
		}
		for _, param := range []string{"key", "id"} {
			if strings.Contains(path, "{"+param+"}") {
				op["parameters"] = []object{{"name": param, "in": "path", "required": true, "schema": object{"type": "string"}}}
			}
		}
		if paths[path] == nil {
			paths[path] = object{}
		}
		paths[path].(object)[strings.ToLower(method)] = op
		fmt.Fprintf(&docs, "<li><code>%s</code>%s</li>", route.pattern, lock)
		s.mux.HandleFunc(route.pattern, wrap(fn))
	}
	docs.WriteString("</ul></html>")
	s.mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, docs.String())
	})
	s.mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, object{"openapi": "3.1.0", "info": object{"title": "Turbo Blog API", "version": "1.0.0"}, "paths": paths, "components": object{"securitySchemes": object{"bearerAuth": object{"type": "http", "scheme": "bearer"}}}})
	})
	s.mux.HandleFunc("/", wrap(s.static))
}

func (s *Server) info(w http.ResponseWriter, r *http.Request) error {
	switch r.URL.Path {
	case "/api/health":
		return reply(w, 200, object{"ok": true, "service": "study-blog-api"})
	case "/api/storage":
		adapter := "go-sqlite"
		if s.cfg.DatabaseURL != "" {
			adapter = "go-postgres"
		}
		return reply(w, 200, object{"ok": true, "adapter": adapter, "file": "", "upgradeTargets": []string{"SQLite", "PostgreSQL"}, "postgresReady": s.cfg.DatabaseURL != "", "vectorEnabled": s.rag != nil})
	}
	site, err := s.site()
	if err != nil {
		return err
	}
	return reply(w, 200, site)
}
