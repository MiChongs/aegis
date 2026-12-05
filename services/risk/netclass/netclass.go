// Package netclass 判断一个 IPv4 地址是不是国内运营商（含教育网、科技网）的出口，以及风控在这类地址上按什么计数。
//
// 国内移动网络与大部分家庭宽带的 IPv4 都经过运营商级 NAT（CGNAT）：成百上千个互不相关的用户共用同一个公网地址，
// 同一个用户几分钟后又会换到另一个出口地址。按单个 IPv4 数「出现了多少个账号」「注册了多少个」，
// 在这类地址上数到的是同一基站、同一小区里的陌生人。因此风控各处对这类地址（共享出口）：
//
//   - 按「地址 + 设备」计数（Key）：带了设备码的请求各算各的，不同的人不会凑到同一个计数里；
//     没带设备码时退回按地址计数，没有别的线索区分人
//   - 不按网段计数，不自动封禁或拉黑地址（封一个出口等于封掉它后面的所有人）
//   - 关系图里「同 IP」只当弱关联
//
// IPv6 运营商给每户一整段 /64，本来就能区分到户，不在此列。
//
// 地址段来自 gaoyifan/china-operator-ip（MIT 许可，版权与许可全文见 cidr/LICENSE，
// https://github.com/gaoyifan/china-operator-ip ）：按 BGP 宣告把前缀归到运营商，上游每日更新。
// 数据随代码嵌入，用 scripts/update-china-operator-ip.sh 刷新。
package netclass

import (
	"bufio"
	"bytes"
	"embed"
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

var load = sync.OnceValue(func() []opSet {
	out := make([]opSet, 0, len(operators))
	for _, o := range operators {
		raw, err := cidr.ReadFile("cidr/" + string(o.op) + ".txt")
		if err != nil {
			continue
		}
		var b netipx.IPSetBuilder
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if p, err := netip.ParsePrefix(line); err == nil && p.Addr().Is4() {
				b.AddPrefix(p.Masked())
			}
		}
		if set, err := b.IPSet(); err == nil {
			out = append(out, opSet{o.op, set})
		}
	}
	return out
})

// Lookup 地址所属的国内运营商；IPv6、境外地址与不在任何运营商地址段里的返回空
func Lookup(addr netip.Addr) Operator {
	addr = addr.Unmap()
	if !addr.Is4() {
		return ""
	}
	for _, s := range load() {
		if s.set.Contains(addr) {
			return s.op
		}
	}
	return ""
}

// Classify 同 Lookup，接受字符串；解析不了的返回空
func Classify(ip string) Operator {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	return Lookup(addr)
}

// Shared 是不是国内运营商的 IPv4 共享出口
func Shared(ip string) bool { return Classify(ip) != "" }

// Key 地址在计数里的主体：共享出口且带了设备码时是「地址#d:设备码」，否则就是地址本身。
// deviceID 要先归一（占位值、UA 摘要当作没有设备码），调用方各自用 events.NormalizeDeviceID / devicedomain.NormalizeID。
func Key(ip, deviceID string) string {
	ip = strings.TrimSpace(ip)
	deviceID = strings.TrimSpace(deviceID)
	if ip == "" || deviceID == "" || !Shared(ip) {
		return ip
	}
	return ip + KeyDeviceSep + deviceID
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

// Prefixes 各运营商合并后的地址段数（刷新数据后的自检用）
func Prefixes() map[Operator]int {
	out := map[Operator]int{}
	for _, s := range load() {
		out[s.op] = len(s.set.Prefixes())
	}
	return out
}
