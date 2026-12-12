package blog

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed postgres.sql
var postgresSchema string

func connectPostgres(ctx context.Context, dsn string) (*sql.DB, error) {
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 10 * time.Second
	}
	db := stdlib.OpenDB(*cfg, stdlib.OptionAfterConnect(func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		return nil
	}))
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, errors.New("PostgreSQL connection failed; check DATABASE_URL and server availability")
	}
	return db, nil
}

func openPostgres(c Config) (*sql.DB, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := connectPostgres(ctx, c.DatabaseURL)
	if err != nil {
		return nil, err
	}
	err = withBlogSchema(ctx, db, func(tx *sql.Tx, created bool) error {
		if created {
			return seed(tx, c)
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, errors.New("PostgreSQL initialization failed; check schema, privileges and seed data")
	}
	return db, nil
}

// Serialize first startup and migration in the current schema. DDL and data
// commit together, so an interrupted import cannot leave a half-seeded blog.
func withBlogSchema(ctx context.Context, db *sql.DB, run func(*sql.Tx, bool) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || '.turbo_blog', 0))`); err != nil {
		return err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema()
 AND table_name IN ('blog_sitesetting','blog_bloguser','blog_session','blog_post','blog_comment','blog_captcha','blog_ratelimit')`).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		if _, err = tx.ExecContext(ctx, postgresSchema); err != nil {
			return err
		}
	} else {
		if count != len(blogColumns) {
			return errors.New("incomplete PostgreSQL schema")
		}
		if err = validateColumns(tx); err != nil {
			return err
		}
		// Unique keys are required for slug resolution, login and atomic UPSERTs.
		var valid bool
		err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM (VALUES
				('blog_sitesetting','id'),('blog_bloguser','id'),('blog_bloguser','username'),
				('blog_session','id'),('blog_post','id'),('blog_post','slug'),
				('blog_comment','id'),('blog_captcha','id'),('blog_ratelimit','key')
			) AS required(tbl,col)
			WHERE NOT EXISTS (
				SELECT 1 FROM pg_index i
				JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=i.indkey[0]
				WHERE i.indrelid=to_regclass(format('%I.%I',current_schema(),required.tbl))
				AND a.attname=required.col AND i.indnkeyatts=1
				AND i.indisunique AND i.indisvalid AND i.indimmediate AND i.indpred IS NULL
			)
		)`).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return errors.New("missing required PostgreSQL unique key")
		}
	}
	if err = run(tx, count == 0); err != nil {
		return err
	}
	return tx.Commit()
}

func postgresUniqueViolation(err error) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && e.Code == "23505"
}
