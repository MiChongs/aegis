#!/usr/bin/env bash
# 把第三方镜像经境内镜像加速拉下来，推进节点本机的私有仓库（127.0.0.1:5000），版本与 chart values.yaml 一致。
# 在节点上以 root 执行；可重复执行（已在私有仓库里的跳过）。出错就地终止。
set -euo pipefail

# Docker Hub 镜像的来源前缀。默认华为云 SWR 的 Docker Hub 同步仓库（2026-12 湖北节点实测几十 MB/s），
# 它没有同步的镜像（如 risingwavelabs/risingwave）改用 DOCKER_MIRROR=docker.1panel.live 再执行一次
DOCKER_MIRROR="${DOCKER_MIRROR:-swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io}"
REGISTRY="${REGISTRY:-127.0.0.1:5000}"

# 源（Docker Hub 上的写短名，其他仓库写全名） → 私有仓库里的路径
IMAGES=(
  "bryanlin16899/postgres-vector-postgis:17.4"
  "redis/redis-stack-server:7.4.0-v6"
  "library/nats:2-linux"
  "temporalio/auto-setup:1.29.7"
  "temporalio/ui:2.57.0"
  "rustfs/rustfs:1.0.6"
  "quay.io/coreos/etcd:v3.7.3"
  "library/redis:8.10.3-alpine"
  "milvusdb/milvus:v3.0.5"
  "vesoft/nebula-metad:v3.8.0"
  "vesoft/nebula-storaged:v3.8.0"
  "vesoft/nebula-graphd:v3.8.0"
  "clickhouse/clickhouse-server:26.8"
  "risingwavelabs/risingwave:v3.1.1"
  "library/postgres:18"
)

for src in "${IMAGES[@]}"; do
  case "$src" in
    quay.io/*) pull="$src"; dest="${src#quay.io/}" ;;
    *) pull="$DOCKER_MIRROR/$src"; dest="$src" ;;
  esac
  repo="${dest%:*}"; tag="${dest##*:}"
  if curl -sf "http://$REGISTRY/v2/$repo/manifests/$tag" -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json' > /dev/null; then
    echo "✓ $dest（已有）"; continue
  fi
  echo "▶ $pull"
  docker pull -q "$pull"
  docker tag "$pull" "$REGISTRY/$dest"
  docker push -q "$REGISTRY/$dest"
  docker rmi -f "$pull" > /dev/null
  echo "✓ $dest"
done
