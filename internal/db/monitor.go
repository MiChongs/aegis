package db

import (
	"context"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aegis/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Monitor 连接池的进程内监测：借出与归还、每条语句、物理建连、会话污染。
//
// 状态按连接存：池里的连接数是有限的（几十条），每条连接同一时刻只被一个 goroutine 使用，
// 所以「谁借走了它」「它正在跑什么」都挂在这条连接自己的记录上。连接表只在建连与销毁时写，
// 借出、归还、每条语句都只是读表（sync.Map 对稳定键的读不加锁）加一把不会有人争的连接级锁，热路径上没有分配。
//
// 借出现场只记程序计数器（runtime.Callers 写进定长数组），真要报告泄漏时才解析成函数与行号：
// 每次借出抓一遍完整调用栈再切字符串的做法，在并发查询下会让每条语句多出约 20KB 的分配。
//
// 会话污染（见 session.go）：语句会在连接上留下会话级状态时给连接打标记，归还时销毁它，由池补一条新连接。
type Monitor struct {
	log *zap.Logger
	cfg config.DatabaseConfig

	conns sync.Map // *pgx.Conn → *connState

	acquireTotal   atomic.Int64
	releaseTotal   atomic.Int64
	queryTotal     atomic.Int64
	queryErrors    atomic.Int64
	slowQueries    atomic.Int64
	verySlowQuery  atomic.Int64
	connectTotal   atomic.Int64
	connectErrors  atomic.Int64
	totalQueryNano atomic.Int64
	maxQueryNano   atomic.Int64
	dirtyDiscards  atomic.Int64
	lastDirty      atomic.Pointer[string]

	sampleMu   sync.Mutex
	samples    []SlowQuerySample
	sampleIdx  int
	sampleFull bool
}

// stackDepth 借出现场记多少层调用。pgxpool 与 puddle 自己占去五六层，剩下的足够还原业务调用链
const stackDepth = 32

// connState 一条连接的现场
type connState struct {
	pid uint32

	mu         sync.Mutex
	acquiredAt time.Time // 零值 = 在池里
	pcs        [stackDepth]uintptr
	npc        int
	reported   bool
	querySQL   string    // 空 = 没有在途语句
	queryAt    time.Time //
	dirty      string    // 非空 = 留下了会话级状态，归还时销毁
}

// SlowQuerySample 慢查询样本
type SlowQuerySample struct {
	SQL        string    `json:"sql"`
	DurationMs int64     `json:"durationMs"`
	Rows       int64     `json:"rows"`
	Err        string    `json:"err,omitempty"`
	PID        uint32    `json:"pid,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

// ConnLeakSuspect 疑似连接泄漏：连接被借出后长时间未归还
type ConnLeakSuspect struct {
	PID      uint32    `json:"pid"`
	HeldMs   int64     `json:"heldMs"`
	Since    time.Time `json:"since"`
	Stack    string    `json:"stack,omitempty"`
	Query    string    `json:"query,omitempty"` // 借出期间正在跑的语句（空 = 拿着连接在做别的事）
	Reported bool      `json:"reported"`
}

// InFlightQuery 在途语句
type InFlightQuery struct {
	SQL       string    `json:"sql"`
	ElapsedMs int64     `json:"elapsedMs"`
	StartedAt time.Time `json:"startedAt"`
	PID       uint32    `json:"pid,omitempty"`
}

// MonitorStats 进程侧统计快照
type MonitorStats struct {
	AcquireTotal      int64  `json:"acquireTotal"`
	ReleaseTotal      int64  `json:"releaseTotal"`
	CheckedOut        int64  `json:"checkedOut"`
	QueryTotal        int64  `json:"queryTotal"`
	QueryErrors       int64  `json:"queryErrors"`
	SlowQueries       int64  `json:"slowQueries"`
	VerySlowQueries   int64  `json:"verySlowQueries"`
	InFlightQueries   int64  `json:"inFlightQueries"`
	ConnectTotal      int64  `json:"connectTotal"`
	ConnectErrors     int64  `json:"connectErrors"`
	AvgQueryMs        int64  `json:"avgQueryMs"`
	MaxQueryMs        int64  `json:"maxQueryMs"`
	LeakSuspectCount  int64  `json:"leakSuspectCount"`
	OldestCheckoutMs  int64  `json:"oldestCheckoutMs"`
	OldestInFlightMs  int64  `json:"oldestInFlightMs"`
	TrackAcquireStack bool   `json:"trackAcquireStack"`
	DirtyDiscards     int64  `json:"dirtyDiscards"`             // 因会话污染在归还时销毁的连接数
	LastDirtyReason   string `json:"lastDirtyReason,omitempty"` // 最近一次的污染原因（SET、advisory lock……）
}

// NewMonitor 监测器
func NewMonitor(log *zap.Logger, cfg config.DatabaseConfig) *Monitor {
	if log == nil {
		log = zap.NewNop()
	}
	size := cfg.SlowQuerySampleSize
	if size <= 0 {
		size = 50
	}
	return &Monitor{log: log, cfg: cfg, samples: make([]SlowQuerySample, size)}
}

// attach 把监测挂到池配置上：借出、归还、销毁三个钩子。语句与建连追踪由 Tracer 负责（见 newTracer）
func (m *Monitor) attach(cfg *pgxpool.Config) {
	cfg.PrepareConn = m.prepareConn
	cfg.AfterRelease = m.afterRelease
	cfg.BeforeClose = m.beforeClose
}

// state 连接的记录；池以外建的连接（理论上不会有）当场登记
func (m *Monitor) state(conn *pgx.Conn) *connState {
	if conn == nil {
		return nil
	}
	if v, ok := m.conns.Load(conn); ok {
		return v.(*connState)
	}
	st := &connState{}
	if pg := conn.PgConn(); pg != nil {
		st.pid = pg.PID()
	}
	v, _ := m.conns.LoadOrStore(conn, st)
	return v.(*connState)
}

// ── 池钩子 ──

func (m *Monitor) prepareConn(_ context.Context, conn *pgx.Conn) (bool, error) {
	st := m.state(conn)
	st.mu.Lock()
	st.acquiredAt = time.Now()
	st.reported = false
	st.npc = 0
	if m.cfg.TrackAcquireStack {
		// 跳过 runtime.Callers 与本函数两层；pgx 自己的帧在解析时过滤
		st.npc = runtime.Callers(2, st.pcs[:])
	}
	st.mu.Unlock()
	m.acquireTotal.Add(1)
	return true, nil
}

func (m *Monitor) afterRelease(conn *pgx.Conn) bool {
	st := m.state(conn)
	st.mu.Lock()
	st.acquiredAt = time.Time{}
	st.querySQL = ""
	dirty := st.dirty
	st.mu.Unlock()
	m.releaseTotal.Add(1)
	if dirty != "" {
		m.dirtyDiscards.Add(1)
		m.lastDirty.Store(&dirty)
		m.log.Debug("连接留下了会话级状态，归还时销毁", zap.String("reason", dirty), zap.Uint32("pid", st.pid))
		return false
	}
	return true
}

func (m *Monitor) beforeClose(conn *pgx.Conn) {
	m.conns.Delete(conn)
}

// ── pgx 追踪接口（QueryTracer / BatchTracer / CopyFromTracer / ConnectTracer） ──

func (m *Monitor) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	m.begin(conn, data.SQL)
	return ctx
}

func (m *Monitor) TraceQueryEnd(_ context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	m.end(conn, data.Err, data.CommandTag.RowsAffected())
}

func (m *Monitor) TraceBatchStart(ctx context.Context, conn *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	m.begin(conn, "[batch]")
	return ctx
}

// TraceBatchQuery 批量里的每条语句只看会不会留下会话状态，计时按整批算
func (m *Monitor) TraceBatchQuery(_ context.Context, conn *pgx.Conn, data pgx.TraceBatchQueryData) {
	if reason := sessionStateChange(data.SQL); reason != "" {
		st := m.state(conn)
		st.mu.Lock()
		st.dirty = reason
		st.mu.Unlock()
	}
}

func (m *Monitor) TraceBatchEnd(_ context.Context, conn *pgx.Conn, data pgx.TraceBatchEndData) {
	m.end(conn, data.Err, 0)
}

func (m *Monitor) TraceCopyFromStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceCopyFromStartData) context.Context {
	m.begin(conn, "[copy] "+data.TableName.Sanitize())
	return ctx
}

func (m *Monitor) TraceCopyFromEnd(_ context.Context, conn *pgx.Conn, data pgx.TraceCopyFromEndData) {
	m.end(conn, data.Err, data.CommandTag.RowsAffected())
}

func (m *Monitor) TraceConnectStart(ctx context.Context, _ pgx.TraceConnectStartData) context.Context {
	m.connectTotal.Add(1)
	return ctx
}

func (m *Monitor) TraceConnectEnd(_ context.Context, data pgx.TraceConnectEndData) {
	if data.Err != nil {
		m.connectErrors.Add(1)
		m.log.Warn("数据库建连失败", zap.Error(data.Err))
		return
	}
	m.state(data.Conn)
}

func (m *Monitor) begin(conn *pgx.Conn, sql string) {
	st := m.state(conn)
	if st == nil {
		return
	}
	reason := sessionStateChange(sql)
	now := time.Now()
	st.mu.Lock()
	st.querySQL, st.queryAt = sql, now
	if reason != "" {
		st.dirty = reason
	}
	st.mu.Unlock()
}

func (m *Monitor) end(conn *pgx.Conn, err error, rows int64) {
	st := m.state(conn)
	if st == nil {
		return
	}
	st.mu.Lock()
	sql, started := st.querySQL, st.queryAt
	st.querySQL = ""
	st.mu.Unlock()
	if started.IsZero() || sql == "" {
		return
	}
	elapsed := time.Since(started)
	m.queryTotal.Add(1)
	m.totalQueryNano.Add(int64(elapsed))
	for {
		current := m.maxQueryNano.Load()
		if int64(elapsed) <= current || m.maxQueryNano.CompareAndSwap(current, int64(elapsed)) {
			break
		}
	}
	if err != nil {
		m.queryErrors.Add(1)
	}
	if m.cfg.SlowQueryThreshold <= 0 || elapsed < m.cfg.SlowQueryThreshold {
		return
	}
	m.slowQueries.Add(1)
	verySlow := m.cfg.VerySlowQueryThreshold > 0 && elapsed >= m.cfg.VerySlowQueryThreshold
	if verySlow {
		m.verySlowQuery.Add(1)
	}
	sample := SlowQuerySample{SQL: normalizeSQL(sql), DurationMs: elapsed.Milliseconds(), Rows: rows, PID: st.pid, OccurredAt: started}
	if err != nil {
		sample.Err = truncate(err.Error(), 256)
	}
	m.recordSample(sample)
	fields := []zap.Field{zap.String("sql", sample.SQL), zap.Int64("durationMs", sample.DurationMs), zap.Uint32("pid", sample.PID)}
	if verySlow {
		m.log.Warn("数据库极慢查询", fields...)
	} else {
		m.log.Info("数据库慢查询", fields...)
	}
}

// ── 查询接口 ──

// view 一条连接此刻的现场（锁内拷出来，之后的处理不再持锁）
type connView struct {
	pid        uint32
	acquiredAt time.Time
	pcs        [stackDepth]uintptr
	npc        int
	reported   bool
	querySQL   string
	queryAt    time.Time
}

func (m *Monitor) each(fn func(st *connState, v connView)) {
	m.conns.Range(func(_, value any) bool {
		st := value.(*connState)
		st.mu.Lock()
		v := connView{pid: st.pid, acquiredAt: st.acquiredAt, pcs: st.pcs, npc: st.npc, reported: st.reported,
			querySQL: st.querySQL, queryAt: st.queryAt}
		st.mu.Unlock()
		fn(st, v)
		return true
	})
}

// Stats 汇总进程侧指标（遍历池里的几十条连接，纯内存）
func (m *Monitor) Stats() MonitorStats {
	now := time.Now()
	out := MonitorStats{TrackAcquireStack: m.cfg.TrackAcquireStack}
	m.each(func(_ *connState, v connView) {
		if !v.acquiredAt.IsZero() {
			out.CheckedOut++
			held := now.Sub(v.acquiredAt)
			out.OldestCheckoutMs = max(out.OldestCheckoutMs, held.Milliseconds())
			if m.cfg.ConnHoldThreshold > 0 && held >= m.cfg.ConnHoldThreshold {
				out.LeakSuspectCount++
			}
		}
		if v.querySQL != "" {
			out.InFlightQueries++
			out.OldestInFlightMs = max(out.OldestInFlightMs, now.Sub(v.queryAt).Milliseconds())
		}
	})
	out.AcquireTotal = m.acquireTotal.Load()
	out.ReleaseTotal = m.releaseTotal.Load()
	out.QueryTotal = m.queryTotal.Load()
	out.QueryErrors = m.queryErrors.Load()
	out.SlowQueries = m.slowQueries.Load()
	out.VerySlowQueries = m.verySlowQuery.Load()
	out.ConnectTotal = m.connectTotal.Load()
	out.ConnectErrors = m.connectErrors.Load()
	if out.QueryTotal > 0 {
		out.AvgQueryMs = m.totalQueryNano.Load() / out.QueryTotal / int64(time.Millisecond)
	}
	out.MaxQueryMs = m.maxQueryNano.Load() / int64(time.Millisecond)
	out.DirtyDiscards = m.dirtyDiscards.Load()
	if p := m.lastDirty.Load(); p != nil {
		out.LastDirtyReason = *p
	}
	return out
}

// LeakSuspects 持有时长超过阈值的连接现场，按持有时长倒序
func (m *Monitor) LeakSuspects(limit int) []ConnLeakSuspect {
	if m.cfg.ConnHoldThreshold <= 0 {
		return nil
	}
	now := time.Now()
	suspects := make([]ConnLeakSuspect, 0, 4)
	m.each(func(_ *connState, v connView) {
		if v.acquiredAt.IsZero() || now.Sub(v.acquiredAt) < m.cfg.ConnHoldThreshold {
			return
		}
		suspects = append(suspects, ConnLeakSuspect{
			PID: v.pid, HeldMs: now.Sub(v.acquiredAt).Milliseconds(), Since: v.acquiredAt,
			Stack: symbolize(v.pcs[:v.npc]), Query: normalizeSQL(v.querySQL), Reported: v.reported,
		})
	})
	sort.Slice(suspects, func(i, j int) bool { return suspects[i].HeldMs > suspects[j].HeldMs })
	if limit > 0 && len(suspects) > limit {
		suspects = suspects[:limit]
	}
	return suspects
}

// InFlightQueries 在途语句，按已耗时倒序
func (m *Monitor) InFlightQueries(limit int) []InFlightQuery {
	now := time.Now()
	items := make([]InFlightQuery, 0, 4)
	m.each(func(_ *connState, v connView) {
		if v.querySQL == "" {
			return
		}
		items = append(items, InFlightQuery{SQL: normalizeSQL(v.querySQL), ElapsedMs: now.Sub(v.queryAt).Milliseconds(), StartedAt: v.queryAt, PID: v.pid})
	})
	sort.Slice(items, func(i, j int) bool { return items[i].ElapsedMs > items[j].ElapsedMs })
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items
}

// SlowQuerySamples 慢查询样本（最近的在前）
func (m *Monitor) SlowQuerySamples() []SlowQuerySample {
	m.sampleMu.Lock()
	defer m.sampleMu.Unlock()
	size := len(m.samples)
	count := m.sampleIdx
	if m.sampleFull {
		count = size
	}
	out := make([]SlowQuerySample, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, m.samples[(m.sampleIdx-1-i+size*2)%size])
	}
	return out
}

// SweepLeaks 对新出现的泄漏嫌疑打一次日志（每次借出只报一次），返回本轮新增数量
func (m *Monitor) SweepLeaks() int {
	if m.cfg.ConnHoldThreshold <= 0 {
		return 0
	}
	now := time.Now()
	fresh := 0
	m.conns.Range(func(_, value any) bool {
		st := value.(*connState)
		st.mu.Lock()
		if st.acquiredAt.IsZero() || st.reported || now.Sub(st.acquiredAt) < m.cfg.ConnHoldThreshold {
			st.mu.Unlock()
			return true
		}
		st.reported = true
		held, pid, pcs, npc, query := now.Sub(st.acquiredAt), st.pid, st.pcs, st.npc, st.querySQL
		st.mu.Unlock()
		fresh++
		fields := []zap.Field{zap.Uint32("pid", pid), zap.Duration("held", held), zap.Duration("threshold", m.cfg.ConnHoldThreshold)}
		if stack := symbolize(pcs[:npc]); stack != "" {
			fields = append(fields, zap.String("acquiredAt", stack))
		}
		if query != "" {
			fields = append(fields, zap.String("query", normalizeSQL(query)))
		}
		m.log.Warn("疑似数据库连接泄漏：连接借出后长时间未归还", fields...)
		return true
	})
	return fresh
}

func (m *Monitor) recordSample(sample SlowQuerySample) {
	m.sampleMu.Lock()
	defer m.sampleMu.Unlock()
	if len(m.samples) == 0 {
		return
	}
	m.samples[m.sampleIdx] = sample
	m.sampleIdx = (m.sampleIdx + 1) % len(m.samples)
	if m.sampleIdx == 0 {
		m.sampleFull = true
	}
}

// symbolize 把借出现场的程序计数器解析成「函数 @ 文件:行」，只留项目自己的帧（跳过连接层本身），最多 12 层
func symbolize(pcs []uintptr) string {
	if len(pcs) == 0 {
		return ""
	}
	frames := runtime.CallersFrames(pcs)
	kept := make([]string, 0, 12)
	for {
		frame, more := frames.Next()
		if strings.HasPrefix(frame.Function, "aegis/") && !strings.HasPrefix(frame.Function, "aegis/internal/db.(*Monitor)") &&
			!strings.HasPrefix(frame.Function, "aegis/internal/db.(*Postgres)") {
			kept = append(kept, frame.Function+" @ "+frame.File+":"+strconv.Itoa(frame.Line))
			if len(kept) >= 12 {
				break
			}
		}
		if !more {
			break
		}
	}
	return strings.Join(kept, "\n")
}

// normalizeSQL 压平空白并截断，避免长 SQL 撑爆日志与响应体
func normalizeSQL(sql string) string {
	if sql == "" {
		return ""
	}
	return truncate(strings.Join(strings.Fields(sql), " "), 512)
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
