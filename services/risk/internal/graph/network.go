package graph

import (
	"net/netip"
	"strings"

	"aegis/services/risk/netclass"
	"aegis/services/risk/netgeo"
)

// IP 点的网络类型（ip.net 属性，判定见 netclass）。关联判定按类型区分强弱：
//
//   - shared  大陆家宽、手机的 IPv4 共享出口：同一地址后面是整片基站或小区的陌生人，弱关系
//   - line    大陆家宽、手机的 IPv6 线路（/64，一部手机或一户宽带）：同一条线路是同一户，强关系
//   - idc     境内机房（云主机、IDC）：国内用户正常上网不会从这里出来，多个账号挤在同一个境内机房地址上
//     多半是同一个人在跑脚本，强关系，也不会因为用户多被当成共享出口
//   - proxy   境外机房、代理、VPN：国内用户翻墙用的代理节点很多人共用，弱关系
//   - tor     Tor 出口，弱关系
//   - overseas 境外家宽、手机，按用户数判断是否共享
const (
	NetShared   = "shared"
	NetLine     = "line"
	NetIDC      = "idc"
	NetProxy    = "proxy"
	NetTor      = "tor"
	NetOverseas = "overseas"
)

// keyAddr 图里 IP 点的键（IPv4 地址或 IPv6 /64）对应的地址；解析不了的返回无效地址
func keyAddr(key string) netip.Addr {
	key = strings.TrimSpace(key)
	if p, err := netip.ParsePrefix(key); err == nil {
		return p.Addr()
	}
	return netclass.Parse(key)
}

// NetKind IP 点的网络类型；解析不了的返回空
func NetKind(key string) string {
	addr := keyAddr(key)
	switch {
	case !addr.IsValid():
		return ""
	case netclass.Tor(addr):
		return NetTor
	case netclass.Hosting(addr) && netclass.Mainland(addr):
		return NetIDC
	case netclass.Hosting(addr):
		return NetProxy
	case netclass.SharedAddr(addr):
		return NetShared
	case netclass.Access(addr):
		return NetLine
	}
	return NetOverseas
}

// SharedByUsers 一个 IP 被这么多（及以上）个不同用户用过，就当作共享出口（公司出口、境外运营商的 NAT……）
const SharedByUsers = 5

// IsShared IP 点是不是共享出口：大陆家宽、手机的 IPv4，或被 SharedByUsers 个以上不同用户用过。
// 境内机房不按用户数算：多个账号挤在同一个境内机房地址上正是要查的情况
func IsShared(key string, users int64) bool {
	switch NetKind(key) {
	case NetShared:
		return true
	case NetIDC:
		return false
	}
	return users >= SharedByUsers
}

// IsHosting IP 点是不是机房出口（境内机房、境外机房与代理、Tor）
func IsHosting(key string) bool {
	switch NetKind(key) {
	case NetIDC, NetProxy, NetTor:
		return true
	}
	return false
}

// setNetProps 读出 IP 点时按地址重新判定网络类型、运营商、ASN 与是否大陆，覆盖点上存的值：
// 数据随版本刷新后，控制台与关联判定看到的就是新的判定，不用等回灌改写每个点
func setNetProps(vid string, props map[string]any) {
	key := strings.TrimPrefix(vid, "ip:")
	addr := keyAddr(key)
	info := netgeo.LookupIP(key)
	props["net"] = NetKind(key)
	props["operator"] = string(netclass.Lookup(addr))
	props["mainland"] = addr.IsValid() && netclass.Mainland(addr)
	props["asn"] = info.ASN
	props["as_name"] = info.ASName
	props["hosting"] = props["hosting"] == true || IsHosting(key) // 点上存的值含外部情报的判断，取并集
	if NetKind(key) == NetIDC {
		props["shared"] = false // 境内机房不按用户数算共享出口（IsShared）
	} else if NetKind(key) == NetShared {
		props["shared"] = true
	}
}

// IPNetSets IP 点的网络属性赋值：属地与 ASN（netgeo）、网络类型、运营商、是否大陆、是否机房
// （intelHosting：外部 IP 情报说它是代理、VPN、Tor 或机房）。实时写图与回灌共用，同一个地址在图里只有一种写法
func IPNetSets(key string, intelHosting bool) []string {
	info := netgeo.LookupIP(key)
	addr := keyAddr(key)
	sets := Sets(Set("country", info.Country), Set("province", info.Province), Set("city", info.City), Set("isp", info.ISP),
		Set("as_name", info.ASName), Set("net", NetKind(key)), Set("operator", string(netclass.Lookup(addr))))
	if info.ASN > 0 {
		sets = append(sets, SetInt("asn", info.ASN))
	}
	return append(sets, SetBool("mainland", addr.IsValid() && netclass.Mainland(addr)), SetBool("hosting", intelHosting || IsHosting(key)))
}
