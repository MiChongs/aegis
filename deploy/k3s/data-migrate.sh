#!/usr/bin/env bash
# Swarm（香港）→ k3s（新节点）的数据库迁移（docs/k3s-deploy.md「迁移」一节）。出错就地终止。
#
#   dump     在旧 manager 上执行：导出角色与各库，写到 OUT_DIR（默认 /srv/aegis/backups/k3s-migrate）
#   restore  在新节点上执行：把 IN_DIR 里的导出恢复进集群里的 Postgres（要求库还是空的）
#
# 只迁用户与业务数据：日志、追踪、投递记录、指标这类表只迁表结构、不迁行（LOG_TABLES）。
# 风控平台（ClickHouse、Milvus、Nebula）、Redis、NATS 不迁，在新节点上从空开始。
# 用户上传的文件在 Cloudflare R2，不在本机，不需要搬。
set -euo pipefail

# 只迁结构、不迁数据的表（pg_dump --exclude-table-data 的模式，按 public schema）
LOG_TABLES=(
  admin_audit_logs session_audit_logs login_audit_logs 'login_geo_events*'
  ai_gateway_request_traces ai_gateway_requests
  risk_assessments risk_trail_events
  notify_deliveries email_deliveries payment_callback_logs app_function_invocations firewall_logs
  traffic_metrics_minute geo_stats_hourly app_splash_ad_events
)
# 要迁的库（主库名取 cluster.env 的 AEGIS_PG_DB）
EXTRA_DBS=(temporal temporal_visibility aegis_music aegis_risk)

env_get() { grep -E "^$1=" /etc/aegis/cluster.env | head -1 | cut -d= -f2-; }

cmd="${1:-}"
case "$cmd" in
  dump)
    OUT_DIR="${OUT_DIR:-/srv/aegis/backups/k3s-migrate}"
    user=$(env_get AEGIS_PG_USER); db=$(env_get AEGIS_PG_DB)
    container=$(docker ps -q -f name=aegis_postgres | head -1)
    [ -n "$container" ] || { echo "找不到 aegis_postgres 容器" >&2; exit 1; }
    mkdir -p "$OUT_DIR"; rm -f "$OUT_DIR"/*.dump "$OUT_DIR"/globals.sql "$OUT_DIR"/SHA256SUMS
    excludes=()
    for t in "${LOG_TABLES[@]}"; do excludes+=("--exclude-table-data=public.$t"); done
    echo "▶ 角色"
    docker exec "$container" pg_dumpall -U "$user" --roles-only > "$OUT_DIR/globals.sql"
    echo "▶ 主库 $db（日志表只迁结构）"
    docker exec "$container" pg_dump -U "$user" -d "$db" -Fc -Z zstd:6 "${excludes[@]}" > "$OUT_DIR/$db.dump"
    for d in "${EXTRA_DBS[@]}"; do
      echo "▶ $d"
      docker exec "$container" pg_dump -U "$user" -d "$d" -Fc -Z zstd:6 > "$OUT_DIR/$d.dump"
    done
    (cd "$OUT_DIR" && sha256sum globals.sql ./*.dump > SHA256SUMS)
    ls -lh "$OUT_DIR"
    ;;
  restore)
    IN_DIR="${IN_DIR:-/srv/aegis/backups/k3s-migrate}"
    (cd "$IN_DIR" && sha256sum -c SHA256SUMS)
    user=$(env_get AEGIS_PG_USER); db=$(env_get AEGIS_PG_DB)
    pod=$(kubectl -n aegis get pod -l app.kubernetes.io/name=postgres -o jsonpath='{.items[0].metadata.name}')
    [ -n "$pod" ] || { echo "集群里找不到 Postgres" >&2; exit 1; }
    tables=$(kubectl -n aegis exec "$pod" -- psql -U "$user" -d "$db" -Atc "select count(*) from pg_tables where schemaname='public'")
    [ "$tables" = 0 ] || [ "${FORCE:-}" = 1 ] || { echo "主库里已有 $tables 张表：确认要覆盖时加 FORCE=1" >&2; exit 1; }
    echo "▶ 角色（已存在的角色报错可忽略）"
    kubectl -n aegis exec -i "$pod" -- psql -U "$user" -d postgres -q < "$IN_DIR/globals.sql" || true
    for f in "$IN_DIR"/*.dump; do
      d=$(basename "$f" .dump)
      echo "▶ $d"
      kubectl -n aegis exec "$pod" -- psql -U "$user" -d postgres -qc "DROP DATABASE IF EXISTS \"$d\" WITH (FORCE)"
      kubectl -n aegis exec "$pod" -- psql -U "$user" -d postgres -qc "CREATE DATABASE \"$d\" OWNER \"$user\""
      # 并行恢复要能随机读文件，不能从管道读：先拷进 Pod
      kubectl -n aegis cp "$f" "$pod:/tmp/$d.dump"
      kubectl -n aegis exec "$pod" -- pg_restore -U "$user" -d "$d" --no-owner --role="$user" -j 8 --exit-on-error "/tmp/$d.dump"
      kubectl -n aegis exec "$pod" -- rm -f "/tmp/$d.dump"
    done
    echo "完成"
    ;;
  *)
    echo "用法：$0 dump|restore" >&2; exit 2 ;;
esac
