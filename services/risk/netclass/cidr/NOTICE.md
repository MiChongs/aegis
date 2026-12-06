# 数据来源与许可

本目录的地址段由 `scripts/update-network-data.sh` 下载或生成，随代码嵌入 `netclass`。

| 文件 | 内容 | 来源 | 许可 |
| --- | --- | --- | --- |
| `chinanet.txt` `cmcc.txt` `unicom.txt` `cernet.txt` `cstnet.txt` `drpeng.txt` 及各自的 `*6.txt` | 各运营商的 IPv4 / IPv6 地址段 | [gaoyifan/china-operator-ip](https://github.com/gaoyifan/china-operator-ip)（按 BGP 路径归类，每日更新） | MIT，全文见 `LICENSE-china-operator-ip` |
| `china.txt` `china6.txt` | 中国大陆宣告的全部地址段 | 同上 | 同上 |
| `hosting.txt` | 机房地址段（云主机、IDC、CDN、VPN 与代理服务） | `services/risk/netclass/gen` 由 [IPtoASN](https://iptoasn.com)（ASN 与机构名）与 [ip2region](https://github.com/lionsoul2014/ip2region)（运营商名）生成 | IPtoASN：Open Data Commons PDDL 1.0（公有领域）；ip2region：Apache-2.0 或 MIT，全文见 `services/risk/netgeo/db/LICENSE-ip2region.md` |
| `tor.txt` | Tor 出口节点 | [Tor Project](https://check.torproject.org/torbulkexitlist) | 公开数据 |
