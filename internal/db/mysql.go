package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"aegis/internal/config"

	"github.com/go-sql-driver/mysql"
)

// NewLegacyMySQL 旧系统 MySQL（只在 sync-legacy 命令里用来导入老用户）。
//
// 连接串没写超时时补上：旧库在公网上，没有读写超时的连接遇到对端半开会让导入命令永远挂着。
func NewLegacyMySQL(ctx context.Context, cfg config.LegacyMySQLConfig) (*sql.DB, error) {
	mc, err := mysql.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("LEGACY_MYSQL_DSN 格式不对：%w", err)
	}
	if mc.Timeout <= 0 {
		mc.Timeout = 5 * time.Second
	}
	if mc.ReadTimeout <= 0 {
		mc.ReadTimeout = time.Minute
	}
	if mc.WriteTimeout <= 0 {
		mc.WriteTimeout = time.Minute
	}
	connector, err := mysql.NewConnector(mc)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(max(cfg.Concurrency, 1) + 1)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}
