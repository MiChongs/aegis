package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"aegis/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// repoFile 仓库里的文件（测试从 internal/db 运行）
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(here), "..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// 在一个新库里按生产的顺序准备：属主建表 → 迁移 000190 → app-role.sql，然后以 aegis_app 连接，逐项核对权限边界
func TestAppRoleLeastPrivilege(t *testing.T) {
	dsn := testDSN(t)
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	dbName := fmt.Sprintf("aegis_roletest_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName)
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{dbName}.Sanitize())
		_, _ = admin.Exec(ctx, `DROP ROLE IF EXISTS aegis_app`)
	})

	base, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ownerDSN := fmt.Sprintf("postgres://%s@%s:%d/%s?sslmode=disable", base.User, base.Host, base.Port, dbName)
	owner, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	setup := `
CREATE TABLE items (id serial PRIMARY KEY, name text);
CREATE TABLE login_geo_events (id bigint, created_at date NOT NULL) PARTITION BY RANGE (created_at);`
	for _, sql := range []string{setup, repoFile(t, "migrations/postgres/000190_owner_partition_functions.up.sql"), repoFile(t, "deploy/docker/postgres/app-role.sql")} {
		if _, err := owner.Exec(ctx, sql); err != nil {
			t.Fatalf("准备失败：%v", err)
		}
	}
	// 脚本可重复执行
	if _, err := owner.Exec(ctx, repoFile(t, "deploy/docker/postgres/app-role.sql")); err != nil {
		t.Fatalf("第二次执行 app-role.sql 失败：%v", err)
	}

	appDSN := fmt.Sprintf("postgres://aegis_app@%s:%d/%s?sslmode=disable", base.Host, base.Port, dbName)
	h, err := OpenPostgres(ctx, Options{Profile: ProfileApp,
		Postgres: config.PostgresConfig{DSN: appDSN, MaxConns: 2, StatementTimeout: 30 * time.Second, RefuseSuperuser: true}})
	if err != nil {
		t.Fatalf("以 aegis_app 打开业务池失败：%v", err)
	}
	defer h.Close(ctx)
	p := h.Posture
	if p.Superuser || p.CreateRole || p.BypassRLS || !p.ReadAllStats || !p.SignalOthers || len(p.Warnings) != 0 {
		t.Fatalf("体检结果不对：%+v", p)
	}

	mustOK := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s 应允许：%v", sql, err)
		}
	}
	mustDeny := func(sql string) {
		t.Helper()
		_, err := h.Pool.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("%s 应被拒绝（42501），得到 %v", sql, err)
		}
	}
	mustOK(`INSERT INTO items (name) VALUES ($1)`, "a")
	mustOK(`UPDATE items SET name = 'b'`)
	mustOK(`DELETE FROM items`)
	mustDeny(`CREATE TABLE evil (id int)`)
	mustDeny(`DROP TABLE items`)
	mustDeny(`ALTER TABLE items ADD COLUMN x int`)
	mustDeny(`COPY (SELECT 1) TO PROGRAM 'echo pwned'`)
	mustDeny(`CREATE ROLE evil SUPERUSER`)

	// 分区维护经属主身份的函数完成，新分区业务角色能直接读写
	mustOK(`SELECT ensure_login_geo_partition('2020-01-15'::date)`)
	mustOK(`INSERT INTO login_geo_events (id, created_at) VALUES (1, '2020-01-20')`)
	var dropped []string
	rows, err := h.Pool.Query(ctx, `SELECT drop_login_geo_partitions_before('202002')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		dropped = append(dropped, name)
	}
	rows.Close()
	if len(dropped) != 1 || dropped[0] != "login_geo_events_202001" {
		t.Fatalf("删除的分区：%v", dropped)
	}
	if _, err := h.Pool.Exec(ctx, `SELECT drop_login_geo_partitions_before('2020; DROP TABLE items')`); err == nil {
		t.Fatal("不合法的月份应被拒绝")
	}

	// 能结束普通会话，结束不了超级用户的会话
	var adminPID uint32
	if err := admin.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&adminPID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Pool.Exec(ctx, `SELECT pg_terminate_backend($1)`, adminPID); err == nil {
		t.Fatal("不应能结束超级用户的会话")
	}
}
