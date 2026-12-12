package rag

import (
	"context"
	"strconv"
	"strings"
)

func (s *Service) Search(ctx context.Context, question, slug string) ([]Hit, error) {
	if s == nil || strings.TrimSpace(question) == "" {
		return nil, nil
	}
	q, err := s.embed(ctx, []string{question})
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,p.slug,p.title,c.passage,
    1-(c.embedding <=> $1::text::vector) AS score
  FROM post_chunks c JOIN embedding_tasks t ON t.id=c.task_id
  JOIN blog_post p ON `+currentPost+`
  WHERE t.state='ready' AND t.profile=$2 AND vector_dims(c.embedding)=$3
   AND ($4::text='' OR p.slug=$4)
  ORDER BY score DESC,t.id,c.position LIMIT $5`, q[0], s.profile, s.cfg.Dimensions, slug, s.cfg.TopK)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []candidate
	for rows.Next() {
		var hit candidate
		if err := rows.Scan(&hit.taskID, &hit.Slug, &hit.Title, &hit.Text, &hit.Score); err != nil {
			return nil, err
		}
		if hit.Score > 0 && hit.Score >= s.cfg.MinSimilarity {
			hits = append(hits, hit)
		}
	}
	if err := rows.Err(); err != nil || len(hits) == 0 {
		return nil, err
	}
	hits = s.rerank(ctx, question, hits)

	// Re-read publication state after reranking: authors can edit, withdraw or
	// delete an article while the external request is in flight.
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = strconv.FormatInt(h.taskID, 10)
	}
	visible, err := s.db.QueryContext(ctx, `SELECT t.id,p.slug,p.title
  FROM embedding_tasks t JOIN blog_post p ON `+currentPost+`
  WHERE t.id=ANY($1::text::bigint[]) AND t.state='ready' AND ($2::text='' OR p.slug=$2)`,
		"{"+strings.Join(ids, ",")+"}", slug)
	if err != nil {
		return nil, err
	}
	defer visible.Close()
	sources := make(map[int64]Hit)
	for visible.Next() {
		var id int64
		var h Hit
		if err := visible.Scan(&id, &h.Slug, &h.Title); err != nil {
			return nil, err
		}
		sources[id] = h
	}
	if err = visible.Err(); err != nil {
		return nil, err
	}
	result := make([]Hit, 0, len(hits))
	for _, h := range hits {
		if src, ok := sources[h.taskID]; ok {
			src.Text, src.Score = h.Text, h.Score
			result = append(result, src)
		}
	}
	return result, nil
}
