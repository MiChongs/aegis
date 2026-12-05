#!/usr/bin/env bash
# 刷新 services/risk/netclass/cidr 里的国内运营商 IPv4 地址段。
#
# 数据来自 gaoyifan/china-operator-ip（MIT，https://github.com/gaoyifan/china-operator-ip ），上游每日按 BGP 更新。
# 默认从作者的国内镜像下载；CHINA_OPERATOR_IP_BASE 可改成 https://gaoyifan.github.io/china-operator-ip
# 或 https://cdn.jsdelivr.net/gh/gaoyifan/china-operator-ip@ip-lists。
# 任何一个文件下载失败或内容不是 IPv4 网段列表就终止，不改动已有数据。刷新后跑 netclass 的单测自检。
set -euo pipefail

base="${CHINA_OPERATOR_IP_BASE:-https://china-operator-ip.yfgao.com}"
root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$root/services/risk/netclass/cidr"
operators=(chinanet cmcc unicom cernet cstnet drpeng)

tmp="$dir/.download"
rm -rf "$tmp"
mkdir -p "$tmp"
trap 'rm -rf "$tmp"' EXIT

for op in "${operators[@]}"; do
  curl -fsSL --retry 3 --max-time 120 "$base/$op.txt" | tr -d '\r' > "$tmp/$op.txt"
  if ! grep -Eq '^[0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,2}$' "$tmp/$op.txt"; then
    echo "$op.txt 没有任何 IPv4 网段" >&2
    exit 1
  fi
  if grep -Evq '^([0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,2})?$' "$tmp/$op.txt"; then
    echo "$op.txt 里有不是 IPv4 网段的行" >&2
    exit 1
  fi
done

for op in "${operators[@]}"; do
  mv "$tmp/$op.txt" "$dir/$op.txt"
  echo "$op: $(grep -c . "$dir/$op.txt") 个网段"
done

cd "$root"
go test ./services/risk/netclass/
