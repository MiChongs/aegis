// Package netclass 判断一个地址属于哪类网络，以及风控在这类地址上按什么计数。
//
// 国内上网的地址分两大类，风控对它们的处理正好相反：
//
//   - 接入网（Access）：家庭宽带、手机、校园网、单位专线，即大陆地址里不是机房的部分。
//     IPv4 几乎都经过运营商级 NAT（CGNAT）或单位的 NAT：成百上千个互不相关的人共用一个公网地址，
//     同一个人几分钟后又换到另一个出口。按单个 IPv4 数「出现了多少个账号」，数到的是同一基站、同一小区、
//     同一栋楼里的陌生人。所以这类 IPv4（Shared）按「地址 + 设备」计数（Key），不按网段计数，
//     不自动封禁或拉黑地址（封一个出口等于封掉它后面的所有人），关系图里「同 IP」只当弱关联。
//     IPv6 运营商给每部手机、每户宽带一整段 /64（家宽经前缀代理分到 /56 或 /60，家里的设备通常都在第一段 /64 里），
//     后 64 位由设备自己生成、隔一阵就换。所以 IPv6 一律按所在的 /64（Line）计数；
//     接入网的 /56 里是同一地址池里的其他用户，也不按网段计数。
//   - 机房（Hosting）：云主机、IDC、CDN、VPN 与代理服务的出口。这里的地址后面通常只有一个操作者，
//     按地址、按网段计数都照常，也照常可以拉黑。各地运营商的 IDC 大多用运营商自己的地址段，
//     所以「运营商地址」不等于接入网，必须先排除机房。
//
// 数据（cidr/，随代码嵌入，用 scripts/update-network-data.sh 刷新，来源与许可见 cidr/NOTICE.md）：
//
//   - 运营商与大陆地址段：gaoyifan/china-operator-ip（MIT），按 BGP 路径把前缀归到运营商，上游每日更新
//   - 机房地址段 hosting.txt：由 netclass/gen 从 IPtoASN（PDDL）的 ASN 与机构名、ip2region（Apache-2.0 / MIT）
//     的运营商名生成，判定规则见 gen/rules.go
//   - Tor 出口 tor.txt：Tor Project 公布的出口节点列表
package netclass

import (
	"bufio"
	"bytes"
	"embed"
	"fmt"
	"net/netip"
	"strings"
	"sync"

	"go4.org/netipx"
)

// Operator 国内运营商代号（与数据文件名一致）
type Operator string

const (
	Chinanet Operator = "chinanet" // 中国电信
	CMCC     Operator = "cmcc"     // 中国移动（含原铁通）
	Unicom   Operator = "unicom"   // 中国联通
	CERNET   Operator = "cernet"   // 教育网
	CSTNET   Operator = "cstnet"   // 科技网
	DrPeng   Operator = "drpeng"   // 鹏博士（长城宽带等）
)

// KeyDeviceSep 共享出口上「地址 + 设备」计数主体里地址与设备码之间的分隔
const KeyDeviceSep = "#d:"

// 前缀长度
const (
	V4SubnetBits = 24 // IPv4 网段
	V6LineBits   = 64 // IPv6 一条线路：一部手机的数据会话、一户宽带的局域网
	V6SubnetBits = 56 // IPv6 网段：家宽前缀代理常见的长度
)

//go:embed cidr/*.txt
var cidr embed.FS

// operators 查找顺序：小运营商在前（它们的部分地址由三大运营商代为宣告，两边都会列出）
var operators = []struct {
	op    Operator
	label string
}{
	{DrPeng, "鹏博士"}, {CSTNET, "科技网"}, {CERNET, "教育网"}, {CMCC, "中国移动"}, {Unicom, "中国联通"}, {Chinanet, "中国电信"},
}

type opSet struct {
	op  Operator
	set *netipx.IPSet
}

type sets struct {
	operators []opSet
	mainland  *netipx.IPSet
	hosting   *netipx.IPSet
	tor       *netipx.IPSet
}

// load 嵌入的数据随代码一起提交、由 TestDataLoads 检查过，读不出来或有坏行说明构建产物损坏，直接终止
var load = sync.OnceValue(func() sets {
	var s sets
	for _, o := range operators {
		s.operators = append(s.operators, opSet{o.op, mustSet(string(o.op)+".txt", string(o.op)+"6.txt")})
	}
	s.mainland = mustSet("china.txt", "china6.txt")
	s.hosting = mustSet("hosting.txt")
	s.tor = mustSet("tor.txt")
	return s
})

func mustSet(files ...string) *netipx.IPSet {
	var b netipx.IPSetBuilder
	for _, name := range files {
		raw, err := cidr.ReadFile("cidr/" + name)
		if err != nil {
			panic(fmt.Sprintf("netclass: 读取 %s：%v", name, err))
		}
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for n := 1; sc.Scan(); n++ {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.Contains(line, "/") {
				b.AddPrefix(netip.MustParsePrefix(line).Masked())
			} else {
				b.Add(netip.MustParseAddr(line))
			}
		}
	}
	set, err := b.IPSet()
	if err != nil {
		panic(fmt.Sprintf("netclass: %v 建集合：%v", files, err))
	}
	return set
}

// Parse 解析地址；IPv4 映射的 IPv6 写法还原成 IPv4。解析不了的返回无效地址
func Parse(ip string) netip.Addr {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap().WithZone("")
}

// Lookup 地址所属的国内运营商（IPv4 与 IPv6）；境外地址、不在任何运营商地址段里的返回空
func Lookup(addr netip.Addr) Operator {
	addr = addr.Unmap()
	for _, s := range load().operators {
		if s.set.Contains(addr) {
			return s.op
		}
	}
	return ""
}

// Classify 同 Lookup，接受字符串；解析不了的返回空
func Classify(ip string) Operator { return Lookup(Parse(ip)) }

// Mainland 中国大陆的地址（按 BGP 宣告，港澳台不在内）
func Mainland(addr netip.Addr) bool { return load().mainland.Contains(addr.Unmap()) }

// Hosting 机房地址：云主机、IDC、CDN、VPN 与代理服务的出口（境内外都算）
func Hosting(addr netip.Addr) bool { return load().hosting.Contains(addr.Unmap()) }

// Tor Tor 出口节点
func Tor(addr netip.Addr) bool { return load().tor.Contains(addr.Unmap()) }

// Access 大陆接入网：大陆地址里不是机房的部分（家庭宽带、手机、校园网、单位专线）
func Access(addr netip.Addr) bool { return Mainland(addr) && !Hosting(addr) }

// SharedAddr 大陆接入网的 IPv4 共享出口（运营商级 NAT 或单位 NAT，多人共用一个地址）
func SharedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.Is4() && Access(addr)
}

// Shared 同 SharedAddr，接受字符串；解析不了的返回 false
func Shared(ip string) bool {
	addr := Parse(ip)
	return addr.IsValid() && SharedAddr(addr)
}

// Line 地址所在的线路：IPv4 是地址本身，IPv6 是所在的 /64。已经是网段写法或解析不了的原样返回（去掉首尾空白）
func Line(ip string) string {
	ip = strings.TrimSpace(ip)
	addr := Parse(ip)
	if !addr.IsValid() {
		return ip
	}
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, V6LineBits).Masked().String()
}

// Key 以 IP 为主体计数时的主体：IPv6 是所在的 /64；共享出口（SharedAddr）带了设备码时是「地址#d:设备码」；
// 其余是地址本身。deviceID 要先归一（占位值、UA 摘要当作没有设备码），调用方各自用 events.NormalizeDeviceID /
// devicedomain.NormalizeID。
func Key(ip, deviceID string) string {
	line := Line(ip)
	deviceID = strings.TrimSpace(deviceID)
	if line == "" || deviceID == "" || !Shared(line) {
		return line
	}
	return line + KeyDeviceSep + deviceID
}

// Subnet 以网段为主体计数时的主体：IPv4 是 /24、IPv6 是 /56；大陆接入网的地址（Access）返回空，
// 这类网段里是同一出口池、同一地址池里互不相关的用户，不按网段计数。解析不了的返回空
func Subnet(ip string) string {
	addr := Parse(ip)
	if !addr.IsValid() || Access(addr) {
		return ""
	}
	bits := V4SubnetBits
	if addr.Is6() {
		bits = V6SubnetBits
	}
	return netip.PrefixFrom(addr, bits).Masked().String()
}

// Label 运营商中文名；空代号返回空
func Label(op Operator) string {
	for _, o := range operators {
		if o.op == op {
			return o.label
		}
	}
	return ""
}

// Prefixes 各地址集合并后的前缀数（刷新数据后的自检用）：运营商代号，以及 mainland、hosting、tor
func Prefixes() map[string]int {
	s := load()
	out := map[string]int{"mainland": len(s.mainland.Prefixes()), "hosting": len(s.hosting.Prefixes()), "tor": len(s.tor.Prefixes())}
	for _, o := range s.operators {
		out[string(o.op)] = len(o.set.Prefixes())
	}
	return out
}
