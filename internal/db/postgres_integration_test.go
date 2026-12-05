package db

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"aegis/internal/config"
)

// 集成测试连真实 Postgres：AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55433/postgres?sslmode=disable go test ./internal/db/
func testDSN(t testing.TB) string {
	dsn := os.Getenv("AEGIS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("AEGIS_TEST_PG_DSN 未设置")
	}
	return dsn
}

func openTest(t testing.TB, profile Profile, dbCfg config.DatabaseConfig) *Postgres {
	t.Helper()
	cfg := config.PostgresConfig{DSN: testDSN(t), MaxConns: 4, MinConns: 1, MaxConnLifetime: time.Hour,
		StatementTimeout: 30 * time.Second, LockTimeout: 10 * time.Second, IdleInTxTimeout: time.Minute,
		MaintenanceMaxConns: 2, MaintenanceLockTimeout: time.Minute}
	h, err := OpenPostgres(context.Background(), Options{Postgres: cfg, Database: dbCfg, Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(context.Background()) })
	return h
}

func backendPID(t *testing.T, h *Postgres) (pid uint32) {
	t.Helper()
	if err := h.Pool.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return pid
}

// 留下会话状态的连接归还时销毁：下一个借用者拿不到被改过的 statement_timeout，也撞不上别人没放的锁
func TestDirtySessionIsDiscarded(t *testing.T) {
	h := openTest(t, ProfileApp, config.DatabaseConfig{})
	ctx := context.Background()
	// 池里只留一条连接，确保下一次借到的要么是同一条，要么是新建的
	h.Pool.Reset()

	conn, err := h.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dirtyPID := conn.Conn().PgConn().PID()
	if _, err := conn.Exec(ctx, `SET statement_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(424242)`); err != nil {
		t.Fatal(err)
	}
	conn.Release()

	var timeout string
	if err := h.Pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if timeout != "30s" {
		t.Fatalf("下一个借用者看到的 statement_timeout = %q，应为启动参数 30s", timeout)
	}
	if pid := backendPID(t, h); pid == dirtyPID {
		t.Fatal("被污染的连接回到了池里")
	}
	// 会话锁随连接关闭释放：另一条连接立刻拿得到
	var got bool
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := h.Pool.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(424242)`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !got {
		t.Fatal("会话级 advisory lock 没有随连接释放")
	}
	stats := h.Monitor.Stats()
	if stats.DirtyDiscards != 1 || stats.LastDirtyReason == "" {
		t.Fatalf("应记一次污染销毁：%+v", stats)
	}

	// 事务内的 SET LOCAL 与 xact 锁不算污染
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1)`); err != nil {
		t.Fatal(err)
	}
	// 抽奖事务的写法：事务内 set_config 加共享 xact 锁
	if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true), pg_advisory_xact_lock_shared($2, $3::int)`, "3s", int32(7), 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := h.Monitor.Stats().DirtyDiscards; got != 1 {
		t.Fatalf("事务内的局部设置不该销毁连接，污染销毁数 = %d", got)
	}
}

// 借出不还的连接能定位到借出它的代码行，同时看得到它正在跑的语句
func TestLeakSuspectPointsAtCaller(t *testing.T) {
	h := openTest(t, ProfileApp, config.DatabaseConfig{TrackAcquireStack: true, ConnHoldThreshold: 50 * time.Millisecond})
	ctx := context.Background()
	conn, err := h.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = conn.Exec(ctx, `SELECT pg_sleep(0.3)`)
	}()
	time.Sleep(150 * time.Millisecond)

	suspects := h.Monitor.LeakSuspects(10)
	if len(suspects) != 1 {
		t.Fatalf("应有 1 条泄漏嫌疑，得到 %d", len(suspects))
	}
	s := suspects[0]
	if !strings.Contains(s.Stack, "TestLeakSuspectPointsAtCaller") || strings.Contains(s.Stack, "aegis/internal/db.(*Monitor)") {
		t.Fatalf("借出现场应指向测试函数、不含连接层自身的帧：\n%s", s.Stack)
	}
	if !strings.Contains(s.Query, "pg_sleep") {
		t.Fatalf("应带上正在执行的语句：%q", s.Query)
	}
	if inflight := h.Monitor.InFlightQueries(10); len(inflight) != 1 || !strings.Contains(inflight[0].SQL, "pg_sleep") {
		t.Fatalf("在途语句：%+v", inflight)
	}
	if n := h.Monitor.SweepLeaks(); n != 1 {
		t.Fatalf("第一次扫描应报 1 条，得到 %d", n)
	}
	if n := h.Monitor.SweepLeaks(); n != 0 {
		t.Fatalf("同一次借出不该重复报，得到 %d", n)
	}
	<-done
	stats := h.Monitor.Stats()
	if stats.QueryTotal == 0 || stats.MaxQueryMs < 250 {
		t.Fatalf("语句计时没记上：%+v", stats)
	}
}

// 两种用途的会话参数：业务连接有上限，维护连接语句不限时、等锁更久
func TestProfilesSessionParams(t *testing.T) {
	app := openTest(t, ProfileApp, config.DatabaseConfig{})
	mnt := openTest(t, ProfileMaintenance, config.DatabaseConfig{})
	ctx := context.Background()
	show := func(h *Postgres, name string) string {
		var v string
		if err := h.Pool.QueryRow(ctx, `SELECT current_setting($1)`, name).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, want := range map[string]string{"statement_timeout": "30s", "lock_timeout": "10s", "idle_in_transaction_session_timeout": "1min", "application_name": "aegis"} {
		if got := show(app, name); got != want {
			t.Errorf("业务连接 %s = %q，应为 %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"statement_timeout": "0", "lock_timeout": "1min", "idle_in_transaction_session_timeout": "10min", "application_name": "aegis-maintenance"} {
		if got := show(mnt, name); got != want {
			t.Errorf("维护连接 %s = %q，应为 %q", name, got, want)
		}
	}
	if mnt.Pool.Config().MaxConns != 2 || mnt.Pool.Config().MinConns != 0 {
		t.Fatalf("维护连接池容量：%d/%d", mnt.Pool.Config().MinConns, mnt.Pool.Config().MaxConns)
	}
}

// 体检认得出超级用户；拒绝超级用户的配置让业务池打不开，维护池不受影响
func TestPostureSuperuser(t *testing.T) {
	h := openTest(t, ProfileApp, config.DatabaseConfig{})
	if !h.Posture.Superuser || h.Posture.CurrentUser != "postgres" || h.Posture.ServerMaxConnections == 0 || !h.Posture.PrivateHost {
		t.Fatalf("体检结果：%+v", h.Posture)
	}
	if len(h.Posture.Warnings) == 0 || !strings.Contains(h.Posture.Warnings[0], "超级用户") {
		t.Fatalf("应告警超级用户：%v", h.Posture.Warnings)
	}
	cfg := config.PostgresConfig{DSN: testDSN(t), MaxConns: 2, RefuseSuperuser: true, MaintenanceMaxConns: 1}
	if _, err := OpenPostgres(context.Background(), Options{Postgres: cfg, Profile: ProfileApp}); err != ErrSuperuser {
		t.Fatalf("应拒绝以超级用户打开业务池，得到 %v", err)
	}
	m, err := OpenPostgres(context.Background(), Options{Postgres: cfg, Profile: ProfileMaintenance})
	if err != nil {
		t.Fatalf("维护池不受这条限制：%v", err)
	}
	m.Close(context.Background())
}

// 同用途同连接串在进程内只开一个池，最后一个使用者关闭时才真正关
func TestSharedPostgresRefCount(t *testing.T) {
	cfg := config.PostgresConfig{DSN: testDSN(t), MaxConns: 2, MaintenanceMaxConns: 1}
	ctx := context.Background()
	a, err := SharedPostgres(ctx, Options{Postgres: cfg, Profile: ProfileApp})
	if err != nil {
		t.Fatal(err)
	}
	b, err := SharedPostgres(ctx, Options{Postgres: cfg, Profile: ProfileApp})
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("同一进程应共用一个业务池")
	}
	a.Close(ctx)
	if _, err := b.Ping(ctx); err != nil {
		t.Fatalf("还有使用者时池不该关：%v", err)
	}
	b.Close(ctx)
	if _, err := b.Ping(ctx); err == nil {
		t.Fatal("最后一个使用者关闭后池应已关闭")
	}
	c, err := SharedPostgres(ctx, Options{Postgres: cfg, Profile: ProfileApp})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if c == a {
		t.Fatal("关闭后再要应得到新池")
	}
}

// 与旧观测装置的同一组压测：16 条连接上并发 SELECT 1
func BenchmarkParallelSelect(b *testing.B) {
	for _, track := range []bool{false, true} {
		name := "stack=off"
		if track {
			name = "stack=on"
		}
		b.Run(name, func(b *testing.B) {
			cfg := config.PostgresConfig{DSN: testDSN(b), MaxConns: 16, MinConns: 16, MaxConnLifetime: time.Hour, StatementTimeout: 30 * time.Second}
			h, err := OpenPostgres(context.Background(), Options{Postgres: cfg, Profile: ProfileApp,
				Database: config.DatabaseConfig{TrackAcquireStack: track, SlowQueryThreshold: time.Second, ConnHoldThreshold: 30 * time.Second, WarmupOnStart: true}})
			if err != nil {
				b.Fatal(err)
			}
			defer h.Close(context.Background())
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				var n int
				for pb.Next() {
					if err := h.Pool.QueryRow(context.Background(), "SELECT 1").Scan(&n); err != nil {
						b.Error(err)
						return
					}
				}
			})
		})
	}
}
