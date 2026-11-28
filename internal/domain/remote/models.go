package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Device 一台登记过的被控设备（remote_devices 一行）。
type Device struct {
	ID       int64  `json:"-"`
	AppID    int64  `json:"appid"`
	DeviceID string `json:"deviceId"`
	RemoteID string `json:"remoteId"`
	// OwnerUserID 主人（应用内主键，不出服务端；对外换成 public_id）。
	OwnerUserID  *int64 `json:"-"`
	NumberTarget bool   `json:"numberTarget"`
	Name         string `json:"name"`
	// NameCustom 用户在「我的设备」里改过名：之后登记不再用客户端上报的名字覆盖。
	NameCustom    bool           `json:"nameCustom"`
	Platform      string         `json:"platform"`
	OS            string         `json:"os"`
	OSVersion     string         `json:"osVersion"`
	AppVersion    string         `json:"appVersion"`
	EngineVersion string         `json:"engineVersion"`
	PK            string         `json:"-"`
	PKHash        string         `json:"pkHash"`
	PKChangedAt   *time.Time     `json:"pkChangedAt,omitempty"`
	Capabilities  map[string]any `json:"capabilities"`
	Settings      DeviceSettings `json:"settings"`
	RegisteredIP  string         `json:"registeredIp"`
	RegisteredAt  time.Time      `json:"registeredAt"`
	LastRegister  time.Time      `json:"lastRegisterAt"`
	Presence      bool           `json:"-"`
	PresenceNode  string         `json:"presenceNode"`
	PresenceAt    *time.Time     `json:"presenceAt,omitempty"`
	LastIP        string         `json:"lastIp"`
	NATType       string         `json:"natType"`
	LastSeenAt    *time.Time     `json:"lastSeenAt,omitempty"`
	NodeBeatAt    *time.Time     `json:"-"`
	BannedUntil   *time.Time     `json:"bannedUntil,omitempty"`
	BanReason     string         `json:"banReason,omitempty"`
	BannedBy      string         `json:"bannedBy,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// Online 设备此刻在线：最近一次在线上报是在线，并且报告它的会合节点 90 秒内有心跳。
func (d Device) Online(now time.Time) bool {
	return d.Presence && d.NodeBeatAt != nil && now.Sub(*d.NodeBeatAt) <= PresenceFreshFor
}

// Banned 设备码此刻是否被封禁。
func (d Device) Banned(now time.Time) bool { return d.BannedUntil != nil && d.BannedUntil.After(now) }

// Owned 是否有主人。
func (d Device) Owned() bool { return d.OwnerUserID != nil && *d.OwnerUserID > 0 }

// OwnedBy 主人是不是这个用户。
func (d Device) OwnedBy(userID int64) bool { return d.Owned() && *d.OwnerUserID == userID }

// NodePublic 节点对外地址（心跳 public）。
type NodePublic struct {
	TCP     string `json:"tcp,omitempty"`
	WS      string `json:"ws,omitempty"`
	TURNUDP string `json:"turnUdp,omitempty"`
	TURNTCP string `json:"turnTcp,omitempty"`
	TURNTLS string `json:"turnTls,omitempty"`
}

// NodeLoad 节点负载（心跳 load）。
type NodeLoad struct {
	Sessions int     `json:"sessions"`
	KbpsIn   int64   `json:"kbpsIn"`
	KbpsOut  int64   `json:"kbpsOut"`
	CPU      float64 `json:"cpu"`
	Online   int     `json:"online"`
}

// Node 会合服务或中继节点（remote_nodes 一行）。节点归属登记它的应用，只承载这个应用的会话。
type Node struct {
	ID              int64      `json:"-"`
	AppID           int64      `json:"appid"`
	NodeID          string     `json:"nodeId"`
	Kind            string     `json:"kind"`
	Name            string     `json:"name"`
	Region          string     `json:"region"`
	ReportedRegion  string     `json:"reportedRegion"`
	Enabled         bool       `json:"enabled"`
	Note            string     `json:"note"`
	KeyCipher       string     `json:"-"`
	KeyRotatedAt    *time.Time `json:"keyRotatedAt,omitempty"`
	Version         string     `json:"version"`
	Public          NodePublic `json:"public"`
	ServerKey       string     `json:"serverKey"`
	CapacityKbps    int64      `json:"capacityKbps"`
	Load            NodeLoad   `json:"load"`
	StartedAt       *time.Time `json:"startedAt,omitempty"`
	LastHeartbeatAt *time.Time `json:"lastHeartbeatAt,omitempty"`
	LastIP          string     `json:"lastIp"`
	CreatedBy       string     `json:"createdBy"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// EffectiveRegion 控制台填的地区优先（管理员纠正部署时写错的环境变量不必重新部署），其次节点上报的。
func (n Node) EffectiveRegion() string {
	if r := strings.TrimSpace(n.Region); r != "" {
		return strings.ToLower(r)
	}
	return strings.ToLower(strings.TrimSpace(n.ReportedRegion))
}

// Candidate 参与选择的视图。
func (n Node) Candidate() NodeCandidate {
	return NodeCandidate{NodeID: n.NodeID, Kind: n.Kind, Region: n.EffectiveRegion(), Enabled: n.Enabled,
		LastHeartbeatAt: n.LastHeartbeatAt, CapacityKbps: n.CapacityKbps, LoadKbps: n.Load.KbpsIn + n.Load.KbpsOut,
		Sessions: n.Load.Sessions}
}

// Online 45 秒内有心跳且未停用。
func (n Node) Online(now time.Time) bool { return n.Candidate().Fresh(now) }

// Report 一方的会话报告（4.4）。
type Report struct {
	Path         string     `json:"path,omitempty"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
	EndedAt      *time.Time `json:"endedAt,omitempty"`
	EndReason    string     `json:"endReason,omitempty"`
	AuthFailures int        `json:"authFailures"`
	BytesIn      int64      `json:"bytesIn"`
	BytesOut     int64      `json:"bytesOut"`
	AvgRTTMs     int        `json:"avgRttMs"`
	Codec        string     `json:"codec,omitempty"`
	ReportedAt   time.Time  `json:"reportedAt"`
}

// Session 一次连接（remote_sessions 一行）。
type Session struct {
	ID                 int64      `json:"-"`
	AppID              int64      `json:"appid"`
	SID                string     `json:"sid"`
	ControllerUserID   *int64     `json:"-"`
	ControllerDeviceID string     `json:"controllerDeviceId"`
	ControllerRemoteID string     `json:"controllerRemoteId"`
	TargetDevicePK     *int64     `json:"-"`
	TargetDeviceID     string     `json:"targetDeviceId"`
	TargetRemoteID     string     `json:"targetRemoteId"`
	TargetOwnerUserID  *int64     `json:"-"`
	TargetBy           string     `json:"targetBy"`
	TargetName         string     `json:"targetName"`
	SameAccount        bool       `json:"sameAccount"`
	Passwordless       bool       `json:"passwordless"`
	Route              string     `json:"route"`
	Kind               string     `json:"kind"`
	Permissions        []string   `json:"permissions"`
	RelayNode          string     `json:"relayNode"`
	RelayKbps          int64      `json:"relayKbps"`
	ControllerIP       string     `json:"controllerIp"`
	ControllerLocation string     `json:"controllerLocation"`
	TargetIP           string     `json:"targetIp"`
	TargetLocation     string     `json:"targetLocation"`
	State              string     `json:"state"`
	TicketExpiresAt    time.Time  `json:"ticketExpiresAt"`
	StartedAt          *time.Time `json:"startedAt,omitempty"`
	EndedAt            *time.Time `json:"endedAt,omitempty"`
	EndedBy            string     `json:"endedBy"`
	EndReason          string     `json:"endReason"`
	Path               string     `json:"path"`
	AuthFailures       int        `json:"authFailures"`
	PunchCount         int        `json:"punchCount"`
	LastPunchResult    string     `json:"lastPunchResult"`
	NATController      string     `json:"natController"`
	NATTarget          string     `json:"natTarget"`
	RelayUsedNode      string     `json:"relayUsedNode"`
	RelayVia           string     `json:"relayVia"`
	RelayPairsOpen     int        `json:"relayPairsOpen"`
	RelayBytesUp       int64      `json:"relayBytesUp"`
	RelayBytesDown     int64      `json:"relayBytesDown"`
	// RelayPairs 每条中继连接 / TURN 分配（按 uuid）的状态与字节。
	RelayPairs       map[string]RelayPair `json:"relayPairs"`
	LastRelayAt      *time.Time           `json:"lastRelayAt,omitempty"`
	LastEventAt      *time.Time           `json:"lastEventAt,omitempty"`
	ControllerReport *Report              `json:"controllerReport,omitempty"`
	TargetReport     *Report              `json:"targetReport,omitempty"`
	AbuseTicketNo    string               `json:"abuseTicketNo,omitempty"`
	AbuseReportedAt  *time.Time           `json:"abuseReportedAt,omitempty"`
	CreatedAt        time.Time            `json:"createdAt"`
}

// Clock 推断收尾用的状态。
func (s Session) Clock() SessionClock {
	return SessionClock{State: s.State, CreatedAt: s.CreatedAt, TicketExpiresAt: s.TicketExpiresAt, StartedAt: s.StartedAt,
		LastEventAt: s.LastEventAt, LastRelayAt: s.LastRelayAt, RelayPairsOpen: s.RelayPairsOpen, LastPunchResult: s.LastPunchResult}
}

// RelayPair 一条中继连接或 TURN 分配（节点事件按 uuid 区分）。
//
// 节点的口径：relay.usage 报这条连接自上次以来的增量，连接关闭前补一条剩余增量；relay.close 报这条连接的累计总量。
// 两边本该相等，这里各记一份、取较大的那个，任何一条事件晚到或丢失都不会让流量算多或算少一截。
type RelayPair struct {
	Via       string     `json:"via"`
	Open      bool       `json:"open"`
	UsageUp   int64      `json:"usageUp"`
	UsageDown int64      `json:"usageDown"`
	TotalUp   int64      `json:"totalUp"`
	TotalDown int64      `json:"totalDown"`
	OpenedAt  *time.Time `json:"openedAt,omitempty"`
	ClosedAt  *time.Time `json:"closedAt,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// Bytes 这条连接的上行（控制端 → 被控端）与下行字节。
func (p RelayPair) Bytes() (int64, int64) {
	return max(p.UsageUp, p.TotalUp), max(p.UsageDown, p.TotalDown)
}

// ApplyRelayEvent 把一条 relay.open / relay.usage / relay.close 记进连接表（uuid 为空时记在 "-" 名下）。
func ApplyRelayEvent(pairs map[string]RelayPair, ev NodeEvent, at time.Time) map[string]RelayPair {
	if pairs == nil {
		pairs = map[string]RelayPair{}
	}
	key := ev.UUID
	if key == "" {
		key = "-"
	}
	pair := pairs[key]
	if ev.Via != "" {
		pair.Via = ev.Via
	}
	switch ev.Type {
	case EventRelayOpen:
		pair.Open = pair.ClosedAt == nil
		if pair.OpenedAt == nil {
			pair.OpenedAt = &at
		}
	case EventRelayUsage:
		pair.UsageUp += max(ev.BytesUp, 0)
		pair.UsageDown += max(ev.BytesDown, 0)
		if pair.OpenedAt == nil {
			pair.OpenedAt = &at
			pair.Open = pair.ClosedAt == nil
		}
	case EventRelayClose:
		pair.Open = false
		pair.TotalUp, pair.TotalDown = max(pair.TotalUp, ev.BytesUp), max(pair.TotalDown, ev.BytesDown)
		pair.ClosedAt = &at
		pair.Reason = ev.Reason
	}
	pairs[key] = pair
	return pairs
}

// RelaySummary 连接表的汇总：总字节与还开着的连接数。
func RelaySummary(pairs map[string]RelayPair) (up, down int64, open int) {
	for _, p := range pairs {
		u, d := p.Bytes()
		up, down = up+u, down+d
		if p.Open {
			open++
		}
	}
	return up, down, open
}

// RelayTotals 会话的中继流量（各条连接之和）。
func (s Session) RelayTotals() (up, down int64) { return s.RelayBytesUp, s.RelayBytesDown }

// Duration 会话时长（没开始为 0，没结束算到 now）。
func (s Session) Duration(now time.Time) time.Duration {
	if s.StartedAt == nil {
		return 0
	}
	end := now
	if s.EndedAt != nil {
		end = *s.EndedAt
	}
	if end.Before(*s.StartedAt) {
		return 0
	}
	return end.Sub(*s.StartedAt)
}

// Block 举报后的临时禁令：这个控制者在期限内不能再连这台设备。
type Block struct {
	ID               int64     `json:"id"`
	AppID            int64     `json:"appid"`
	ControllerUserID int64     `json:"controllerUserId"`
	TargetDevicePK   int64     `json:"-"`
	TargetRemoteID   string    `json:"targetRemoteId"`
	SID              string    `json:"sid"`
	Reason           string    `json:"reason"`
	Detail           string    `json:"detail"`
	TicketNo         string    `json:"ticketNo"`
	CreatedBy        string    `json:"createdBy"`
	ExpiresAt        time.Time `json:"expiresAt"`
	CreatedAt        time.Time `json:"createdAt"`
}

// 节点命令。
const (
	CommandKill  = "kill"
	CommandBlock = "block"
)

// Command 经心跳回复下发给节点的命令。
type Command struct {
	ID            string     `json:"id"`
	NodePK        int64      `json:"-"`
	NodeID        string     `json:"nodeId"`
	Type          string     `json:"type"`
	SID           string     `json:"sid,omitempty"`
	RemoteID      string     `json:"rid,omitempty"`
	Until         *time.Time `json:"until,omitempty"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	DeliveredAt   *time.Time `json:"deliveredAt,omitempty"`
	DeliveryCount int        `json:"deliveryCount"`
	DoneAt        *time.Time `json:"doneAt,omitempty"`
	// DoneOK 节点执行的结果（false = 不认识的命令或缺目标）；没回结果时为空。
	DoneOK    *bool     `json:"doneOk,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// Wire 心跳回复里的形状。
func (c Command) Wire() map[string]any {
	out := map[string]any{"id": c.ID, "type": c.Type}
	if c.SID != "" {
		out["sid"] = c.SID
	}
	if c.RemoteID != "" {
		out["rid"] = c.RemoteID
	}
	if c.Until != nil {
		out["until"] = c.Until.UnixMilli()
	}
	return out
}

// 节点事件类型（5.2）。
const (
	EventPresence    = "presence"
	EventPunch       = "punch"
	EventRelayOpen   = "relay.open"
	EventRelayClose  = "relay.close"
	EventRelayUsage  = "relay.usage"
	EventCommandDone = "command.done"
)

// NodeEvent 节点上报的一条事件（字段按类型取用，不认识的字段忽略）。
type NodeEvent struct {
	Type          string `json:"type"`
	RID           string `json:"rid"`
	Online        *bool  `json:"online"`
	IP            string `json:"ip"`
	NAT           string `json:"nat"`
	Version       string `json:"version"`
	SID           string `json:"sid"`
	Result        string `json:"result"`
	NATController string `json:"natController"`
	NATTarget     string `json:"natTarget"`
	UUID          string `json:"uuid"`
	Via           string `json:"via"`
	Kbps          int64  `json:"kbps"`
	BytesUp       int64  `json:"bytesUp"`
	BytesDown     int64  `json:"bytesDown"`
	DurationMs    int64  `json:"durationMs"`
	Reason        string `json:"reason"`
	ID            string `json:"id"`
	// OK command.done 的执行结果。
	OK *bool `json:"ok"`
	At int64 `json:"at"`
}

// Key 去重键：协议约定按（类型、sid、uuid、at）去重；presence 没有 sid / uuid，再带上 rid，
// command.done 没有 at，再带上 id —— 都是同一条事件重发时不变、不同事件之间不撞的字段。
func (e NodeEvent) Key() string {
	sum := sha256.Sum256([]byte(e.Type + "\x00" + e.SID + "\x00" + e.UUID + "\x00" + e.RID + "\x00" + e.ID + "\x00" +
		strconv.FormatInt(e.At, 10)))
	return hex.EncodeToString(sum[:])
}

// AtTime 事件时刻（毫秒）；没有或不合理（早于 2020 年、晚于 now 一天）时用 fallback。
func (e NodeEvent) AtTime(fallback time.Time) time.Time {
	if e.At <= 1_577_836_800_000 || e.At > fallback.Add(24*time.Hour).UnixMilli() {
		return fallback
	}
	return time.UnixMilli(e.At)
}

// Heartbeat 节点心跳（5.1）。
type Heartbeat struct {
	Kind         string     `json:"kind"`
	Version      string     `json:"version"`
	Region       string     `json:"region"`
	Public       NodePublic `json:"public"`
	ServerKey    string     `json:"serverKey"`
	CapacityKbps int64      `json:"capacityKbps"`
	Load         NodeLoad   `json:"load"`
	StartedAt    int64      `json:"startedAt"`
}
