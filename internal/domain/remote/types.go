// Package remote 远程控制的领域类型与纯函数（docs/remote-control.md）。
//
// 电脑版（Windows / Linux / macOS）的远程控制由四个部分组成：Aegis（账号、票据、放行凭证、节点、限速、记录、风控）、
// 会合服务（打洞信令、在线登记）、中继节点（只转发）、引擎（采集、编码、注入、传输）。后三者是 AGPL 程序，
// 与 Aegis 之间只有 HTTP 接口，契约在 Voyage 仓库 remote/docs/protocol.md。
//
// 这里只有不碰存储的东西：配置与校验、设备码、节点选择、限速档位、号码连接的目标、会话收尾推断。
package remote

import (
	"strings"
	"time"
)

// 平台。
const (
	PlatformWindows = "windows"
	PlatformLinux   = "linux"
	PlatformMacOS   = "macos"
)

// ValidPlatform 电脑版的三个平台（手机端不做远控）。
func ValidPlatform(p string) bool {
	return p == PlatformWindows || p == PlatformLinux || p == PlatformMacOS
}

// 路线（protocol.md 2.1）。
const (
	RouteAuto  = "auto"
	RouteP2P   = "p2p"
	RouteRelay = "relay"
)

// ValidRoute 路线是否合法。
func ValidRoute(r string) bool { return r == RouteAuto || r == RouteP2P || r == RouteRelay }

// 连接种类。
const (
	KindDesktop     = "desktop"
	KindFile        = "file"
	KindTerminal    = "terminal"
	KindCamera      = "camera"
	KindPortForward = "port_forward"
)

// ValidKind 连接种类是否合法。
func ValidKind(k string) bool {
	switch k {
	case KindDesktop, KindFile, KindTerminal, KindCamera, KindPortForward:
		return true
	}
	return false
}

// 被控端的放行方式。
const (
	ApprovePassword = "password"
	ApproveClick    = "click"
	ApproveBoth     = "both"
)

// ValidApproveMode 放行方式是否合法。
func ValidApproveMode(m string) bool {
	return m == ApprovePassword || m == ApproveClick || m == ApproveBoth
}

// KnownPermissions RustDesk ControlPermissions 的名字，连接票据 perm 的全集（被控端再取与本机设置的交集）。
var KnownPermissions = []string{
	"keyboard", "clipboard", "file", "audio", "camera", "terminal", "tunnel", "restart", "recording", "block_input", "privacy_mode",
}

// KnownPermission 是不是认识的权限名。
func KnownPermission(name string) bool {
	for _, p := range KnownPermissions {
		if p == name {
			return true
		}
	}
	return false
}

// 节点种类。
const (
	NodeRendezvous = "rendezvous"
	NodeRelay      = "relay"
)

// NodeIDPrefix 节点编号的种类前缀。
func NodeIDPrefix(kind string) string {
	if kind == NodeRendezvous {
		return "rdv-"
	}
	return "rly-"
}

// 会话状态。
const (
	// SessionIssued 签了票据，还没有任何连上的迹象。
	SessionIssued = "issued"
	// SessionActive 有连上的迹象：打洞成功、中继配对、或一方报告了开始时间。
	SessionActive = "active"
	// SessionEnded 结束：一方报告了结束、管理端断开、举报、或按事件推断。
	SessionEnded = "ended"
)

// 会话里的角色。
const (
	RoleController = "controller"
	RoleTarget     = "target"
)

// 连接目标的写法（4.3 target.by）。
const (
	TargetByDeviceID = "deviceId"
	TargetByRemoteID = "remoteId"
	TargetByNumber   = "number"
)

// 会话结束由谁判定。
const (
	EndedByReport   = "report"
	EndedByInferred = "inferred"
	EndedByAdmin    = "admin"
	EndedByAbuse    = "abuse"
	EndedByBan      = "ban"
)

// 客户端报告里的路径（4.4 path）。
var KnownPaths = []string{"lan", "ipv6", "udp", "tcp", "webrtc", "turn", "relay_tcp", "relay_ws"}

// KnownEndReasons 客户端报告里的结束原因（4.4 endReason）。Aegis 自己判定的另有
// expired（票据过期也没连上）、relay_closed（中继配对全部关闭）、kill（管理端断开）、abuse（举报）、banned（封禁）。
var KnownEndReasons = []string{
	"closed", "peer_closed", "network", "kicked", "denied", "wrong_password", "p2p_failed", "timeout", "error",
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// ValidPath 报告里的路径是否认识。
func ValidPath(p string) bool { return contains(KnownPaths, p) }

// ValidEndReason 报告里的结束原因是否认识。
func ValidEndReason(r string) bool { return contains(KnownEndReasons, r) }

// 实时事件（protocol.md 4.5）。
const (
	EventDevices   = "remote.devices"
	EventSession   = "remote.session"
	EventTerminate = "remote.terminate"
)

// remote.devices 的 change。updated 是本实现补的一档（设置或号码目标变了），客户端照常刷新列表。
const (
	DeviceRegistered = "registered"
	DeviceRenamed    = "renamed"
	DeviceRemoved    = "removed"
	DeviceOnline     = "online"
	DeviceOffline    = "offline"
	DeviceUpdated    = "updated"
)

// 时间常量。
const (
	// NodeFreshFor 节点多久没心跳就不再分配新会话（protocol.md 5.1）。
	NodeFreshFor = 45 * time.Second
	// PresenceFreshFor 设备在线判定：会合节点 90 秒内有心跳、最近一次在线上报是在线。
	PresenceFreshFor = 90 * time.Second
	// CommandKillTTL kill 命令多久没执行就作废（放行凭证的有效期）。
	CommandKillTTL = 10 * time.Minute
)

// DeviceSettings 被控端的设置（4.1 settings）。
type DeviceSettings struct {
	// Enabled 允许被远控（总开关）。
	Enabled bool `json:"enabled"`
	// AllowSameAccount 同账号免密。
	AllowSameAccount bool `json:"allowSameAccount"`
	// SameAccountConfirm 同账号也要本机确认。
	SameAccountConfirm bool `json:"sameAccountConfirm"`
	// AllowOtherAccounts 其他账号可凭设备码连。
	AllowOtherAccounts bool `json:"allowOtherAccounts"`
	// ApproveMode password / click / both。
	ApproveMode string `json:"approveMode"`
	// AllowRelay 允许走中继；关掉时 Aegis 只签 route=p2p 的票据。
	AllowRelay bool `json:"allowRelay"`
	// NumberTarget 别人用远航号码连接时连到这台（每个账号至多一台，以 Aegis 判定后的为准）。
	NumberTarget bool `json:"numberTarget"`
	// Permissions 本机允许的权限。
	Permissions []string `json:"permissions"`
}

// DefaultDeviceSettings 新设备没带设置时的默认值。
func DefaultDeviceSettings() DeviceSettings {
	return DeviceSettings{
		Enabled: true, AllowSameAccount: true, AllowOtherAccounts: true, ApproveMode: ApprovePassword, AllowRelay: true,
		Permissions: append([]string(nil), KnownPermissions...),
	}
}

// SettingsPatch 4.1 请求里的设置：没带的字段保留原值（新设备取默认值）。
type SettingsPatch struct {
	Enabled            *bool
	AllowSameAccount   *bool
	SameAccountConfirm *bool
	AllowOtherAccounts *bool
	ApproveMode        *string
	AllowRelay         *bool
	NumberTarget       *bool
	Permissions        *[]string
}

// Apply 把补丁套到 base 上；号码目标不在这里处理（要看同账号的其余设备）。
func (p SettingsPatch) Apply(base DeviceSettings) DeviceSettings {
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&base.Enabled, p.Enabled)
	set(&base.AllowSameAccount, p.AllowSameAccount)
	set(&base.SameAccountConfirm, p.SameAccountConfirm)
	set(&base.AllowOtherAccounts, p.AllowOtherAccounts)
	set(&base.AllowRelay, p.AllowRelay)
	if p.ApproveMode != nil && ValidApproveMode(strings.TrimSpace(*p.ApproveMode)) {
		base.ApproveMode = strings.TrimSpace(*p.ApproveMode)
	}
	if !ValidApproveMode(base.ApproveMode) {
		base.ApproveMode = ApprovePassword
	}
	if p.Permissions != nil {
		base.Permissions = CleanPermissions(*p.Permissions)
	}
	if base.Permissions == nil {
		base.Permissions = []string{}
	}
	return base
}

// CleanPermissions 去重、去掉不认识的名字，保持 KnownPermissions 的顺序。
func CleanPermissions(in []string) []string {
	want := make(map[string]bool, len(in))
	for _, p := range in {
		want[strings.TrimSpace(p)] = true
	}
	out := make([]string, 0, len(in))
	for _, p := range KnownPermissions {
		if want[p] {
			out = append(out, p)
		}
	}
	return out
}

// IntersectPermissions 连接票据的 perm：应用允许的 ∩ 被控端本机允许的（被控端没报过时只看应用）。
func IntersectPermissions(app, device []string, deviceReported bool) []string {
	if !deviceReported {
		return CleanPermissions(app)
	}
	on := make(map[string]bool, len(device))
	for _, p := range device {
		on[p] = true
	}
	out := []string{}
	for _, p := range CleanPermissions(app) {
		if on[p] {
			out = append(out, p)
		}
	}
	return out
}

// CleanCapabilities 设备能力原样保存，但只留标量、限制键数与长度（字段只增不改，新能力不必改服务端）。
func CleanCapabilities(in map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range in {
		key = strings.TrimSpace(key)
		if key == "" || len(key) > 32 || len(out) >= 32 {
			continue
		}
		switch v := value.(type) {
		case bool, float64, int, int64:
			out[key] = v
		case string:
			if r := []rune(v); len(r) > 64 {
				v = string(r[:64])
			}
			out[key] = v
		}
	}
	return out
}
