package rag

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"
)

// A task identifies one published revision and one embedding profile. The hash
// also catches imports and edits that preserve the original timestamp.
const currentPost = `p.id=t.post_id AND p.status='published'
 AND p.updated_at=t.revision AND md5(p.content)=t.content_hash`

func (s *Service) reconcile(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM embedding_tasks t WHERE t.profile<>$1
  OR NOT EXISTS(SELECT 1 FROM blog_post p WHERE `+currentPost+`)`, s.profile); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO embedding_tasks(post_id,revision,content_hash,profile)
  SELECT id,updated_at,md5(content),$1 FROM blog_post p
  WHERE status='published' AND NOT EXISTS(SELECT 1 FROM embedding_tasks t WHERE t.post_id=p.id)
  ON CONFLICT(post_id) DO NOTHING`, s.profile)
	if err != nil {
		return err
	}
	return tx.Commit()
}

type job struct {
	id      int64
	attempt int
	content string
}

func (s *Service) lease() float64 { return s.cfg.Timeout.Seconds() + 30 }

// No remote work under a row lock. An expired running task can be reclaimed;
// the attempt number fences off results from the old worker.
func (s *Service) claim(ctx context.Context) (j job, err error) {
	err = s.db.QueryRowContext(ctx, `WITH pending AS (
   SELECT t.id,p.content FROM embedding_tasks t JOIN blog_post p ON `+currentPost+`
   WHERE t.profile=$1 AND state<>'ready' AND due_at<=now()
   ORDER BY due_at,t.id LIMIT 1 FOR UPDATE OF t SKIP LOCKED
  )
  UPDATE embedding_tasks t SET state='running',attempts=attempts+1,
    due_at=now()+$2 * interval '1 second'
  FROM pending WHERE t.id=pending.id RETURNING t.id,t.attempts,pending.content`,
		s.profile, s.lease()).Scan(&j.id, &j.attempt, &j.content)
	return
}

func (s *Service) storeBatch(ctx context.Context, j job, offset int, parts, vectors []string, final bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Partial batches remain invisible until the last commit changes state.
	state := "running"
	if final {
		state = "ready"
	}
	r, err := tx.ExecContext(ctx, `UPDATE embedding_tasks t SET state=$3,last_error='',due_at=now()+$4 * interval '1 second'
  FROM blog_post p WHERE t.id=$1 AND t.attempts=$2 AND t.state='running' AND `+currentPost,
		j.id, j.attempt, state, s.lease())
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	if offset == 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM post_chunks WHERE task_id=$1", j.id); err != nil {
			return err
		}
	}
	for i, text := range parts {
		if _, err = tx.ExecContext(ctx, `INSERT INTO post_chunks(task_id,position,passage,embedding)
   VALUES($1,$2,$3,$4::text::vector)`, j.id, offset+i, text, vectors[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Only sanitized provider diagnostics are safe in task rows and logs.
type providerError struct{ error }

func (s *Service) index(ctx context.Context, j job) error {
	parts := split(j.content, s.cfg.ChunkSize, s.cfg.Overlap)
	if len(parts) == 0 {
		return s.storeBatch(ctx, j, 0, nil, nil, true)
	}
	for start := 0; start < len(parts); start += 8 {
		end := min(start+8, len(parts))
		vectors, err := s.embed(ctx, parts[start:end])
		if err != nil {
			return providerError{err}
		}
		if err = s.storeBatch(ctx, j, start, parts[start:end], vectors, end == len(parts)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) process(ctx context.Context) error {
	// Always return to reconciliation, even during prolonged provider outages.
	for count := 0; count < 16 && ctx.Err() == nil; count++ {
		j, err := s.claim(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = s.index(ctx, j); err == nil || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		delay := 1 << min(j.attempt, 8)
		reason := "index write failed"
		var upstream providerError
		if errors.As(err, &upstream) {
			reason = upstream.Error()
		}
		if ctx.Err() != nil {
			delay = 0
			reason = "indexing interrupted"
		} else {
			log.Printf("rag: task %d: %s; retry in %ds", j.id, reason, delay)
		}
		// On shutdown release a live lease promptly; after a crash the lease expires.
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err = s.db.ExecContext(cleanup, `UPDATE embedding_tasks SET state='retry',due_at=now()+$3 * interval '1 second',last_error=$4
   WHERE id=$1 AND attempts=$2 AND state='running'`, j.id, j.attempt, float64(delay), reason)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) run(ctx context.Context) {
	defer close(s.done)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		err := s.reconcile(ctx)
		if err == nil {
			err = s.process(ctx)
		}
		if err != nil && ctx.Err() == nil {
			log.Print("rag: index synchronization failed; retrying")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
