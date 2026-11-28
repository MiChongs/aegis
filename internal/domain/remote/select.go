package remote

import (
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ── 节点选择（protocol.md 第 7 节）──
//
// 只选 45 秒内有心跳、未停用、负载未满（kbpsIn+kbpsOut < capacityKbps×0.9）的节点；
// 按控制端请求 IP 与被控端最近在线 IP 的地区就近，同地区按剩余容量。
// 节点没报容量（0）时按 1 Gbit/s 估算剩余，免得一台没配容量的节点永远选不上。

// NodeCandidate 参与选择的一个节点。
type NodeCandidate struct {
	NodeID          string
	Kind            string
	Region          string
	Enabled         bool
	LastHeartbeatAt *time.Time
	CapacityKbps    int64
	LoadKbps        int64
	Sessions        int
}

// Fresh 节点此刻能不能分配新会话（只看心跳与启停）。
func (n NodeCandidate) Fresh(now time.Time) bool {
	return n.Enabled && n.LastHeartbeatAt != nil && now.Sub(*n.LastHeartbeatAt) <= NodeFreshFor
}

// Available 能不能再分一个中继会话：新鲜且负载未满。
func (n NodeCandidate) Available(now time.Time) bool {
	if !n.Fresh(now) {
		return false
	}
	if n.CapacityKbps > 0 && float64(n.LoadKbps) >= float64(n.CapacityKbps)*0.9 {
		return false
	}
	return true
}

func (n NodeCandidate) remaining() int64 {
	capacity := n.CapacityKbps
	if capacity <= 0 {
		capacity = defaultAssumedCapacityKb
	}
	return capacity - n.LoadKbps
}

// RegionMatch 节点地区与客户端地区是否一致：相等，或一方是另一方的上级（cn 与 cn-sh）。
func RegionMatch(node, client string) bool {
	node, client = strings.ToLower(strings.TrimSpace(node)), strings.ToLower(strings.TrimSpace(client))
	if node == "" || client == "" {
		return false
	}
	return node == client || strings.HasPrefix(node, client+"-") || strings.HasPrefix(client, node+"-")
}

// RankNodes 把可用的节点按就近、剩余容量、会话数、编号排好（第一个就是选中的）。
// requireCapacity 为真时只留负载未满的（中继）；会合节点只看新鲜。
func RankNodes(nodes []NodeCandidate, controllerRegion, targetRegion string, now time.Time, requireCapacity bool) []NodeCandidate {
	out := make([]NodeCandidate, 0, len(nodes))
	for _, n := range nodes {
		if requireCapacity && !n.Available(now) || !requireCapacity && !n.Fresh(now) {
			continue
		}
		out = append(out, n)
	}
	score := func(n NodeCandidate) int {
		s := 0
		if RegionMatch(n.Region, controllerRegion) {
			s++
		}
		if RegionMatch(n.Region, targetRegion) {
			s++
		}
		return s
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := score(out[i]), score(out[j])
		if si != sj {
			return si > sj
		}
		if requireCapacity {
			if ri, rj := out[i].remaining(), out[j].remaining(); ri != rj {
				return ri > rj
			}
			if out[i].Sessions != out[j].Sessions {
				return out[i].Sessions < out[j].Sessions
			}
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

// RegionFromLocation GeoIP 结果 → 地区键（小写 ISO 国家码；港澳台单列）。认不出时为空（不参与就近）。
func RegionFromLocation(countryCode, country, region string) string {
	cc := strings.ToLower(strings.TrimSpace(countryCode))
	special := func(text string) string {
		switch {
		case strings.Contains(text, "香港"):
			return "hk"
		case strings.Contains(text, "澳门"):
			return "mo"
		case strings.Contains(text, "台湾"):
			return "tw"
		}
		return ""
	}
	if s := special(region); s != "" && (cc == "" || cc == "cn") {
		return s
	}
	if s := special(country); s != "" {
		return s
	}
	if len(cc) == 2 {
		return cc
	}
	if strings.Contains(country, "中国") {
		return "cn"
	}
	return ""
}

// HostPort 拆 "host:port"（IPv6 写成 [::1]:21116）；没有端口时 port 为 0。
func HostPort(addr string) (string, int) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", 0
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return strings.Trim(addr, "[]"), 0
	}
	port, _ := strconv.Atoi(portText)
	return host, port
}

// ── 号码连接的目标设备（protocol.md 4.1 numberTarget、4.3）──

// OwnedDevice 同一账号下的一台设备（选号码目标、接任用）。
type OwnedDevice struct {
	ID           int64
	Enabled      bool
	NumberTarget bool
	Online       bool
	LastSeenAt   *time.Time
}

// NumberTargetFor 用号码连接时连哪台：标了号码目标的那台；没有时若恰好一台开启被远控就用它。
func NumberTargetFor(devices []OwnedDevice) (int64, bool) {
	enabled := int64(0)
	count := 0
	for _, d := range devices {
		if d.NumberTarget {
			return d.ID, true
		}
		if d.Enabled {
			enabled = d.ID
			count++
		}
	}
	if count == 1 {
		return enabled, true
	}
	return 0, false
}

// Successor 号码目标解绑、删除或关掉被远控时，同账号里接任的那台：开启被远控的设备里在线的优先，
// 其次最近在线的；都没有时为 0（空着）。
func Successor(devices []OwnedDevice, leavingID int64) int64 {
	var best *OwnedDevice
	better := func(a, b OwnedDevice) bool {
		if a.Online != b.Online {
			return a.Online
		}
		switch {
		case a.LastSeenAt != nil && b.LastSeenAt == nil:
			return true
		case a.LastSeenAt == nil && b.LastSeenAt != nil:
			return false
		case a.LastSeenAt != nil && b.LastSeenAt != nil && !a.LastSeenAt.Equal(*b.LastSeenAt):
			return a.LastSeenAt.After(*b.LastSeenAt)
		}
		return a.ID > b.ID
	}
	for i := range devices {
		d := devices[i]
		if d.ID == leavingID || !d.Enabled {
			continue
		}
		if best == nil || better(d, *best) {
			best = &devices[i]
		}
	}
	if best == nil {
		return 0
	}
	return best.ID
}
