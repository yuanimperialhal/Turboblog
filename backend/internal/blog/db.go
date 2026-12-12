package blog

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

//go:embed schema.sql
var schema string

type Site struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	PublicURL   string `json:"publicUrl"`
}

func (s *Server) site() (Site, error) {
	var v Site
	err := s.db.QueryRow("SELECT title,description,public_url FROM blog_sitesetting WHERE id=1").Scan(&v.Title, &v.Description, &v.PublicURL)
	v.PublicURL = first(s.cfg.PublicURL, v.PublicURL)
	return v, err
}

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func openDatabase(c Config) (*sql.DB, error) {
	if c.DatabaseURL != "" {
		return openPostgres(c)
	}
	db, err := openSQLite(c.SQLiteFile, "rwc")
	if err != nil {
		return nil, err
	}
	if err = initialize(db, c); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func openSQLite(file string, mode string) (*sql.DB, error) {
	path, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	if mode != "rwc" {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("SQLite source must be an existing file")
		}
	} else if err = os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return nil, err
	}
	// File URL keeps DSN options separate even for Windows paths with spaces or '#'.
	u := url.URL{Path: filepath.ToSlash(path)}
	// Django stores naive UTC timestamps with optional fractional seconds.
	options := "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_timefmt=2006-01-02%2015:04:05.999999"
	options += "&mode=" + mode
	if mode == "ro" {
		options += "&_pragma=query_only(1)"
	} else {
		options += "&_txlock=immediate"
	}
	db, err := sql.Open("sqlite3", "file:"+u.EscapedPath()+options)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func initialize(db *sql.DB, c Config) error {
	var existing bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name GLOB 'blog_*')`).Scan(&existing); err != nil {
		return err
	}
	if existing {
		if err := validateSchema(db); err != nil {
			return fmt.Errorf("incompatible blog_post database: %w", err)
		}
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	if existing {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	if err = seed(tx, c); err != nil {
		return err
	}
	return tx.Commit()
}

var blogColumns = map[string]string{
	"blog_post":        "id,title,slug,excerpt,content,tags,status,created_at,updated_at,published_at",
	"blog_bloguser":    "id,username,password_hash,role,created_at",
	"blog_session":     "id,user_id,username,role,token_hash,created_at,expires_at,revoked_at",
	"blog_comment":     "id,author,content,created_at,approved,status,reviewed_at,post_id",
	"blog_captcha":     "id,answer_hash,created_at,expires_at,used,failures",
	"blog_ratelimit":   "key,count,expires_at",
	"blog_sitesetting": "id,title,description,public_url",
}

func validateColumns(db interface {
	Query(string, ...any) (*sql.Rows, error)
}) error {
	for table, fields := range blogColumns {
		rows, err := db.Query("SELECT " + fields + " FROM " + table + " LIMIT 0")
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		rows.Close()
	}
	return nil
}

// Never alter or reseed a pre-existing Django or SQLAlchemy database.
func validateSchema(db *sql.DB) error {
	if err := validateColumns(db); err != nil {
		return err
	}
	for table, col := range map[string]string{"blog_post": "slug", "blog_bloguser": "username", "blog_session": "token_hash"} {
		var valid bool
		err := db.QueryRow(`SELECT EXISTS (
 SELECT 1 FROM pragma_index_list(?) AS ix
 WHERE ix.partial=0 AND ix."unique"=? AND
 (SELECT count(*) FROM pragma_index_info(ix.name))=1 AND
 (SELECT name FROM pragma_index_info(ix.name))=?)`, table, col != "token_hash", col).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("missing index on %s.%s", table, col)
		}
	}
	return nil
}

func seed(tx *sql.Tx, c Config) error {
	var data struct {
		Site  Site
		Posts []Post
	}
	b, err := os.ReadFile(c.SeedDataFile)
	if err == nil {
		if err = json.Unmarshal(b, &data); err != nil {
			return fmt.Errorf("invalid seed data: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	site := data.Site
	_, err = tx.Exec("INSERT INTO blog_sitesetting(id,title,description,public_url) VALUES(1,$1,$2,$3)", first(site.Title, "Turbo Blog"), first(site.Description, "记录代码、生活与灵感的个人博客。"), first(site.PublicURL, "http://localhost:5173"))
	if err != nil {
		return err
	}
	// Django's unusable password marker keeps an unconfigured installation locked.
	hash := "!"
	if pw := first(c.AdminPassword, c.AdminToken); pw != "" {
		hash = hashPassword(pw)
	}
	_, err = tx.Exec("INSERT INTO blog_bloguser(id,username,password_hash,role,created_at) VALUES('user_admin','admin',$1,'admin',$2)", hash, now())
	if err != nil {
		return err
	}
	for _, p := range data.Posts {
		p.ID = first(p.ID, "post_"+p.Slug)
		p.Slug = first(p.Slug, p.ID)
		p.Title = first(p.Title, "未命名文章")
		p.Status = first(p.Status, "published")
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.CreatedAt.IsZero() {
			p.CreatedAt = now()
		}
		if p.UpdatedAt.IsZero() {
			p.UpdatedAt = now()
		}
		if err := insertPost(tx, p); err != nil {
			return err
		}
		for _, v := range p.Comments {
			if v.ID == "" {
				v.ID = newID("comment")
			}
			if v.CreatedAt.IsZero() {
				v.CreatedAt = now()
			}
			v.Author = first(v.Author, "匿名")
			if v.Status == "" {
				v.Status = "pending"
				if v.Approved {
					v.Status = "approved"
				}
			}
			if err := insertComment(tx, p.ID, v); err != nil {
				return err
			}
		}
	}
	return nil
}

type executor interface {
	Exec(string, ...any) (sql.Result, error)
}
type scanner interface{ Scan(...any) error }
