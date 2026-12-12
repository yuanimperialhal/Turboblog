// Package rag indexes public blog posts in PostgreSQL and retrieves matching
// passages. All model calls happen outside database transactions.
package rag

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	EmbeddingURL, EmbeddingKey, EmbeddingModel string
	RerankURL, RerankKey, RerankModel          string
	Dimensions, ChunkSize, Overlap, TopK, TopN int
	MinSimilarity                              float64
	Timeout                                    time.Duration
}

type Hit struct {
	Slug, Title, Text string
	Score             float64
}

type Service struct {
	db      *sql.DB
	cfg     Config
	client  *http.Client
	profile string
	cancel  context.CancelFunc
	done    chan struct{}
}

func (c Config) validate() error {
	valid := func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
	}
	if !valid(c.EmbeddingURL) || strings.TrimSpace(c.EmbeddingModel) == "" {
		return errors.New("embedding endpoint and model are required")
	}
	if (c.RerankURL != "" || c.RerankModel != "") && (!valid(c.RerankURL) || strings.TrimSpace(c.RerankModel) == "") {
		return errors.New("invalid rerank endpoint or model")
	}
	if !(c.MinSimilarity >= 0 && c.MinSimilarity <= 1) {
		return errors.New("invalid minimum cosine similarity")
	}
	if c.Dimensions < 1 || c.Dimensions > 16000 || c.ChunkSize < 1 || c.ChunkSize > 8192 || c.Overlap < 0 || c.Overlap >= c.ChunkSize || c.TopN < 1 || c.TopN > c.TopK || c.TopK > 100 || c.Timeout <= 0 {
		return errors.New("invalid embedding dimensions, chunking, retrieval limits or timeout")
	}
	return nil
}

//go:embed schema.sql
var schemaSQL string

func New(ctx context.Context, db *sql.DB, c Config) (*Service, error) {
	if c.EmbeddingURL == "" && c.EmbeddingModel == "" {
		return nil, nil
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	if db == nil {
		return nil, errors.New("RAG requires a PostgreSQL connection")
	}
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return nil, fmt.Errorf("initialize pgvector: %w", err)
	}
	// Changing the provider, model, dimension or splitter invalidates old vectors.
	spec := fmt.Sprintf("v1:%q:%q:%d:%d:%d", c.EmbeddingURL, c.EmbeddingModel, c.Dimensions, c.ChunkSize, c.Overlap)
	work, cancel := context.WithCancel(ctx)
	s := &Service{
		db: db, cfg: c, profile: fmt.Sprintf("%x", sha256.Sum256([]byte(spec))),
		client: &http.Client{Timeout: c.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		cancel: cancel, done: make(chan struct{}),
	}
	go s.run(work)
	return s, nil
}

func (s *Service) Close() {
	if s != nil {
		s.cancel()
		<-s.done
	}
}

// Prefer paragraph breaks, then line breaks. Bound long unbroken Markdown
// by rune count, and always advance even for large overlap settings.
func split(text string, size, overlap int) []string {
	chars := []rune(text)
	var parts []string
	for start := 0; start < len(chars); {
		end := min(start+size, len(chars))
		if end < len(chars) {
			line := 0
			for i := end - 1; i >= start+max(size/2, overlap); i-- {
				if chars[i] != '\n' {
					continue
				}
				if line == 0 {
					line = i + 1
				}
				if i > start && (chars[i-1] == '\n' || (i >= start+2 && chars[i-1] == '\r' && chars[i-2] == '\n')) {
					line = i + 1
					break
				}
			}
			if line != 0 {
				end = line
			}
		}
		if piece := strings.TrimSpace(string(chars[start:end])); piece != "" {
			parts = append(parts, piece)
		}
		if end == len(chars) {
			break
		}
		// Paragraph delimiters should not consume the overlap budget.
		for overlap > 0 && end > start+overlap+1 && (chars[end-1] == '\n' || chars[end-1] == '\r') {
			end--
		}
		start = end - overlap
	}
	return parts
}
