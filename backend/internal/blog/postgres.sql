CREATE TABLE blog_sitesetting (
    id INTEGER PRIMARY KEY, title TEXT NOT NULL, description TEXT NOT NULL, public_url TEXT NOT NULL
);
CREATE TABLE blog_bloguser (
    id TEXT PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
    role TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE blog_session (
    id TEXT PRIMARY KEY, user_id TEXT NOT NULL, username TEXT NOT NULL, role TEXT NOT NULL,
    token_hash TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);
CREATE INDEX blog_session_token_hash_idx ON blog_session(token_hash);
CREATE TABLE blog_post (
    id TEXT PRIMARY KEY, title TEXT NOT NULL, slug TEXT UNIQUE NOT NULL,
    excerpt TEXT NOT NULL, content TEXT NOT NULL, tags JSONB NOT NULL CHECK(jsonb_typeof(tags)='array'),
    status TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
    published_at TIMESTAMPTZ
);
CREATE TABLE blog_comment (
    id TEXT PRIMARY KEY, author TEXT NOT NULL, content TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL, approved BOOLEAN NOT NULL, status TEXT NOT NULL,
    reviewed_at TIMESTAMPTZ, post_id TEXT NOT NULL REFERENCES blog_post(id)
);
CREATE INDEX blog_comment_post_id_idx ON blog_comment(post_id);
CREATE TABLE blog_captcha (
    id TEXT PRIMARY KEY, answer_hash TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL, used BOOLEAN NOT NULL, failures INTEGER NOT NULL
);
CREATE TABLE blog_ratelimit (
    key TEXT PRIMARY KEY, count INTEGER NOT NULL, expires_at TIMESTAMPTZ NOT NULL
);
