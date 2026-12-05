{{/* 镜像全名：registry/repository:tag；tag 为空时报错，免得部署出 :latest */}}
{{- define "aegis.image" -}}
{{- $img := index .root.Values.images .name -}}
{{- $tag := $img.tag | default (.fallback | default "") -}}
{{- if not $tag }}{{ fail (printf "images.%s.tag 没有设置" .name) }}{{ end -}}
{{ .root.Values.registry }}/{{ $img.repository }}:{{ $tag }}
{{- end -}}

{{/* 通用标签 */}}
{{- define "aegis.labels" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/part-of: aegis
{{- end -}}

{{/* 有状态服务钉在数据节点上（单节点时 dataNode 留空，不加约束） */}}
{{- define "aegis.dataNode" -}}
{{- if .Values.dataNode }}
nodeSelector:
  kubernetes.io/hostname: {{ .Values.dataNode | quote }}
{{- end }}
{{- end -}}

{{/* 读 cluster.env 的服务：Secret 变了要滚动重启 */}}
{{- define "aegis.envChecksum" -}}
aegis.dev/env-checksum: {{ .Values.envChecksum | quote }}
{{- end -}}

{{/*
主服务连接配置：覆盖 cluster.env 里的同名项（地址必须是集群内地址）。
口令用 $(变量) 引用 envFrom 读进来的 cluster.env，不在清单里写明文。
*/}}
{{- define "aegis.appEnv" -}}
# 业务连接用 AEGIS_PG_APP_*（最小权限角色 aegis_app；没单独配时 aegisctl 填成属主），
# 迁移与命令行任务用属主（docs/database.md「连接角色」）
- name: POSTGRES_DSN
  value: "postgres://$(AEGIS_PG_APP_USER):$(AEGIS_PG_APP_PASSWORD)@aegis-postgres:5432/$(AEGIS_PG_DB)?$(AEGIS_PG_DSN_PARAMS)"
- name: POSTGRES_MAINTENANCE_DSN
  value: "postgres://$(AEGIS_PG_USER):$(AEGIS_PG_PASSWORD)@aegis-postgres:5432/$(AEGIS_PG_DB)?$(AEGIS_PG_DSN_PARAMS)"
- name: REDIS_ADDR
  value: aegis-redis:6379
- name: REDIS_PASSWORD
  value: $(AEGIS_REDIS_PASSWORD)
- name: NATS_URL
  value: nats://$(AEGIS_NATS_USER):$(AEGIS_NATS_PASSWORD)@aegis-nats:4222
# passthrough:/// 不可省略：grpc-go 默认的 dns 解析器会把 Service 名解析成 SRV 查询，超时
- name: TEMPORAL_HOST_PORT
  value: passthrough:///aegis-temporal:7233
- name: RISK_ETCD_ENDPOINTS
  value: risk-etcd:2379
- name: MUSIC_RPC_URL
  value: http://music-rec:8096
- name: LISTEN_TOGETHER_RPC_URL
  value: http://listen-together:8091
# 不在启动时迁移：由 pre-upgrade 钩子任务 aegis-migrate 执行（带 advisory lock，可重复执行）
- name: MIGRATE_ON_BOOT
  value: "false"
- name: TZ
  value: {{ .Values.timezone | quote }}
- name: POD_NAME
  valueFrom:
    fieldRef: {fieldPath: metadata.name}
# 节点 ID 决定流水号槽位与选主身份：StatefulSet 的 Pod 名（aegis-api-0、aegis-worker-1）稳定且唯一
- name: AEGIS_NODE_ID
  value: $(POD_NAME)
{{- end -}}

{{/*
从 Secret aegis-env 逐项取值（风控、音乐、Flink 只拿自己要的几项，不像主服务那样整份 envFrom）。
键名后缀 ? 表示可选：cluster.env 里没有时不设这个变量。
*/}}
{{- define "aegis.secretEnv" -}}
{{- range . }}
{{- $optional := hasSuffix "?" . }}
{{- $key := trimSuffix "?" . }}
- name: {{ $key }}
  valueFrom:
    secretKeyRef: {name: aegis-env, key: {{ $key }}{{ if $optional }}, optional: true{{ end }}}
{{- end }}
{{- end -}}

{{/* 风控服务共用配置（Postgres / NATS 凭据用主库的） */}}
{{- define "aegis.riskEnv" -}}
{{ include "aegis.secretEnv" (list "AEGIS_PG_USER" "AEGIS_PG_PASSWORD" "AEGIS_PG_DB" "AEGIS_NATS_USER" "AEGIS_NATS_PASSWORD"
  "RISK_REDIS_PASSWORD" "RISK_CLICKHOUSE_PASSWORD" "RISK_NEBULA_PASSWORD" "RISK_RUSTFS_ACCESS_KEY" "RISK_RUSTFS_SECRET_KEY"
  "RISK_INTERNAL_TOKEN" "RISK_STREAM_MAX_BYTES" "RISK_PROXY_CIDRS?") }}
- name: RISK_ETCD_ENDPOINTS
  value: risk-etcd:2379
- name: RISK_REDIS_ADDRS
  value: risk-redis-1:7001,risk-redis-2:7002,risk-redis-3:7003
- name: RISK_PG_DSN
  value: postgres://$(AEGIS_PG_USER):$(AEGIS_PG_PASSWORD)@aegis-postgres:5432/aegis_risk?sslmode=disable
- name: RISK_PG_ADMIN_DSN
  value: postgres://$(AEGIS_PG_USER):$(AEGIS_PG_PASSWORD)@aegis-postgres:5432/$(AEGIS_PG_DB)?sslmode=disable
- name: RISK_NATS_URL
  value: nats://$(AEGIS_NATS_USER):$(AEGIS_NATS_PASSWORD)@aegis-nats:4222
- name: RISK_CLICKHOUSE_ADDR
  value: risk-clickhouse:9000
- name: RISK_CLICKHOUSE_USER
  value: aegis
- name: RISK_CLICKHOUSE_DB
  value: aegis_risk
- name: RISK_NEBULA_ADDRS
  value: risk-nebula-graphd:9669
- name: RISK_NEBULA_USER
  value: root
- name: RISK_NEBULA_STORAGED
  value: risk-nebula-storaged:9779
- name: RISK_MILVUS_ADDR
  value: risk-milvus:19530
- name: RISK_RISINGWAVE_DSN
  value: postgres://root@risk-risingwave:4566/dev?sslmode=disable
- name: RISK_S3_ENDPOINT
  value: risk-rustfs:9000
- name: RISK_S3_ACCESS_KEY
  value: $(RISK_RUSTFS_ACCESS_KEY)
- name: RISK_S3_SECRET_KEY
  value: $(RISK_RUSTFS_SECRET_KEY)
- name: RISK_S3_BUCKET
  value: aegis-risk
- name: RISK_ADMIN_URL
  value: http://risk-admin:8891
- name: TZ
  value: {{ .Values.timezone | quote }}
{{- end -}}

{{- define "aegis.musicEnv" -}}
{{ include "aegis.secretEnv" (list "AEGIS_PG_USER" "AEGIS_PG_PASSWORD" "AEGIS_NATS_USER" "AEGIS_NATS_PASSWORD"
  "AEGIS_REDIS_PASSWORD" "RISK_CLICKHOUSE_PASSWORD" "MUSIC_INTERNAL_TOKEN") }}
- name: MUSIC_PG_DSN
  value: postgres://$(AEGIS_PG_USER):$(AEGIS_PG_PASSWORD)@aegis-postgres:5432/aegis_music?sslmode=disable
- name: MUSIC_CLICKHOUSE_ADDR
  value: risk-clickhouse:9000
- name: MUSIC_CLICKHOUSE_USER
  value: aegis
- name: MUSIC_CLICKHOUSE_PASSWORD
  value: $(RISK_CLICKHOUSE_PASSWORD)
- name: MUSIC_CLICKHOUSE_DB
  value: aegis_music
- name: MUSIC_REDIS_URL
  value: redis://:$(AEGIS_REDIS_PASSWORD)@aegis-redis:6379/0
- name: MUSIC_NATS_URL
  value: nats://$(AEGIS_NATS_USER):$(AEGIS_NATS_PASSWORD)@aegis-nats:4222
- name: MUSIC_TZ
  value: {{ .Values.timezone | quote }}
- name: TZ
  value: {{ .Values.timezone | quote }}
{{- end -}}

{{- define "aegis.flinkEnv" -}}
{{ include "aegis.secretEnv" (list "AEGIS_NATS_USER" "AEGIS_NATS_PASSWORD" "RISK_INTERNAL_TOKEN") }}
- name: RISK_NATS_URL
  value: nats://$(AEGIS_NATS_USER):$(AEGIS_NATS_PASSWORD)@aegis-nats:4222
- name: RISK_ADMIN_URL
  value: http://risk-admin:8891
- name: TZ
  value: {{ .Values.timezone | quote }}
{{- end -}}

{{/* 普通 Service（虚拟 IP） */}}
{{- define "aegis.service" -}}
apiVersion: v1
kind: Service
metadata:
  name: {{ .name }}
  labels: {{- include "aegis.labels" (dict "name" .name) | nindent 4 }}
spec:
  selector: {app.kubernetes.io/name: {{ .name }}}
  ports:
  {{- range .ports }}
    - {name: {{ printf "p%v" . }}, port: {{ . }}}
  {{- end }}
{{- end -}}

{{/* 无头 Service：名字解析到 Pod 自己的 IP，就绪前也能解析（按主机名互相通告的组件用） */}}
{{- define "aegis.headless" -}}
apiVersion: v1
kind: Service
metadata:
  name: {{ .name }}
  labels: {{- include "aegis.labels" (dict "name" .name) | nindent 4 }}
spec:
  clusterIP: None
  publishNotReadyAddresses: true
  selector: {app.kubernetes.io/name: {{ .name }}}
  ports:
  {{- range .ports }}
    - {name: {{ printf "p%v" . }}, port: {{ . }}}
  {{- end }}
{{- end -}}

{{/* hostPath 数据目录 */}}
{{- define "aegis.hostDir" -}}
hostPath:
  path: {{ printf "%s/%s" .root.Values.dataDir .path }}
  type: DirectoryOrCreate
{{- end -}}
