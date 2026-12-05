-- Aegis 业务连接的最小权限角色 aegis_app（docs/database.md「连接角色」）。
--
-- 以表的属主身份执行（跑迁移的那个账号），可重复执行：
--   kubectl -n aegis exec -i deploy/postgres -- psql -U <属主> -d <库名> < deploy/docker/postgres/app-role.sql
--   kubectl -n aegis exec -it deploy/postgres -- psql -U <属主> -d <库名> -c '\password aegis_app'
-- 然后：POSTGRES_DSN 换成 aegis_app，POSTGRES_MAINTENANCE_DSN 填原来的属主连接串（迁移与命令行任务用），
-- 确认启动日志没有「数据库连接安全体检」告警后，再打开 POSTGRES_REFUSE_SUPERUSER=true。
--
-- aegis_app 能做的：读写全部业务表与序列、调用函数（含以属主身份执行的分区维护函数）、
-- 看全部会话（管理端「会话」页与监测）、结束非超级用户的会话（管理端「结束会话」与清道夫）。
-- 不能做的：建表、改表、删表、建角色、读写服务器文件、执行系统命令（COPY ... TO PROGRAM）。

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'aegis_app') THEN
        CREATE ROLE aegis_app LOGIN;
    END IF;
    -- 每次都重置一遍属性：防止有人手工给它加过超级用户或建角色的权限
    ALTER ROLE aegis_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT;
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO aegis_app', current_database());
    EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO aegis_app', current_user);
    EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO aegis_app', current_user);
    EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT EXECUTE ON FUNCTIONS TO aegis_app', current_user);
END
$$;

-- 业务角色在 public 下只能用、不能建
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM aegis_app;
GRANT USAGE ON SCHEMA public TO aegis_app;

-- 现有对象（之后迁移新建的对象由上面的默认权限覆盖；分区维护函数新建的月分区同样属于属主）
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO aegis_app;
GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO aegis_app;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO aegis_app;

-- 监测与会话管理：读全部会话的统计与语句、结束非超级用户会话
GRANT pg_read_all_stats TO aegis_app;
GRANT pg_signal_backend TO aegis_app;
