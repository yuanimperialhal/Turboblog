package blog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type resetAccount struct {
	id, name, role string
}

// ResetPassword is for the local administration command only. Opening a
// missing or uninitialized database must never bootstrap a new account.
func ResetPassword(ctx context.Context, c Config, out io.Writer, read func(hidden bool) (string, error)) (bool, error) {
	var db *sql.DB
	var err error
	kind := "SQLite"
	if c.DatabaseURL != "" {
		kind = "PostgreSQL"
		db, err = connectPostgres(ctx, c.DatabaseURL)
	} else {
		db, err = openSQLite(c.SQLiteFile, "rw")
	}
	if err != nil {
		return false, fmt.Errorf("无法打开已有的 %s 数据库，请检查配置与权限", kind)
	}
	defer db.Close()
	accounts, err := listResetAccounts(ctx, db)
	if err != nil || len(accounts) == 0 {
		return false, fmt.Errorf("无法读取 %s 账号或账号列表为空，请检查是否已初始化", kind)
	}
	fmt.Fprintf(out, "目标数据库为 %s，已有账号及角色如下\n", kind)
	for _, a := range accounts {
		fmt.Fprintf(out, "  %q  (%q)\n", a.name, a.role)
	}
	inputError := errors.New("输入中断，未重设密码")
	fmt.Fprint(out, "请输入用户名（直接回车选择 admin） > ")
	name, err := read(false)
	if err != nil {
		return false, inputError
	}
	if name == "" {
		name = "admin"
	}
	var target resetAccount
	for _, a := range accounts {
		if a.name == name {
			if target.id != "" {
				return false, errors.New("用户名不唯一，无法重设")
			}
			target = a
		}
	}
	if target.id == "" {
		return false, errors.New("未找到该账号，请按列表中的用户名输入")
	}
	fmt.Fprintf(out, "即将重设 %s 账号 %q（角色 %q）\n", kind, target.name, target.role)
	fmt.Fprint(out, "确认重设以上账号的密码并撤销其旧会话？[y/N] > ")
	confirm, err := read(false)
	if err != nil {
		return false, inputError
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), "y") {
		return false, nil
	}
	fmt.Fprint(out, "请输入新密码（至少 8 个字符，输入不显示） > ")
	password, err := read(true)
	if err != nil {
		return false, inputError
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 8 || strings.TrimSpace(password) == "" {
		return false, errors.New("密码至少需要 8 个字符，且不能全为空白")
	}
	fmt.Fprint(out, "请再次输入新密码 > ")
	repeat, err := read(true)
	if err != nil {
		return false, inputError
	}
	if repeat != password {
		return false, errors.New("两次密码不一致，未重设密码")
	}
	if err := updatePassword(ctx, db, target, hashPassword(password)); err != nil {
		return false, errors.New("密码重设失败，请检查账号是否变更以及数据库写入权限")
	}
	return true, nil
}

func listResetAccounts(ctx context.Context, db *sql.DB) ([]resetAccount, error) {
	rows, err := db.QueryContext(ctx, "SELECT id,username,role FROM blog_bloguser ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []resetAccount
	for rows.Next() {
		var a resetAccount
		if err := rows.Scan(&a.id, &a.name, &a.role); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func updatePassword(ctx context.Context, db *sql.DB, a resetAccount, hash string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE blog_bloguser SET password_hash=$1 WHERE id=$2 AND username=$3 AND role=$4`, hash, a.id, a.name, a.role)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("account changed")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE blog_session SET revoked_at=$1 WHERE user_id=$2 AND revoked_at IS NULL`, now(), a.id); err != nil {
		return err
	}
	return tx.Commit()
}
