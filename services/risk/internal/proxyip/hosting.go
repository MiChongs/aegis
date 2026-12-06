package proxyip

import (
	"net/netip"
	"strings"

	"aegis/services/risk/netclass"
)

// SharedUsers 一个 IP 被这么多（及以上）个不同用户用过，就当作共享出口（公司出口、境外运营商的 NAT……）
const SharedUsers = 5

// IsShared 共享出口：大陆接入网的 IPv4（运营商级 NAT，一看地址就知道，见 netclass），
// 或者被 SharedUsers 个以上不同用户用过。ip 是关系图里 IP 点的键（IPv6 是 /64 网段，按到户的线路算，不会是共享出口）
func IsShared(ip string, users int64) bool {
	return users >= SharedUsers || netclass.Shared(ip)
}

// IsHosting 机房出口：云主机、IDC、CDN、VPN 与代理服务（netclass.Hosting），或 Tor 出口。
// ip 是关系图里 IP 点的键（IPv6 是 /64 网段，按网段的首地址判断）
func IsHosting(ip string) bool {
	ip = strings.TrimSpace(ip)
	var addr netip.Addr
	if p, err := netip.ParsePrefix(ip); err == nil {
		addr = p.Addr()
	} else if a, err := netip.ParseAddr(ip); err == nil {
		addr = a
	} else {
		return false
	}
	return netclass.Hosting(addr) || netclass.Tor(addr)
}
