package db

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Posture 连接池打开时的安全体检。管理端「数据库」页展示，启动日志里逐条告警。
type Posture struct {
	Profile     string `json:"profile"`
	CurrentUser string `json:"currentUser"`
	// Superuser 以超级用户连接：SQL 注入可以 COPY ... TO PROGRAM 在数据库主机上执行命令、读写任意文件
	Superuser  bool `json:"superuser"`
	CreateRole bool `json:"createRole"`
	BypassRLS  bool `json:"bypassRls"`
	// 能不能读到所有会话的语句、能不能结束别的会话（管理端「会话」与清道夫要用）
	ReadAllStats bool `json:"readAllStats"`
	SignalOthers bool `json:"signalOthers"`
	// TLS 本条连接是否加密
	TLS        bool   `json:"tls"`
	TLSVersion string `json:"tlsVersion,omitempty"`
	Host       string `json:"host"`
	// PrivateHost 连接的是内网 / 本机地址（明文只在这种情况下可以接受）
	PrivateHost bool `json:"privateHost"`
	// 库侧连接余量
	ServerMaxConnections int      `json:"serverMaxConnections"`
	ReservedConnections  int      `json:"reservedConnections"`
	PoolMaxConns         int32    `json:"poolMaxConns"`
	StatementTimeoutMs   int64    `json:"statementTimeoutMs"`
	ServerVersion        string   `json:"serverVersion"`
	Warnings             []string `json:"warnings"`
}

const postureSQL = `
SELECT current_user::text,
       r.rolsuper, r.rolcreaterole, r.rolbypassrls,
       pg_has_role(current_user, 'pg_read_all_stats', 'MEMBER') OR r.rolsuper,
       pg_has_role(current_user, 'pg_signal_backend', 'MEMBER') OR r.rolsuper,
       COALESCE(s.ssl, false), COALESCE(s.version, ''),
       current_setting('max_connections')::int,
       current_setting('superuser_reserved_connections')::int
         + COALESCE(NULLIF(current_setting('reserved_connections', true), ''), '0')::int,
       current_setting('server_version')
FROM pg_roles r
LEFT JOIN pg_stat_ssl s ON s.pid = pg_backend_pid()
WHERE r.rolname = current_user`

// inspectPosture 查一次当前连接的角色、加密与库侧余量，给出告警
func inspectPosture(ctx context.Context, pool *pgxpool.Pool, profile Profile, cfg *pgxpool.Config) (Posture, error) {
	p := Posture{Profile: string(profile), PoolMaxConns: cfg.MaxConns, Host: cfg.ConnConfig.Host}
	p.StatementTimeoutMs, _ = strconv.ParseInt(cfg.ConnConfig.RuntimeParams["statement_timeout"], 10, 64)
	err := pool.QueryRow(ctx, postureSQL).Scan(&p.CurrentUser, &p.Superuser, &p.CreateRole, &p.BypassRLS,
		&p.ReadAllStats, &p.SignalOthers, &p.TLS, &p.TLSVersion, &p.ServerMaxConnections, &p.ReservedConnections, &p.ServerVersion)
	if err != nil {
		return p, err
	}
	p.PrivateHost = privateHost(p.Host)
	p.Warnings = postureWarnings(p, profile)
	return p, nil
}

// postureWarnings 体检结论（纯函数，单测覆盖）
func postureWarnings(p Posture, profile Profile) []string {
	var w []string
	if profile == ProfileApp {
		if p.Superuser {
			w = append(w, fmt.Sprintf("业务连接以超级用户 %s 登录：一处 SQL 注入就能在数据库主机上执行命令、读写任意文件。"+
				"改用最小权限角色（deploy/docker/postgres/app-role.sql），迁移改走 POSTGRES_MAINTENANCE_DSN", p.CurrentUser))
		} else {
			if p.CreateRole {
				w = append(w, fmt.Sprintf("业务角色 %s 能创建角色（CREATEROLE），可以给自己造出更高权限的账号", p.CurrentUser))
			}
			if p.BypassRLS {
				w = append(w, fmt.Sprintf("业务角色 %s 能绕过行级安全（BYPASSRLS）", p.CurrentUser))
			}
		}
		if p.StatementTimeoutMs == 0 {
			w = append(w, "业务连接没有语句超时（statement_timeout=0）：一条慢查询能一直占住连接")
		}
	}
	if !p.TLS && !p.PrivateHost {
		w = append(w, fmt.Sprintf("到 %s 的连接没有加密，而它不是内网地址：账号、口令与数据都以明文经过公网。连接串加 sslmode=verify-full", p.Host))
	}
	if avail := p.ServerMaxConnections - p.ReservedConnections; avail > 0 && int(p.PoolMaxConns)*2 > avail {
		w = append(w, fmt.Sprintf("连接池上限 %d 超过数据库可用连接（%d）的一半：两个实例就能把库占满", p.PoolMaxConns, avail))
	}
	return w
}

// privateHost 主机是 Unix 套接字、本机、内网或集群内服务名（不含点的主机名）
func privateHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "/") || strings.EqualFold(host, "localhost") {
		return true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
	}
	// Kubernetes / Compose 的服务名（postgres、aegis-postgres）与 *.svc.cluster.local 只在集群内可解析
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".svc.cluster.local") || strings.HasSuffix(host, ".internal")
}
