-- 登录地理分区的建表与删表交给以属主身份执行的函数（SECURITY DEFINER）。
--
-- 业务连接改用最小权限角色（deploy/docker/postgres/app-role.sql）后没有建表、删表的权限，
-- 而 Worker 每天要给 login_geo_events 建下个月的分区、删掉保留期外的旧分区。
-- 函数以属主身份执行，只能做这两件事；search_path 固定，调用方无法用同名对象劫持函数里的引用。

CREATE OR REPLACE FUNCTION ensure_login_geo_partition(month_start DATE) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    part_start DATE := date_trunc('month', month_start)::date;
    part_end   DATE := (date_trunc('month', month_start) + INTERVAL '1 month')::date;
    part_name  TEXT := 'login_geo_events_' || to_char(part_start, 'YYYYMM');
BEGIN
    IF to_regclass(part_name) IS NULL THEN
        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS %I PARTITION OF login_geo_events FOR VALUES FROM (%L) TO (%L)',
            part_name, part_start, part_end
        );
    END IF;
END;
$$;

-- drop_login_geo_partitions_before 删除早于 cutoff_month（YYYYMM）的月分区，返回删掉的分区名。
-- 只认 login_geo_events 的子表、且名字严格是 login_geo_events_YYYYMM。
CREATE OR REPLACE FUNCTION drop_login_geo_partitions_before(cutoff_month TEXT) RETURNS SETOF TEXT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    part TEXT;
BEGIN
    IF cutoff_month IS NULL OR cutoff_month !~ '^[0-9]{6}$' THEN
        RAISE EXCEPTION 'cutoff_month 应为 YYYYMM，得到 %', cutoff_month;
    END IF;
    FOR part IN
        SELECT c.relname::text
          FROM pg_inherits i
          JOIN pg_class c ON c.oid = i.inhrelid
          JOIN pg_class p ON p.oid = i.inhparent
         WHERE p.relname = 'login_geo_events'
           AND c.relname ~ '^login_geo_events_[0-9]{6}$'
           AND right(c.relname, 6) < cutoff_month
         ORDER BY c.relname
    LOOP
        EXECUTE format('DROP TABLE IF EXISTS %I', part);
        RETURN NEXT part;
    END LOOP;
END;
$$;

-- SECURITY DEFINER 函数默认人人可调：收回，只给业务角色（app-role.sql 授权）
REVOKE ALL ON FUNCTION ensure_login_geo_partition(DATE) FROM PUBLIC;
REVOKE ALL ON FUNCTION drop_login_geo_partitions_before(TEXT) FROM PUBLIC;
