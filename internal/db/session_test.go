package db

import "testing"

func TestSessionStateChange(t *testing.T) {
	cases := []struct {
		sql  string
		want string
	}{
		// 不留状态
		{"SELECT 1", ""},
		{"  select * from users where account = $1", ""},
		{"SET LOCAL statement_timeout = 0", ""},
		{"set local lock_timeout = '1s'", ""},
		{"SET TRANSACTION ISOLATION LEVEL SERIALIZABLE", ""},
		{"SET CONSTRAINTS ALL DEFERRED", ""},
		{"SELECT pg_advisory_xact_lock(42)", ""},
		{"SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))", ""},
		{"SELECT pg_advisory_unlock(hashtextextended($1, 0))", ""},
		{"UPDATE settings SET value = $1 WHERE key = $2", ""},
		{"INSERT INTO t (a) VALUES ($1) ON CONFLICT (a) DO UPDATE SET a = EXCLUDED.a", ""},
		{"CREATE TABLE IF NOT EXISTS x (id int)", ""},
		{"RESET statement_timeout", ""},
		{"-- 注释\nSELECT 1", ""},
		{"", ""},
		// 留状态
		{"SET statement_timeout = 0", "SET"},
		{"set search_path to evil", "SET"},
		{"SET SESSION AUTHORIZATION other", "SET"},
		{"SET ROLE admin", "SET"},
		{"/* hint */ SET work_mem = '1GB'", "SET"},
		{"-- x\n  set application_name = 'x'", "SET"},
		{"SET LOCALE_X = 1", "SET"},
		{"DISCARD ALL", "DISCARD"},
		{"LISTEN channel", "LISTEN"},
		{"PREPARE s AS SELECT 1", "PREPARE"},
		{"DEALLOCATE ALL", "DEALLOCATE"},
		{"CREATE TEMP TABLE t (id int)", "CREATE TEMP"},
		{"create temporary table t (id int)", "CREATE TEMP"},
		{"DECLARE c CURSOR WITH HOLD FOR SELECT 1", "DECLARE WITH HOLD"},
		{"SELECT pg_advisory_lock(hashtextextended($1, 0))", "advisory lock"},
		{"SELECT PG_TRY_ADVISORY_LOCK(1)", "advisory lock"},
		{"SELECT pg_advisory_lock_shared(1)", "advisory lock"},
		{"SELECT set_config('search_path', 'x', false)", "set_config"},
		{"SELECT set_config('lock_timeout', $1, $2)", "set_config"},
		{"SELECT set_config('a', 'x,y)', true), set_config('b', 'z', false)", "set_config"},
		// 事务内的 set_config（第三个参数 true）不算：抽奖事务的两种写法
		{"SELECT set_config('lock_timeout', $1, true), pg_advisory_xact_lock_shared($2, $3::int)", ""},
		{"SELECT set_config('statement_timeout', '0', true), pg_advisory_xact_lock(hashtextextended($1, 0))", ""},
		{"SELECT SET_CONFIG ( 'work_mem', '(64MB)', TRUE )", ""},
	}
	for _, c := range cases {
		if got := sessionStateChange(c.sql); got != c.want {
			t.Errorf("sessionStateChange(%q) = %q，应为 %q", c.sql, got, c.want)
		}
	}
}

func BenchmarkSessionStateChangeTypical(b *testing.B) {
	sql := `SELECT id, name, COALESCE(app_key, ''), status, COALESCE(disabled_reason, ''), register_status FROM apps WHERE id = $1 LIMIT 1`
	for i := 0; i < b.N; i++ {
		sessionStateChange(sql)
	}
}
