CREATE TABLE blog_sitesetting (
    id INTEGER PRIMARY KEY, title TEXT NOT NULL, description TEXT NOT NULL, public_url TEXT NOT NULL
);
CREATE TABLE blog_bloguser (
    id TEXT PRIMARY KEY NOT NULL, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
    role TEXT NOT NULL, created_at DATETIME NOT NULL
);
CREATE TABLE blog_session (
    id TEXT PRIMARY KEY NOT NULL, user_id TEXT NOT NULL, username TEXT NOT NULL, role TEXT NOT NULL,
    token_hash TEXT NOT NULL, created_at DATETIME NOT NULL, expires_at DATETIME NOT NULL,
    revoked_at DATETIME
);
CREATE INDEX blog_session_token_hash_idx ON blog_session(token_hash);
CREATE TABLE blog_post (
    id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, slug TEXT UNIQUE NOT NULL,
    excerpt TEXT NOT NULL, content TEXT NOT NULL, tags JSON NOT NULL CHECK(json_valid(tags)),
    status TEXT NOT NULL, created_at DATETIME NOT NULL, updated_at DATETIME NOT NULL,
    published_at DATETIME
);
CREATE TABLE blog_comment (
    id TEXT PRIMARY KEY NOT NULL, author TEXT NOT NULL, content TEXT NOT NULL,
    created_at DATETIME NOT NULL, approved BOOLEAN NOT NULL, status TEXT NOT NULL,
    reviewed_at DATETIME, post_id TEXT NOT NULL REFERENCES blog_post(id)
);
CREATE INDEX blog_comment_post_id_idx ON blog_comment(post_id);
CREATE TABLE blog_captcha (
    id TEXT PRIMARY KEY NOT NULL, answer_hash TEXT NOT NULL, created_at DATETIME NOT NULL,
    expires_at DATETIME NOT NULL, used BOOLEAN NOT NULL, failures INTEGER NOT NULL
);
CREATE TABLE blog_ratelimit (
    key TEXT PRIMARY KEY NOT NULL, count INTEGER NOT NULL, expires_at DATETIME NOT NULL
);
