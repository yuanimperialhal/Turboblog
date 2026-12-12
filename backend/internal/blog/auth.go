package blog

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func newID(prefix string) string { return prefix + "_" + randomHex(16) }

func digest(raw string) string {
	hash := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(hash[:])
}

func derive(password, salt string, rounds int) string {
	key, err := pbkdf2.Key(sha256.New, password, []byte(salt), rounds, 32)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(key)
}

func hashPassword(password string) string {
	salt := randomHex(16)
	return fmt.Sprintf("pbkdf2_sha256$1000000$%s$%s", salt, derive(password, salt, 1_000_000))
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" || parts[3] == "" {
		return false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds <= 0 || rounds > 10_000_000 {
		return false
	}
	actual := derive(password, parts[2], rounds)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(parts[3])) == 1
}

func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

func (s *Server) adminToken(token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AdminToken)) == 1
}

func (s *Server) role(r *http.Request) (string, error) {
	token := bearer(r)
	if token == "" {
		return "", nil
	}
	if s.adminToken(token) {
		return "admin", nil
	}
	var role string
	err := s.db.QueryRow(`SELECT role FROM blog_session WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>$2`, digest(token), now()).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

func (s *Server) protected(fn endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		role, err := s.role(r)
		if err != nil {
			return err
		}
		if role == "" {
			return fail(401, "Unauthorized. Set Authorization: Bearer <ADMIN_TOKEN>.")
		}
		if r.URL.Path == "/api/admin/users" && role != "admin" {
			return fail(403, "Administrator role required")
		}
		return fn(w, r)
	}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	role, err := s.role(r)
	if err != nil {
		return err
	}
	return reply(w, 200, object{"authenticated": role != ""})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	body, err := s.body(r)
	if err != nil {
		return err
	}
	name, password := field(body, "username"), field(body, "password")
	byToken := s.adminToken(field(body, "token"))
	if byToken {
		name = "admin"
	}
	denied := fail(401, "Invalid admin token")
	if name == "" || (!byToken && password == "") {
		return denied
	}
	var id, role, hash string
	err = s.db.QueryRow("SELECT id,role,password_hash FROM blog_bloguser WHERE username=$1", name).Scan(&id, &role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return denied
	}
	if err != nil {
		return err
	}
	if !byToken && !verifyPassword(password, hash) {
		return denied
	}
	token := randomHex(32)
	created := now()
	expires := created.Add(7 * 24 * time.Hour)
	_, err = s.db.Exec(`INSERT INTO blog_session(id,user_id,username,role,token_hash,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, newID("session"), id, name, role, digest(token), created, expires)
	if err != nil {
		return err
	}
	return reply(w, 200, object{"token": token, "user": object{"username": name, "role": role}, "expiresAt": expires})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if token := bearer(r); token != "" {
		if _, err := s.db.Exec("UPDATE blog_session SET revoked_at=$1 WHERE token_hash=$2", now(), digest(token)); err != nil {
			return err
		}
	}
	return reply(w, 200, object{"ok": true})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) error {
	body, err := s.body(r)
	if err != nil {
		return err
	}
	name, password := strings.TrimSpace(field(body, "username")), field(body, "password")
	if name == "" || utf8.RuneCountInString(password) < 8 {
		return fail(400, "Username is required and password must be at least 8 characters.")
	}
	role := field(body, "role")
	if role != "reviewer" && role != "author" {
		role = "admin"
	}
	id := newID("user")
	res, err := s.db.Exec(`INSERT INTO blog_bloguser(id,username,password_hash,role,created_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(username) DO NOTHING`, id, name, hashPassword(password), role, now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fail(409, "User already exists")
	}
	return reply(w, 201, object{"user": object{"id": id, "username": name, "role": role}})
}
