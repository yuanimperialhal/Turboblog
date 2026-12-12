package blog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3"
)

type Post struct {
	// Preserve the exact SQLite representation for optimistic updates. Legacy
	// rows may include trailing zeros omitted from the public RFC3339 value.
	storedUpdatedAt string
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Slug            string     `json:"slug"`
	Excerpt         string     `json:"excerpt"`
	Content         string     `json:"content"`
	Tags            []string   `json:"tags"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	PublishedAt     *time.Time `json:"publishedAt"`
	CommentCount    int        `json:"commentCount"`
	Comments        []Comment  `json:"comments"`
}

func (p Post) summary() object {
	return object{"id": p.ID, "title": p.Title, "slug": p.Slug, "excerpt": p.Excerpt,
		"readingMinutes": max(1, (utf8.RuneCountInString(p.Content)+299)/300),
		"tags":           p.Tags, "status": p.Status, "createdAt": p.CreatedAt, "updatedAt": p.UpdatedAt,
		"publishedAt": p.PublishedAt, "commentCount": p.CommentCount}
}

const postFields = "id,title,slug,excerpt,content,tags,status,created_at,updated_at,published_at"
const postQuery = `SELECT ` + postFields + `, CAST(updated_at AS TEXT),
 (SELECT count(*) FROM blog_comment c WHERE c.post_id=p.id AND c.approved)
 FROM blog_post p `

func readPost(row scanner) (Post, error) {
	var p Post
	var tags string
	err := row.Scan(&p.ID, &p.Title, &p.Slug, &p.Excerpt, &p.Content, &tags, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.PublishedAt, &p.storedUpdatedAt, &p.CommentCount)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(tags), &p.Tags); err != nil {
		return p, err
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	return p, nil
}

func (s *Server) findPost(key string) (Post, error) {
	p, err := readPost(s.db.QueryRow(postQuery+"WHERE id=$1 OR slug=$1 ORDER BY (id=$1) DESC LIMIT 1", key))
	if errors.Is(err, sql.ErrNoRows) {
		return p, fail(404, "Post not found")
	}
	return p, err
}

func (s *Server) posts(includeDraft bool, q string) ([]Post, error) {
	return s.postsContext(context.Background(), includeDraft, q)
}

func (s *Server) postsContext(ctx context.Context, includeDraft bool, q string) ([]Post, error) {
	query := postQuery
	if !includeDraft {
		query += "WHERE status='published' "
	}
	rows, err := s.db.QueryContext(ctx, query+"ORDER BY published_at DESC NULLS LAST, created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	posts := []Post{}
	q = strings.ToLower(q)
	for rows.Next() {
		p, err := readPost(rows)
		if err != nil {
			return nil, err
		}
		if q != "" {
			text := strings.Join([]string{p.Title, p.Slug, p.Excerpt, p.Content, strings.Join(p.Tags, " ")}, " ")
			if !strings.Contains(strings.ToLower(text), q) {
				continue
			}
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

func (s *Server) listPosts(w http.ResponseWriter, r *http.Request) error {
	role, err := s.role(r)
	if err != nil {
		return err
	}
	args := r.URL.Query()
	posts, err := s.posts(role != "" && args.Get("status") == "all", args.Get("q"))
	if err != nil {
		return err
	}
	result := make([]object, len(posts))
	for i, p := range posts {
		result[i] = p.summary()
	}
	return reply(w, 200, object{"posts": result})
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request) error {
	role, err := s.role(r)
	if err != nil {
		return err
	}
	p, err := s.findPost(r.PathValue("key"))
	if err != nil {
		return err
	}
	if role == "" && p.Status != "published" {
		return fail(404, "Post not found")
	}
	return s.postResponse(w, p, role != "", 200)
}

func (s *Server) postResponse(w http.ResponseWriter, p Post, admin bool, code int) error {
	query := "WHERE c.post_id=$1 "
	if !admin {
		query += "AND c.approved "
	}
	comments, err := s.comments(false, query+"ORDER BY c.created_at", p.ID)
	if err != nil {
		return err
	}
	detail := p.summary()
	detail["content"] = p.Content
	detail["comments"] = comments
	return reply(w, code, object{"post": detail})
}

var invalidSlug = regexp.MustCompile(`[^a-z0-9一-龥]+`)

func clipped(v string, n int) string {
	chars := []rune(v)
	return string(chars[:min(len(chars), n)])
}

func slug(value, fallback string) string {
	clean := strings.Trim(invalidSlug.ReplaceAllString(strings.ToLower(value), "-"), "-")
	return first(clipped(clean, 80), "post-"+fallback)
}

func insertPost(db executor, p Post) error {
	tags, _ := json.Marshal(p.Tags)
	_, err := db.Exec("INSERT INTO blog_post("+postFields+") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", p.ID, p.Title, p.Slug, p.Excerpt, p.Content, string(tags), p.Status, p.CreatedAt, p.UpdatedAt, p.PublishedAt)
	return err
}

func (s *Server) savePost(w http.ResponseWriter, r *http.Request) error {
	body, err := s.body(r)
	if err != nil {
		return err
	}
	created := now()
	p := Post{ID: newID("post"), Title: "未命名文章", Tags: []string{}, CreatedAt: created}
	title := field(body, "title")
	code := 201
	_, conditional := body["expectedUpdatedAt"]
	if r.Method == "PUT" {
		p, err = s.findPost(r.PathValue("key"))
		if err != nil {
			return err
		}
		if conditional {
			expected, parseErr := time.Parse(time.RFC3339Nano, field(body, "expectedUpdatedAt"))
			if parseErr != nil {
				return fail(400, "Invalid expectedUpdatedAt")
			}
			if !expected.Equal(p.UpdatedAt) {
				return fail(409, "Post has changed")
			}
		}
		// Distinguish writes even when two requests share a clock tick.
		if !created.After(p.UpdatedAt) {
			created = p.UpdatedAt.Add(time.Microsecond)
		}
		p.Slug = slug(first(field(body, "slug"), p.Slug, title), p.ID)
		code = 200
	} else {
		p.Slug = slug(first(field(body, "slug"), title), strconv.FormatInt(created.Unix(), 10))
	}
	p.Title = strings.TrimSpace(first(title, p.Title))
	p.Content = strings.TrimSpace(field(body, "content"))
	p.Excerpt = strings.TrimSpace(field(body, "excerpt"))
	if raw, ok := body["tags"]; ok {
		values, valid := raw.([]any)
		if !valid {
			return fail(400, "Invalid JSON body")
		}
		p.Tags = []string{}
		for _, v := range values {
			tag, valid := v.(string)
			if !valid {
				return fail(400, "Invalid JSON body")
			}
			if strings.TrimSpace(tag) != "" {
				p.Tags = append(p.Tags, tag)
			}
		}
	}
	p.Status = "published"
	p.UpdatedAt = created
	if field(body, "status") == "draft" {
		p.Status = "draft"
	} else if p.PublishedAt == nil {
		p.PublishedAt = &created
	}
	if code == 201 {
		err = insertPost(s.db, p)
	} else {
		tags, _ := json.Marshal(p.Tags)
		var res sql.Result
		res, err = s.db.Exec(`UPDATE blog_post SET title=$1,slug=$2,excerpt=$3,content=$4,tags=$5,status=$6,updated_at=$7,published_at=$8
			WHERE id=$9 AND (NOT $10 OR CAST(updated_at AS TEXT)=$11)`,
			p.Title, p.Slug, p.Excerpt, p.Content, string(tags), p.Status, p.UpdatedAt, p.PublishedAt, p.ID, conditional, p.storedUpdatedAt)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				if conditional {
					return fail(409, "Post has changed")
				}
				return fail(404, "Post not found")
			}
		}
	}
	if errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) || postgresUniqueViolation(err) {
		return fail(409, "Post already exists")
	}
	if err != nil {
		return err
	}
	return s.postResponse(w, p, true, code)
}

func (s *Server) deletePost(w http.ResponseWriter, r *http.Request) error {
	p, err := s.findPost(r.PathValue("key"))
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM blog_comment WHERE post_id=$1", p.ID); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM blog_post WHERE id=$1", p.ID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return reply(w, 200, object{"ok": true, "deletedPost": object{"id": p.ID, "slug": p.Slug, "title": p.Title}})
}
