package blog

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const chatSchema = `
SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || '.turbo_chats', 0));
CREATE TABLE IF NOT EXISTS chat_sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES blog_bloguser(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS chat_sessions_user_time ON chat_sessions(user_id, created_at DESC);
CREATE TABLE IF NOT EXISTS chat_messages (
    session_id TEXT NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
    ordinal SMALLINT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('user','assistant')),
    content TEXT NOT NULL,
    PRIMARY KEY(session_id,ordinal)
);`

type chatSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Only PostgreSQL servers register these endpoints. A direct administration
// token has no personal identity, so a non-revoked login session is required.
func (s *Server) registerChats() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, chatSchema); err != nil {
		return err
	}
	register := func(pattern string, fn func(http.ResponseWriter, *http.Request, string) error) {
		s.mux.HandleFunc(pattern, wrap(func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Cache-Control", "private, no-store")
			token := bearer(r)
			if token == "" || s.adminToken(token) {
				return fail(401, "Login required")
			}
			var user, role string
			err := s.db.QueryRowContext(r.Context(), `
                SELECT u.id,u.role FROM blog_session s JOIN blog_bloguser u ON u.id=s.user_id
                WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>$2`, digest(token), now()).Scan(&user, &role)
			if errors.Is(err, sql.ErrNoRows) {
				return fail(401, "Login required")
			}
			if err != nil {
				return err
			}
			if role != "admin" && role != "author" {
				return fail(403, "Author role required")
			}
			return fn(w, r, user)
		}))
	}
	register("GET /api/chats", s.listChats)
	register("POST /api/chats", s.saveChat)
	register("GET /api/chats/{id}", s.readChat)
	register("DELETE /api/chats/{id}", s.deleteChat)
	return nil
}

func (s *Server) listChats(w http.ResponseWriter, r *http.Request, user string) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,title,created_at FROM chat_sessions WHERE user_id=$1 ORDER BY created_at DESC`, user)
	if err != nil {
		return err
	}
	defer rows.Close()
	chats := []chatSummary{}
	for rows.Next() {
		var chat chatSummary
		if err = rows.Scan(&chat.ID, &chat.Title, &chat.CreatedAt); err != nil {
			return err
		}
		chats = append(chats, chat)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return reply(w, 200, object{"chats": chats})
}

func (s *Server) readChat(w http.ResponseWriter, r *http.Request, user string) error {
	rows, err := s.db.QueryContext(r.Context(), `
      SELECT m.role,m.content FROM chat_messages m JOIN chat_sessions c ON c.id=m.session_id
      WHERE c.user_id=$1 AND c.id=$2 ORDER BY m.ordinal`, user, r.PathValue("id"))
	if err != nil {
		return err
	}
	defer rows.Close()
	var messages []chatMessage
	for rows.Next() {
		var msg chatMessage
		if err = rows.Scan(&msg.Role, &msg.Content); err != nil {
			return err
		}
		messages = append(messages, msg)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(messages) == 0 {
		return fail(404, "Chat not found")
	}
	return reply(w, 200, object{"messages": messages})
}

func (s *Server) saveChat(w http.ResponseWriter, r *http.Request, user string) error {
	limit := int64(min(s.cfg.BodyLimit, 256<<10))
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || !utf8.Valid(data) {
		return fail(400, "Invalid chat")
	}
	if int64(len(data)) > limit {
		return fail(413, "Chat too large")
	}
	var input struct {
		Title    string        `json:"title"`
		Messages []chatMessage `json:"messages"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return fail(400, "Invalid chat")
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || utf8.RuneCountInString(input.Title) > 100 || strings.ContainsRune(input.Title, 0) || len(input.Messages) == 0 || len(input.Messages) > 60 || len(input.Messages)%2 != 0 {
		return fail(400, "Invalid chat")
	}
	for i, msg := range input.Messages {
		role, maxLen := "user", 300
		if i%2 != 0 {
			role, maxLen = "assistant", 16384
		}
		if msg.Role != role || strings.TrimSpace(msg.Content) == "" || strings.ContainsRune(msg.Content, 0) || utf8.RuneCountInString(msg.Content) > maxLen {
			return fail(400, "Invalid chat message")
		}
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize per-account quota checks and writes, including concurrent tabs.
	if _, err = tx.ExecContext(ctx, "SELECT id FROM blog_bloguser WHERE id=$1 FOR UPDATE", user); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM chat_sessions WHERE user_id=$1", user).Scan(&count); err != nil {
		return err
	}
	if count >= 50 {
		return fail(409, "Chat limit reached")
	}
	chat := chatSummary{ID: newID("chat"), Title: input.Title, CreatedAt: now()}
	if _, err = tx.ExecContext(ctx, "INSERT INTO chat_sessions(id,user_id,title,created_at) VALUES($1,$2,$3,$4)", chat.ID, user, chat.Title, chat.CreatedAt); err != nil {
		return err
	}
	for i, msg := range input.Messages {
		if _, err = tx.ExecContext(ctx, "INSERT INTO chat_messages(session_id,ordinal,role,content) VALUES($1,$2,$3,$4)", chat.ID, i, msg.Role, msg.Content); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return reply(w, 201, object{"chat": chat})
}

func (s *Server) deleteChat(w http.ResponseWriter, r *http.Request, user string) error {
	result, err := s.db.ExecContext(r.Context(), "DELETE FROM chat_sessions WHERE user_id=$1 AND id=$2", user, r.PathValue("id"))
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fail(404, "Chat not found")
	}
	return reply(w, 200, object{"ok": true})
}
