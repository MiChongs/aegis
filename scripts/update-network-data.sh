#!/usr/bin/env bash
# 刷新风控的网络数据：services/risk/netclass/cidr（运营商、大陆、机房、Tor 地址段）与 services/risk/netgeo/db（属地与 ASN）。
#
# 来源（许可见 services/risk/netclass/cidr/NOTICE.md 与 services/risk/netgeo/db/NOTICE.md）：
#   - gaoyifan/china-operator-ip（MIT）：各运营商与大陆的 IPv4、IPv6 地址段。默认从作者的国内镜像下载，
#     CHINA_OPERATOR_IP_BASE 可改成 https://gaoyifan.github.io/china-operator-ip
#   - lionsoul2014/ip2region（Apache-2.0 / MIT）：属地 xdb 与生成机房地址段用的原始数据。IP2REGION_BASE 可改成镜像
#   - IPtoASN（PDDL）：地址段到 ASN 与机构名。IPTOASN_URL 可改
#   - Tor Project：出口节点列表。TOR_EXIT_URL 可改
#   - GeoNames（CC BY 4.0）：城市与行政区坐标，生成 netgeo/db/coords.tsv.gz（属地的代表坐标）。GEONAMES_BASE 可改成镜像
#
# 全部下载到临时目录、校验通过、机房地址段生成成功以后才替换仓库里的文件；任何一步失败就终止，不改动已有数据。
# 最后跑 netclass、netgeo、gen 的单测自检。
set -euo pipefail

operator_base="${CHINA_OPERATOR_IP_BASE:-https://china-operator-ip.yfgao.com}"
ip2region_base="${IP2REGION_BASE:-https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data}"
iptoasn_url="${IPTOASN_URL:-https://iptoasn.com/data/ip2asn-combined.tsv.gz}"
tor_url="${TOR_EXIT_URL:-https://check.torproject.org/torbulkexitlist}"
geonames_base="${GEONAMES_BASE:-https://download.geonames.org/export/dump}"

root="$(cd "$(dirname "$0")/.." && pwd)"
cidr="$root/services/risk/netclass/cidr"
db="$root/services/risk/netgeo/db"
tmp="$(mktemp -d)"
mkdir -p "$tmp/cidr" "$tmp/db" "$db"
trap 'rm -rf "$tmp"' EXIT

fetch() { curl -fsSL --retry 3 --max-time 600 "$1" -o "$2"; }

lists=(chinanet cmcc unicom cernet cstnet drpeng china)
for name in "${lists[@]}"; do
  for suffix in "" 6; do
    fetch "$operator_base/$name$suffix.txt" "$tmp/cidr/$name$suffix.raw"
    tr -d '\r' < "$tmp/cidr/$name$suffix.raw" > "$tmp/cidr/$name$suffix.txt"
    rm "$tmp/cidr/$name$suffix.raw"
    # 小运营商可能没有 IPv6 宣告（鹏博士的 IPv6 列表本来就是空的），IPv4 列表与大陆 IPv6 列表不能空
    if [ ! -s "$tmp/cidr/$name$suffix.txt" ] && { [ -z "$suffix" ] || [ "$name" = china ]; }; then
      echo "$name$suffix.txt 是空的" >&2
      exit 1
    fi
  done
done
if grep -Evq '^([0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,2})?$' "$tmp"/cidr/{chinanet,cmcc,unicom,cernet,cstnet,drpeng,china}.txt; then
  echo "IPv4 列表里有不是 IPv4 网段的行" >&2
  exit 1
fi
if grep -Evq '^([0-9a-f:]+/[0-9]{1,3})?$' "$tmp"/cidr/*6.txt; then
  echo "IPv6 列表里有不是 IPv6 网段的行" >&2
  exit 1
fi

fetch "$tor_url" "$tmp/cidr/tor.raw"
{ echo "# Tor 出口节点（$tor_url）"; tr -d '\r' < "$tmp/cidr/tor.raw" | sed '/^$/d'; } > "$tmp/cidr/tor.txt"
rm "$tmp/cidr/tor.raw"
if grep -v '^#' "$tmp/cidr/tor.txt" | grep -Evq '^([0-9]{1,3}(\.[0-9]{1,3}){3}|[0-9a-fA-F:]+)$'; then
  echo "Tor 出口列表里有不是地址的行" >&2
  exit 1
fi

fetch "$iptoasn_url" "$tmp/db/ip2asn-combined.tsv.gz"
gzip -t "$tmp/db/ip2asn-combined.tsv.gz"
for v in 4 6; do
  fetch "$ip2region_base/ip2region_v$v.xdb" "$tmp/db/ip2region_v$v.xdb"
  fetch "$ip2region_base/ipv${v}_source.txt" "$tmp/ipv${v}_source.txt"
done
for f in cities1000.zip CN.zip admin1CodesASCII.txt countryInfo.txt; do
  fetch "$geonames_base/$f" "$tmp/$f"
done

cd "$root"
go run ./services/risk/netclass/gen -asn "$tmp/db/ip2asn-combined.tsv.gz" \
  -region4 "$tmp/ipv4_source.txt" -region6 "$tmp/ipv6_source.txt" -out "$tmp/cidr/hosting.txt"
go run ./services/risk/netgeo/gen -region4 "$tmp/ipv4_source.txt" -region6 "$tmp/ipv6_source.txt" \
  -cities "$tmp/cities1000.zip" -divisions "$tmp/CN.zip" -admin1 "$tmp/admin1CodesASCII.txt" \
  -countries "$tmp/countryInfo.txt" -out "$tmp/db/coords.tsv.gz"

for f in "$tmp"/cidr/*.txt; do
  mv "$f" "$cidr/$(basename "$f")"
done
for f in "$tmp"/db/*; do
  mv "$f" "$db/$(basename "$f")"
done
for f in "$cidr"/*.txt; do
  echo "$(basename "$f"): $(grep -vc '^#' "$f") 行"
done

go test ./services/risk/netclass/... ./services/risk/netgeo/
