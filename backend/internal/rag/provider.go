package rag

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

var errDimensionsParameter = errors.New("embedding dimensions parameter rejected")

// Never return upstream bodies, request URLs or credentials in errors.
func (s *Service) post(ctx context.Context, endpoint, key string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid model request")
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return errors.New("model request failed")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity {
			// Some fixed-width providers reject OpenAI's optional dimensions.
			// Inspect only a bounded prefix; never persist or log the body.
			prefix, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			if strings.Contains(strings.ToLower(string(prefix)), "dimensions") {
				return errDimensionsParameter
			}
		}
		return fmt.Errorf("model HTTP status %d", res.StatusCode)
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return errors.New("invalid model response")
	}
	return nil
}

func (s *Service) embed(ctx context.Context, texts []string) ([]string, error) {
	c := s.cfg
	// Both fixed-width negotiation attempts share the worker's lease budget.
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	payload := map[string]any{"model": c.EmbeddingModel, "input": texts, "dimensions": c.Dimensions}
	var res struct {
		Data []struct {
			Index     *int
			Embedding []float32
		}
	}
	err := s.post(ctx, c.EmbeddingURL, c.EmbeddingKey, payload, &res)
	if errors.Is(err, errDimensionsParameter) {
		delete(payload, "dimensions")
		err = s.post(ctx, c.EmbeddingURL, c.EmbeddingKey, payload, &res)
	}
	if err != nil {
		return nil, err
	}
	if len(res.Data) != len(texts) {
		return nil, errors.New("wrong embedding count")
	}
	out := make([]string, len(texts))
	for i, d := range res.Data {
		if d.Index != nil {
			i = *d.Index
		}
		if i < 0 || i >= len(out) || out[i] != "" {
			return nil, errors.New("invalid embedding index")
		}
		if len(d.Embedding) != c.Dimensions {
			return nil, fmt.Errorf("wrong embedding dimensions: got %d, expected %d", len(d.Embedding), c.Dimensions)
		}
		var norm float64
		for _, v := range d.Embedding {
			norm += float64(v) * float64(v)
		}
		if norm == 0 || norm > math.MaxFloat32 {
			return nil, errors.New("invalid embedding norm")
		}
		// pgvector accepts the JSON array syntax as its text input.
		b, err := json.Marshal(d.Embedding)
		if err != nil {
			return nil, err
		}
		out[i] = string(b)
	}
	return out, nil
}

type candidate struct {
	Hit
	taskID int64
}

func (s *Service) rerank(ctx context.Context, q string, hits []candidate) []candidate {
	c := s.cfg
	n := min(c.TopN, len(hits))
	fallback := hits[:n]
	if c.RerankURL == "" || len(hits) == 0 {
		return fallback
	}
	// Reserve time to revalidate the vector results even if reranking hangs.
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(deadline)*3/4)
		defer cancel()
	}
	documents := make([]string, len(hits))
	for i, h := range hits {
		documents[i] = h.Text
	}
	payload := map[string]any{"model": c.RerankModel, "query": q, "documents": documents, "top_n": n}
	var res struct {
		Results []struct {
			Index *int
			Score *float64 `json:"relevance_score"`
		}
	}
	if s.post(ctx, c.RerankURL, c.RerankKey, payload, &res) != nil || len(res.Results) < n || len(res.Results) > len(hits) {
		return fallback
	}
	seen := make([]bool, len(hits))
	ranked := make([]candidate, 0, len(res.Results))
	for _, r := range res.Results {
		if r.Index == nil || r.Score == nil || *r.Index < 0 || *r.Index >= len(hits) || seen[*r.Index] {
			return fallback
		}
		seen[*r.Index] = true
		h := hits[*r.Index]
		h.Score = *r.Score
		ranked = append(ranked, h)
	}
	slices.SortStableFunc(ranked, func(a, b candidate) int { return cmp.Compare(b.Score, a.Score) })
	return ranked[:n]
}
