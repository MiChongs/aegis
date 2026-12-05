DROP FUNCTION IF EXISTS drop_login_geo_partitions_before(TEXT);

CREATE OR REPLACE FUNCTION ensure_login_geo_partition(month_start DATE) RETURNS void AS $$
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
$$ LANGUAGE plpgsql;
ALTER FUNCTION ensure_login_geo_partition(DATE) SECURITY INVOKER;
ALTER FUNCTION ensure_login_geo_partition(DATE) RESET search_path;
GRANT EXECUTE ON FUNCTION ensure_login_geo_partition(DATE) TO PUBLIC;
