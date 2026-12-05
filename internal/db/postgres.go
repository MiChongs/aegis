package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"aegis/internal/config"
	"aegis/pkg/timeutil"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Profile 连接池的用途。用途决定会话参数与池的大小，同一个进程里两种用途各开各的池。
type Profile string

const (
	// ProfileApp 业务请求与后台任务：语句、锁、空闲事务都有上限，一条慢 SQL 拖不垮整个池
	ProfileApp Profile = "app"
	// ProfileMaintenance 迁移与命令行任务：建索引、改表、回填可能要很久，语句不限时，等锁等得更久；
	// 可以用单独的 DSN（表的属主），业务连接因此可以换成最小权限角色
	ProfileMaintenance Profile = "maintenance"
)

// Options 打开一个连接池
type Options struct {
	Postgres config.PostgresConfig
	// Database 监测配置；零值时只做计数，不抓借出现场
	Database config.DatabaseConfig
	Profile  Profile
	Log      *zap.Logger
	// Tracing 给每条语句建 OpenTelemetry span（不带参数值）
	Tracing bool
}

// Postgres 一个连接池及其监测与安全体检结果
type Postgres struct {
	Pool    *pgxpool.Pool
	Monitor *Monitor
	Profile Profile
	// Posture 打开时的安全体检（当前角色、TLS、连接余量），见 posture.go
	Posture Posture

	cfg   config.PostgresConfig
	dbCfg config.DatabaseConfig
	log   *zap.Logger

	// release 共享池的引用计数（见 SharedPostgres）；nil = 独占
	release   func() bool
	closeOnce sync.Once
}

// ErrSuperuser 业务连接是超级用户而配置要求拒绝
var ErrSuperuser = errors.New("db: 业务连接以超级用户登录（POSTGRES_REFUSE_SUPERUSER=true）")

// OpenPostgres 建池：会话参数、池容量、监测、链路追踪、安全体检、预热
func OpenPostgres(ctx context.Context, opts Options) (*Postgres, error) {
	log := opts.Log
	if log == nil {
		log = zap.NewNop()
	}
	profile := opts.Profile
	if profile == "" {
		profile = ProfileApp
	}
	cfg := opts.Postgres
	poolCfg, err := poolConfig(cfg, profile)
	if err != nil {
		return nil, err
	}
	dbCfg := opts.Database
	if profile == ProfileMaintenance {
		// 维护任务短命、并发低：只计数，不抓借出现场
		dbCfg.TrackAcquireStack = false
	}
	monitor := NewMonitor(log.Named("db"), dbCfg)
	monitor.attach(poolCfg)
	poolCfg.ConnConfig.Tracer = newTracer(monitor, opts.Tracing)

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, err
	}
	p := &Postgres{Pool: pool, Monitor: monitor, Profile: profile, cfg: cfg, dbCfg: dbCfg, log: log}

	postureCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	p.Posture, err = inspectPosture(postureCtx, pool, profile, poolCfg)
	cancel()
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("连接数据库失败：%w", err)
	}
	for _, w := range p.Posture.Warnings {
		log.Warn("数据库连接安全体检", zap.String("profile", string(profile)), zap.String("warning", w))
	}
	if profile == ProfileApp && cfg.RefuseSuperuser && p.Posture.Superuser {
		pool.Close()
		return nil, ErrSuperuser
	}

	if profile == ProfileApp && opts.Database.WarmupOnStart {
		if err := p.Warmup(ctx); err != nil {
			// 预热失败不阻断启动：连接会在首次请求时按需建立
			log.Warn("数据库连接池预热未完成", zap.Error(err))
		}
	}
	log.Info("数据库连接池已就绪",
		zap.String("profile", string(profile)),
		zap.String("role", p.Posture.CurrentUser),
		zap.Bool("tls", p.Posture.TLS),
		zap.Int32("maxConns", poolCfg.MaxConns),
		zap.Int32("minConns", poolCfg.MinConns),
		zap.String("statementTimeout", poolCfg.ConnConfig.RuntimeParams["statement_timeout"]),
	)
	return p, nil
}

// poolConfig 按用途生成池配置
func poolConfig(cfg config.PostgresConfig, profile Profile) (*pgxpool.Config, error) {
	dsn := cfg.DSN
	if profile == ProfileMaintenance && strings.TrimSpace(cfg.MaintenanceDSN) != "" {
		dsn = cfg.MaintenanceDSN
	}
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("db: 没有配置 POSTGRES_DSN")
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// pgx 的解析错误会把整个连接串（含密码）带出来，这里只说是哪一项
		return nil, fmt.Errorf("db: 连接串格式不对（%s）", redactDSNError(err))
	}

	// ── 池容量与连接寿命 ──
	switch profile {
	case ProfileMaintenance:
		poolCfg.MaxConns = max(cfg.MaintenanceMaxConns, 1)
		poolCfg.MinConns = 0
	default:
		poolCfg.MaxConns = max(cfg.MaxConns, 1)
		poolCfg.MinConns = min(max(cfg.MinConns, 0), poolCfg.MaxConns)
	}
	if cfg.MaxConnLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	}
	if cfg.MaxConnLifetimeJitter > 0 {
		// 抖动让同批建立的连接错峰到期，避免整池同时重连
		poolCfg.MaxConnLifetimeJitter = cfg.MaxConnLifetimeJitter
	}
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	}
	if cfg.HealthCheckPeriod > 0 {
		poolCfg.HealthCheckPeriod = cfg.HealthCheckPeriod
	}
	if cfg.ConnectTimeout > 0 {
		poolCfg.ConnConfig.ConnectTimeout = cfg.ConnectTimeout
	}
	// 连接放了一会儿再借出时先 ping：探测超时给足一秒，不让一条半死的连接卡住请求
	poolCfg.PingTimeout = time.Second

	// ── 会话参数：随启动包下发，对这条连接上的所有语句生效 ──
	params := poolCfg.ConnConfig.RuntimeParams
	if params == nil {
		params = map[string]string{}
		poolCfg.ConnConfig.RuntimeParams = params
	}
	tz := strings.TrimSpace(cfg.SessionTimezone)
	if tz == "" {
		tz = "UTC"
	}
	if loc, err := timeutil.LoadLocation(tz); err == nil {
		tz = loc.String()
	}
	params["timezone"] = tz
	name := strings.TrimSpace(cfg.ApplicationName)
	if name == "" {
		name = "aegis"
	}
	statement, lock, idleTx := cfg.StatementTimeout, cfg.LockTimeout, cfg.IdleInTxTimeout
	if profile == ProfileMaintenance {
		name += "-maintenance"
		statement, lock = cfg.MaintenanceStatementTimeout, cfg.MaintenanceLockTimeout
		// 迁移在事务里逐条执行，语句之间不会空等；仍然给一个上限，免得命令行进程挂住时事务一直开着
		idleTx = max(idleTx, 10*time.Minute)
	}
	// application_name 出现在 pg_stat_activity，库侧一眼能分清是哪种连接
	params["application_name"] = name
	params["statement_timeout"] = millis(statement)
	params["lock_timeout"] = millis(lock)
	params["idle_in_transaction_session_timeout"] = millis(idleTx)
	return poolCfg, nil
}

// newTracer 监测与 OpenTelemetry 两个追踪器合在一起（pgx 自带的 multitracer）
func newTracer(monitor *Monitor, tracing bool) pgx.QueryTracer {
	if !tracing {
		return monitor
	}
	// 不带参数值：参数里有密码摘要、手机号、验证码；span 名只取 SQL 的第一个关键字，避免基数爆炸；
	// 借出连接不单独建 span（每个请求都有，只会淹没真正的语句）
	otel := otelpgx.NewTracer(otelpgx.WithTrimSQLInSpanName(), otelpgx.WithDisableQuerySpanNamePrefix(), otelpgx.WithDisableAcquireTracer())
	return multitracer.New(monitor, otel)
}

// Warmup 预热到 MinConns：把建连成本从「首个用户请求」挪到启动阶段
func (p *Postgres) Warmup(ctx context.Context) error {
	target := int(p.Pool.Config().MinConns)
	if target <= 0 {
		return nil
	}
	warmCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conns := make([]*pgxpool.Conn, 0, target)
	defer func() {
		for _, c := range conns {
			c.Release()
		}
	}()
	for i := 0; i < target; i++ {
		c, err := p.Pool.Acquire(warmCtx)
		if err != nil {
			return fmt.Errorf("预热第 %d 条连接失败：%w", i+1, err)
		}
		conns = append(conns, c)
	}
	p.log.Info("数据库连接池预热完成", zap.Int("conns", len(conns)))
	return nil
}

// Ping 健康探测，返回往返耗时
func (p *Postgres) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	err := p.Pool.Ping(ctx)
	return time.Since(start), err
}

// Drain 等在途语句与借出的连接自然结束，超时后返回（随后 Close 会切断剩下的）
func (p *Postgres) Drain(ctx context.Context) {
	timeout := p.dbCfg.DrainTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if p.Pool.Stat().AcquiredConns() == 0 {
			p.log.Info("数据库连接池已排空", zap.String("profile", string(p.Profile)))
			return
		}
		if time.Now().After(deadline) {
			stats := p.Monitor.Stats()
			p.log.Warn("数据库连接池排空超时，强制关闭",
				zap.Int64("inFlightQueries", stats.InFlightQueries),
				zap.Int32("acquiredConns", p.Pool.Stat().AcquiredConns()),
				zap.Duration("timeout", timeout))
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Close 排空后关闭。共享池（SharedPostgres）只在最后一个使用者关闭时才真正关
func (p *Postgres) Close(ctx context.Context) {
	if p == nil {
		return
	}
	if p.release != nil && !p.release() {
		return
	}
	p.closeOnce.Do(func() {
		p.Drain(ctx)
		p.Pool.Close()
	})
}

// SessionSettings 实际下发到每条连接的会话参数（管理端展示「当前生效值」）
func (p *Postgres) SessionSettings() map[string]string {
	out := map[string]string{}
	for k, v := range p.Pool.Config().ConnConfig.RuntimeParams {
		out[k] = v
	}
	return out
}

func millis(d time.Duration) string {
	if d <= 0 {
		return "0"
	}
	return strconv.FormatInt(d.Milliseconds(), 10)
}

// redactDSNError 连接串解析错误只保留出错的那一项，不回显连接串
func redactDSNError(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	if strings.Contains(msg, "@") || strings.Contains(msg, "password") {
		return "无法解析"
	}
	return msg
}

// ── 进程内共享 ──
//
// unified 模式下 API 与 Worker 在同一个进程里，各自装配时都会要一个业务池、一个 Redis 客户端。
// 以前各开各的，连接数直接翻倍；现在按用途与连接串共享同一个，引用计数，最后一个使用者关闭时才真正关。

var shared = struct {
	mu sync.Mutex
	pg map[string]*sharedPG
}{pg: map[string]*sharedPG{}}

type sharedPG struct {
	handle *Postgres
	refs   int
}

// SharedPostgres 同用途、同连接串的池在进程内只开一个；每次调用都要对应一次 Close
func SharedPostgres(ctx context.Context, opts Options) (*Postgres, error) {
	profile := opts.Profile
	if profile == "" {
		profile = ProfileApp
	}
	dsn := opts.Postgres.DSN
	if profile == ProfileMaintenance && opts.Postgres.MaintenanceDSN != "" {
		dsn = opts.Postgres.MaintenanceDSN
	}
	key := string(profile) + "\x00" + dsn
	shared.mu.Lock()
	defer shared.mu.Unlock()
	if s, ok := shared.pg[key]; ok {
		s.refs++
		return s.handle, nil
	}
	h, err := OpenPostgres(ctx, opts)
	if err != nil {
		return nil, err
	}
	s := &sharedPG{handle: h, refs: 1}
	h.release = func() bool {
		shared.mu.Lock()
		defer shared.mu.Unlock()
		s.refs--
		if s.refs > 0 {
			return false
		}
		delete(shared.pg, key)
		return true
	}
	shared.pg[key] = s
	return h, nil
}
