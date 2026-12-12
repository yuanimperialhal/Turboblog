CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;

CREATE TABLE IF NOT EXISTS embedding_tasks (
    id bigserial PRIMARY KEY,
    post_id text NOT NULL UNIQUE REFERENCES blog_post(id) ON DELETE CASCADE,
    revision timestamptz NOT NULL,
    content_hash text NOT NULL,
    profile text NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','retry','ready')),
    attempts integer NOT NULL DEFAULT 0,
    due_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS embedding_tasks_due_idx ON embedding_tasks (due_at) WHERE state <> 'ready';
ALTER TABLE embedding_tasks ADD COLUMN IF NOT EXISTS last_error text NOT NULL DEFAULT '';

-- Dimension-free storage allows switching models without dropping the table.
-- Only vectors for a matching profile and dimension participate in a search.
CREATE TABLE IF NOT EXISTS post_chunks (
    task_id bigint NOT NULL REFERENCES embedding_tasks(id) ON DELETE CASCADE,
    position integer NOT NULL,
    passage text NOT NULL,
    embedding vector NOT NULL,
    PRIMARY KEY (task_id,position)
);
