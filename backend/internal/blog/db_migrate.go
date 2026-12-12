package blog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// MigrateSQLite copies durable blog data from one read-only snapshot. Login
// sessions, captchas and throttling buckets are intentionally never imported.
// A successful replay of the same snapshot returns false without changing rows.
func MigrateSQLite(ctx context.Context, source, dsn string) (bool, error) {
	if source == "" || dsn == "" {
		return false, errors.New("both -sqlite and DATABASE_URL are required")
	}
	src, err := openSQLite(source, "ro")
	if err != nil {
		return false, errors.New("cannot open SQLite source read-only")
	}
	defer src.Close()
	if err = validateSchema(src); err != nil {
		return false, errors.New("invalid or incomplete SQLite source schema")
	}
	snapshot, err := src.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, errors.New("cannot start SQLite read-only snapshot")
	}
	defer snapshot.Rollback()
	dst, err := connectPostgres(ctx, dsn)
	if err != nil {
		return false, err
	}
	defer dst.Close()
	imported := false
	err = withBlogSchema(ctx, dst, func(tx *sql.Tx, created bool) error {
		if !created {
			// Prevent a concurrent writer from populating an empty target while we check it.
			if _, err := tx.ExecContext(ctx, `LOCK TABLE blog_sitesetting,blog_bloguser,blog_session,blog_post,blog_comment,blog_captcha,blog_ratelimit IN SHARE ROW EXCLUSIVE MODE`); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS blog_sqlite_import (
 id INTEGER PRIMARY KEY CHECK(id=1), source_hash TEXT NOT NULL)`); err != nil {
			return err
		}
		var previous string
		err := tx.QueryRowContext(ctx, "SELECT source_hash FROM blog_sqlite_import WHERE id=1").Scan(&previous)
		replay := err == nil
		if !replay {
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			for table := range blogColumns {
				var exists bool
				if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+")").Scan(&exists); err != nil {
					return err
				}
				if exists {
					return errTargetInUse
				}
			}
		}
		// Newline-delimited JSON rows in deterministic order identify the logical
		// snapshot, independent of SQLite page layout and temporary auth data.
		h := sha256.New()
		encoder := json.NewEncoder(h)
		for _, table := range []string{"blog_sitesetting", "blog_bloguser", "blog_post", "blog_comment"} {
			if err = copyTable(ctx, snapshot, tx, table, encoder, replay); err != nil {
				return err
			}
		}
		fingerprint := hex.EncodeToString(h.Sum(nil))
		if replay {
			if previous != fingerprint {
				return errTargetInUse
			}
			return nil
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO blog_sqlite_import (id,source_hash) VALUES (1,$1)", fingerprint)
		imported = err == nil
		return err
	})
	if errors.Is(err, errTargetInUse) {
		return false, errTargetInUse
	}
	if err != nil {
		return false, errors.New("PostgreSQL import failed; check schema, privileges and source data")
	}
	return imported, nil
}

var errTargetInUse = errors.New("refusing to overwrite a non-empty PostgreSQL destination or import a changed source")

// Table and column names are fixed in blogColumns, never supplied by the CLI.
func copyTable(ctx context.Context, source, target *sql.Tx, table string, encoder *json.Encoder, replay bool) error {
	columns := blogColumns[table]
	rows, err := source.QueryContext(ctx, "SELECT "+columns+" FROM "+table+" ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	if err = encoder.Encode(table); err != nil {
		return err
	}
	fields := strings.Split(columns, ",")
	params := make([]string, len(fields))
	values := make([]any, len(fields))
	pointers := make([]any, len(fields))
	for i := range fields {
		params[i] = fmt.Sprintf("$%d", i+1)
		pointers[i] = &values[i]
	}
	insert := "INSERT INTO " + table + " (" + columns + ") VALUES (" + strings.Join(params, ",") + ")"
	for rows.Next() {
		if err = rows.Scan(pointers...); err != nil {
			return err
		}
		for i, key := range fields {
			if key == "approved" {
				// Django may declare the SQLite boolean column as bool or integer.
				if n, ok := values[i].(int64); ok {
					values[i] = n != 0
				}
			}
		}
		if err = encoder.Encode(values); err != nil {
			return err
		}
		if !replay {
			if _, err = target.ExecContext(ctx, insert, values...); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}
