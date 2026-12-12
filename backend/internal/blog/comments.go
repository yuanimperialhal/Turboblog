package blog

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Comment struct {
	ID         string     `json:"id"`
	Author     string     `json:"author"`
	Content    string     `json:"content"`
	CreatedAt  time.Time  `json:"createdAt"`
	Approved   bool       `json:"approved"`
	Status     string     `json:"status"`
	ReviewedAt *time.Time `json:"reviewedAt"`
	PostID     string     `json:"postId,omitempty"`
	PostSlug   string     `json:"postSlug,omitempty"`
	PostTitle  string     `json:"postTitle,omitempty"`
}

func (s *Server) captcha(w http.ResponseWriter, r *http.Request) error {
	var b [2]byte
	rand.Read(b[:])
	a, z := int(b[0]%8)+2, int(b[1]%8)+2
	id := newID("captcha")
	at := now()
	if _, err := s.db.Exec("DELETE FROM blog_captcha WHERE expires_at<=$1", at); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO blog_captcha(id,answer_hash,created_at,expires_at,used,failures) VALUES($1,$2,$3,$4,FALSE,0)`, id, digest(id+":"+strconv.Itoa(a+z)), at, at.Add(10*time.Minute))
	if err != nil {
		return err
	}
	return reply(w, 200, object{"captcha": object{"id": id, "question": fmt.Sprintf("%d + %d = ?", a, z)}})
}

// Consume the answer atomically, even if subsequent content checks fail.
func (s *Server) verifyCaptcha(body object) error {
	id := field(body, "captchaId")
	answer := field(body, "captchaAnswer")
	if n, ok := body["captchaAnswer"].(float64); ok {
		answer = fmt.Sprint(n)
	}
	hash := digest(id + ":" + strings.TrimSpace(answer))
	var passed bool
	err := s.db.QueryRow(`UPDATE blog_captcha SET
 used=(answer_hash=$1 OR failures+1>=$2), failures=failures+CASE WHEN answer_hash=$1 THEN 0 ELSE 1 END
 WHERE id=$3 AND NOT used AND expires_at>$4 RETURNING answer_hash=$1`,
		hash, s.cfg.CaptchaFailures, id, now()).Scan(&passed)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !passed {
		return fail(400, "Captcha verification failed")
	}
	return err
}

func (s *Server) checkRate(r *http.Request) error {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if s.cfg.TrustProxy {
		forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		if parsed := net.ParseIP(strings.TrimSpace(forwarded)); parsed != nil {
			ip = parsed.String()
		}
	}
	at := now()
	if _, err = s.db.Exec("DELETE FROM blog_ratelimit WHERE expires_at<=$1", at); err != nil {
		return err
	}
	var count int
	err = s.db.QueryRow(`INSERT INTO blog_ratelimit(key,count,expires_at) VALUES($1,1,$2)
 ON CONFLICT(key) DO UPDATE SET count=blog_ratelimit.count+1 RETURNING count`, "comment:"+ip, at.Add(s.cfg.RateWindow)).Scan(&count)
	if err != nil {
		return err
	}
	if count > s.cfg.RateMax {
		return fail(429, "Too many comments. Please try again later.")
	}
	return nil
}

func insertComment(db executor, postID string, c Comment) error {
	_, err := db.Exec(`INSERT INTO blog_comment(id,author,content,created_at,approved,status,reviewed_at,post_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, c.ID, c.Author, c.Content, c.CreatedAt, c.Approved, c.Status, c.ReviewedAt, postID)
	return err
}

func (s *Server) comment(w http.ResponseWriter, r *http.Request) error {
	p, err := s.findPost(r.PathValue("key"))
	if err != nil {
		return err
	}
	if p.Status != "published" {
		return fail(404, "Post not found")
	}
	body, err := s.body(r)
	if err != nil {
		return err
	}
	if err = s.verifyCaptcha(body); err != nil {
		return err
	}
	text := strings.TrimSpace(field(body, "content"))
	author := clipped(first(strings.TrimSpace(field(body, "author")), "匿名"), 40)
	if utf8.RuneCountInString(text) < 2 {
		return fail(400, "Comment is too short")
	}
	lower := strings.ToLower(author + "\n" + text)
	for _, word := range s.cfg.SensitiveWords {
		if strings.Contains(lower, word) {
			return fail(400, "Comment contains sensitive words")
		}
	}
	if err = s.checkRate(r); err != nil {
		return err
	}
	c := Comment{ID: newID("comment"), Author: author, Content: clipped(text, 2000), CreatedAt: now(), Status: "pending"}
	if err = insertComment(s.db, p.ID, c); err != nil {
		return err
	}
	return reply(w, 201, object{"comment": c, "message": "评论已提交，等待审核后展示。"})
}

func (s *Server) comments(includePost bool, filter string, args ...any) ([]Comment, error) {
	rows, err := s.db.Query(`SELECT c.id,c.author,c.content,c.created_at,c.approved,c.status,c.reviewed_at,
 p.id,p.slug,p.title FROM blog_comment c JOIN blog_post p ON c.post_id=p.id `+filter, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Comment{}
	for rows.Next() {
		var c Comment
		if err = rows.Scan(&c.ID, &c.Author, &c.Content, &c.CreatedAt, &c.Approved, &c.Status, &c.ReviewedAt, &c.PostID, &c.PostSlug, &c.PostTitle); err != nil {
			return nil, err
		}
		if !includePost {
			c.PostID, c.PostSlug, c.PostTitle = "", "", ""
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) error {
	filter := map[string]string{
		"pending":  "WHERE NOT c.approved AND c.status<>'rejected'",
		"approved": "WHERE c.approved",
		"rejected": "WHERE c.status='rejected'",
	}[first(r.URL.Query().Get("status"), "pending")]
	comments, err := s.comments(true, filter+" ORDER BY c.created_at DESC")
	if err != nil {
		return err
	}
	return reply(w, 200, object{"comments": comments})
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) error {
	body, err := s.body(r)
	if err != nil {
		return err
	}
	status := field(body, "status")
	if status != "approved" && status != "rejected" {
		return fail(400, "Unsupported comment status")
	}
	var c Comment
	err = s.db.QueryRow(`UPDATE blog_comment SET approved=$1,status=$2,reviewed_at=$3 WHERE id=$4
 RETURNING id,author,content,created_at,approved,status,reviewed_at`, status == "approved", status, now(), r.PathValue("id")).Scan(&c.ID, &c.Author, &c.Content, &c.CreatedAt, &c.Approved, &c.Status, &c.ReviewedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(404, "Route not found")
	}
	if err != nil {
		return err
	}
	return reply(w, 200, object{"comment": c})
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) error {
	var id, postID, slug string
	err := s.db.QueryRow(`DELETE FROM blog_comment WHERE id=$1 RETURNING id,post_id,(SELECT slug FROM blog_post WHERE id=post_id)`, r.PathValue("id")).Scan(&id, &postID, &slug)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(404, "Route not found")
	}
	if err != nil {
		return err
	}
	return reply(w, 200, object{"ok": true, "deletedComment": object{"id": id, "postId": postID, "postSlug": slug}})
}
