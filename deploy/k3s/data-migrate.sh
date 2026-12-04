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

# 只迁结构、不迁数据的表（pg_dump --exclude-table-data 的模式，按 public schema）。
# 被业务表外键引用的不能放进来：ai_gateway_requests（ai_gateway_jobs 引用）、email_deliveries（退信名单 email_suppressions 引用）照常迁
LOG_TABLES=(
  admin_audit_logs session_audit_logs login_audit_logs 'login_geo_events*'
  ai_gateway_request_traces
  risk_assessments risk_trail_events
  notify_deliveries payment_callback_logs app_function_invocations firewall_logs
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
    # 在第一次 aegisctl deploy 之前执行：用与 chart 相同的镜像、相同的数据目录起一个临时 Postgres 容器恢复，
    # 恢复完停掉它，chart 里的 Postgres 接着用这份数据（先装 chart 的话，迁移钩子会在空库里建表，恢复就撞上了）。
    IN_DIR="${IN_DIR:-/srv/aegis/backups/k3s-migrate}"
    PG_IMAGE="${PG_IMAGE:-127.0.0.1:5000/bryanlin16899/postgres-vector-postgis:17.4}"
    PG_DIR="${PG_DIR:-$(env_get AEGIS_PG_DIR)}"; PG_DIR="${PG_DIR:-/srv/aegis/postgres}"
    (cd "$IN_DIR" && sha256sum -c SHA256SUMS)
    if kubectl -n aegis get deploy postgres > /dev/null 2>&1; then
      echo "集群里已经有 Postgres：先 aegisctl down，再恢复" >&2; exit 1
    fi
    if [ -n "$(ls -A "$PG_DIR" 2> /dev/null)" ] && [ "${FORCE:-}" != 1 ]; then
      echo "$PG_DIR 不是空目录：确认要覆盖时加 FORCE=1" >&2; exit 1
    fi
    user=$(env_get AEGIS_PG_USER); db=$(env_get AEGIS_PG_DB)
    docker rm -f aegis-pg-restore > /dev/null 2>&1 || true
    docker run -d --name aegis-pg-restore --shm-size 1g \
      -e POSTGRES_USER="$user" -e POSTGRES_PASSWORD="$(env_get AEGIS_PG_PASSWORD)" -e POSTGRES_DB="$db" -e TZ=Asia/Shanghai \
      -v "$PG_DIR:/var/lib/postgresql/data" -v "$IN_DIR:/restore:ro" "$PG_IMAGE" > /dev/null
    trap 'docker stop -t 60 aegis-pg-restore > /dev/null; docker rm aegis-pg-restore > /dev/null' EXIT
    for i in $(seq 1 60); do
      docker exec aegis-pg-restore pg_isready -U "$user" -d "$db" > /dev/null 2>&1 && break
      sleep 2
    done
    # 首次初始化时入口脚本会重启一次数据库：等它稳定
    sleep 5
    docker exec aegis-pg-restore pg_isready -U "$user" -d "$db" > /dev/null
    psql() { docker exec -i aegis-pg-restore psql -v ON_ERROR_STOP=1 -U "$user" "$@"; }
    echo "▶ 角色（已存在的角色报错可忽略）"
    docker exec -i aegis-pg-restore psql -U "$user" -d postgres -q < "$IN_DIR/globals.sql" || true
    for f in "$IN_DIR"/*.dump; do
      d=$(basename "$f" .dump)
      echo "▶ $d"
      psql -d postgres -qc "DROP DATABASE IF EXISTS \"$d\" WITH (FORCE)"
      psql -d postgres -qc "CREATE DATABASE \"$d\" OWNER \"$user\""
      docker exec aegis-pg-restore pg_restore -U "$user" -d "$d" --no-owner --role="$user" -j 8 --exit-on-error "/restore/$d.dump"
    done
    echo "▶ 核对"
    psql -d "$db" -Atc "select 'users', count(*) from users union all select 'lottery_draws', count(*) from lottery_draws union all select 'tickets', count(*) from tickets"
    echo "完成：现在可以 aegisctl deploy"
    ;;
  *)
    echo "用法：$0 dump|restore" >&2; exit 2 ;;
esac
