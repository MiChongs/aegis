package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	appdomain "aegis/internal/domain/app"
	authdomain "aegis/internal/domain/auth"
	remote "aegis/internal/domain/remote"
	securitydomain "aegis/internal/domain/security"
	userdomain "aegis/internal/domain/user"
	usernumber "aegis/internal/domain/usernumber"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
)

// 4.3 发起连接。判断顺序（protocol.md 4.3）：
//
//	应用开通远控 → 账号状态（封禁、风控场景 remote_connect）→ 限频（每人每分钟、每小时不同目标；
//	设备码与远航号码共用，查不到也计数）→ 目标存在、enabled、在线（离线仍签票，回 online=false）→
//	同账号判定 → 其他账号时目标须 allowOtherAccounts → 路线与中继节点选择 → 限速档位 → 签票据。
//
// 目标三种写法：deviceId（我的设备）、remoteId（设备码）、number（远航号码 → 对方账号的号码目标设备）。

// RemoteConnectTarget 连接目标（三选一）。
type RemoteConnectTarget struct {
	DeviceID string
	RemoteID string
	Number   string
}

// RemoteConnectInput 一次发起连接。DeviceID 是控制端自己的设备号（会话设备号，其次 X-Device-Id）。
type RemoteConnectInput struct {
	App       *appdomain.App
	Session   *authdomain.Session
	DeviceID  string
	IP        string
	UserAgent string
	Target    RemoteConnectTarget
	Route     string
	Kind      string
	Avatar    AvatarResolver
}

// RemoteConnectTargetView 回复里解析出的目标。
type RemoteConnectTargetView struct {
	DeviceID string `json:"deviceId"`
	RemoteID string `json:"remoteId"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Online   bool   `json:"online"`
	By       string `json:"by"`
}

// RemoteRelayView 回复里选定的中继。
type RemoteRelayView struct {
	Node  string `json:"node"`
	Addr  string `json:"addr"`
	WS    string `json:"ws"`
	Grant string `json:"grant"`
	Kbps  int64  `json:"kbps"`
}

// RemoteConnection 4.3 的回复。
type RemoteConnection struct {
	SID          string                  `json:"sid"`
	Ticket       string                  `json:"ticket"`
	ExpiresAt    int64                   `json:"expiresAt"`
	SameAccount  bool                    `json:"sameAccount"`
	Passwordless bool                    `json:"passwordless"`
	Route        string                  `json:"route"`
	Kind         string                  `json:"kind"`
	Target       RemoteConnectTargetView `json:"target"`
	Rendezvous   []RemoteRendezvousView  `json:"rendezvous"`
	ServerKey    string                  `json:"serverKey"`
	Relay        *RemoteRelayView        `json:"relay,omitempty"`
	ICEServers   []string                `json:"iceServers"`
	ServerTime   int64                   `json:"serverTime"`
}

// targetKey 限频用的目标标识（输入什么记什么，查不到的也记）。
func (t RemoteConnectTarget) targetKey() (string, string, bool) {
	set := 0
	key, by := "", ""
	if v := strings.TrimSpace(t.DeviceID); v != "" {
		set++
		key, by = "dev:"+v, remote.TargetByDeviceID
	}
	if v := strings.TrimSpace(t.RemoteID); v != "" {
		set++
		code, _ := remote.NormalizeRemoteID(v)
		if code == "" {
			code = v
		}
		key, by = "rid:"+code, remote.TargetByRemoteID
	}
	if v := strings.TrimSpace(t.Number); v != "" {
		set++
		key, by = "num:"+v, remote.TargetByNumber
	}
	return key, by, set == 1
}

// Connect 4.3：签一张连接票据（以及中继放行凭证、TURN 凭据），建会话记录。
func (s *RemoteService) Connect(ctx context.Context, in RemoteConnectInput) (*RemoteConnection, error) {
	cfg, err := s.enabledConfig(ctx, in.App)
	if err != nil {
		return nil, err
	}
	if in.Session == nil || in.Session.UserID <= 0 {
		return nil, apperrors.New(40100, http.StatusUnauthorized, "未登录")
	}
	appID, userID := in.App.ID, in.Session.UserID
	now := s.clock()

	// ── 账号状态 ──
	user, err := s.pg.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user == nil || user.AppID != appID {
		return nil, apperrors.New(40401, http.StatusNotFound, "用户不存在")
	}
	if err := enforceAccountBan(ctx, s.pg, s.log, user, userdomain.AccountBanCheckpointSession); err != nil {
		return nil, err
	}
	if s.risk != nil {
		if _, err := s.risk.Guard(ctx, securitydomain.RiskEvalRequest{
			Scene: securitydomain.SceneRemoteConnect, AppID: &appID, UserID: &userID,
			IP: in.IP, DeviceID: in.DeviceID, UserAgent: in.UserAgent,
			Extra: map[string]any{"targetDeviceId": in.Target.DeviceID, "targetRemoteId": in.Target.RemoteID,
				"targetNumber": in.Target.Number, "route": in.Route, "kind": in.Kind},
		}, RiskGuardOption{Code: errCodeRemoteBlocked, Message: "当前环境存在风险，暂时无法发起远程控制"}); err != nil {
			return nil, err
		}
	}

	// ── 请求 ──
	key, by, ok := in.Target.targetKey()
	if !ok {
		return nil, remoteInvalid("target 须且只能给 deviceId、remoteId、number 其中一个")
	}
	route := strings.ToLower(strings.TrimSpace(in.Route))
	if route == "" {
		route = remote.RouteAuto
	}
	if !remote.ValidRoute(route) {
		return nil, remoteInvalid("route 只能是 auto、p2p 或 relay")
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = remote.KindDesktop
	}
	if !remote.ValidKind(kind) {
		return nil, remoteInvalid("kind 只能是 desktop、file、terminal、camera 或 port_forward")
	}
	controllerDevice := strings.TrimSpace(in.DeviceID)
	if !validRemoteDeviceID(controllerDevice) {
		return nil, remoteInvalidDevice()
	}

	// ── 限频：设备码与号码共用，查不到也计数 ──
	if s.counters != nil {
		count, distinct, err := s.counters.HitConnect(ctx, appID, userID, key, now)
		if err != nil {
			s.log.Warn("远控限频计数失败，按放行处理", zap.Error(err))
		} else if count > int64(cfg.RateLimit.PerMinute) || distinct > int64(cfg.RateLimit.DistinctTargetsPerHour) {
			return nil, remoteRateLimited()
		}
	}

	// ── 目标 ──
	target, err := s.resolveTarget(ctx, appID, userID, in.Target, by)
	if err != nil {
		return nil, err
	}
	if target.DeviceID == controllerDevice {
		return nil, remoteInvalid("不能远程控制本机")
	}
	if target.Banned(now) {
		return nil, remoteBlocked("对方设备暂时无法被连接")
	}
	if !target.Settings.Enabled {
		return nil, apperrors.New(errCodeRemoteDeviceDisabled, http.StatusForbidden, "对方关闭了被远程控制")
	}
	controller, err := s.pg.GetRemoteDeviceByDeviceID(ctx, appID, controllerDevice)
	if err != nil {
		return nil, err
	}
	controllerRemoteID := ""
	if controller != nil {
		if controller.Banned(now) {
			return nil, remoteBlocked("本机的设备码已被暂停使用")
		}
		controllerRemoteID = controller.RemoteID
	}
	if block, err := s.pg.ActiveRemoteBlock(ctx, appID, userID, target.ID, now); err != nil {
		return nil, err
	} else if block != nil {
		return nil, remoteBlocked("对方已拒绝你的远程控制")
	}
	if failures, err := s.pg.RemoteAuthFailures(ctx, appID, userID, target.ID, now.Add(-time.Hour)); err != nil {
		return nil, err
	} else if failures > cfg.RateLimit.AuthFailuresPerHour {
		return nil, remoteBlocked("密码错误次数过多，请一小时后再试")
	}

	own := target.OwnedBy(userID)
	if !own && !target.Settings.AllowOtherAccounts {
		return nil, apperrors.New(errCodeRemoteOtherAccountsDenied, http.StatusForbidden, "对方只允许自己的账号远程控制")
	}
	passwordless := own && target.Settings.AllowSameAccount

	// ── 路线与节点 ──
	allowRelay := cfg.AllowRelay && target.Settings.AllowRelay
	if route == remote.RouteRelay && !allowRelay {
		return nil, apperrors.New(errCodeRemoteRelayDenied, http.StatusForbidden, "对方不允许经中继连接")
	}
	if route == remote.RouteAuto && !allowRelay {
		route = remote.RouteP2P
	}
	controllerRegion, controllerLocation := s.regionOf(ctx, in.IP)
	targetRegion, targetLocation := s.regionOf(ctx, target.LastIP)
	rendezvous, serverKey, err := s.rendezvousFor(ctx, appID, controllerRegion, targetRegion, now)
	if err != nil {
		return nil, err
	}
	if len(rendezvous) == 0 {
		return nil, remoteNoNode()
	}
	relays, err := s.rankedRelays(ctx, appID, controllerRegion, targetRegion, now)
	if err != nil {
		return nil, err
	}
	var relayNode *remote.Node
	if route != remote.RouteP2P {
		if len(relays) == 0 {
			if route == remote.RouteRelay {
				return nil, remoteNoNode()
			}
			route = remote.RouteP2P
		} else {
			relayNode = &relays[0]
		}
	}

	// ── 限速档位 ──
	kbps := int64(0)
	if relayNode != nil {
		holdings, err := s.pg.GetVipHoldings(ctx, appID, userID)
		if err != nil {
			return nil, err
		}
		held := make([]int64, 0, len(holdings.Tiers))
		for _, tier := range holdings.Tiers {
			held = append(held, tier.ID)
		}
		kbps = cfg.Relay.KbpsFor(held)
	}

	// ── 签发 ──
	users, err := s.pg.GetRemoteUsers(ctx, appID, []int64{userID})
	if err != nil {
		return nil, err
	}
	me := users[userID]
	avatar := ""
	if in.Avatar != nil {
		avatar = in.Avatar(userID, me.RawAvatar)
	}
	sid := remoteticket.NewID()
	out := &RemoteConnection{
		SID: sid, SameAccount: own, Passwordless: passwordless, Route: route, Kind: kind, Rendezvous: rendezvous, ServerKey: serverKey,
		Target: RemoteConnectTargetView{DeviceID: target.DeviceID, RemoteID: target.RemoteID, Name: target.Name, Platform: target.Platform,
			Online: target.Online(now), By: by},
		ICEServers: []string{}, ServerTime: now.UnixMilli(),
	}
	claims := remoteticket.ConnectClaims{
		Common:  remoteticket.Common{Subject: remotePublicID(me.PublicID), App: in.App.AppKey},
		Session: sid, ControllerDevice: controllerDevice, ControllerRemoteID: controllerRemoteID,
		TargetDevice: target.DeviceID, TargetRemoteID: target.RemoteID, Own: own, Passwordless: passwordless,
		Route: route, Kind: kind, Permissions: remote.IntersectPermissions(cfg.Permissions, target.Settings.Permissions, true),
		Nickname: remoteDisplayName(me), Avatar: avatar, Number: remoteNumber(me.Number),
		AccountAgeDays: int(now.Sub(me.CreatedAt).Hours() / 24),
	}
	if claims.AccountAgeDays < 0 {
		claims.AccountAgeDays = 0
	}
	if relayNode != nil {
		grant, grantExpires, err := s.signer.IssueRelay(remoteticket.RelayClaims{
			Common: remoteticket.Common{App: in.App.AppKey}, Session: sid, Node: relayNode.NodeID, Kbps: kbps,
			ControllerDevice: controllerDevice, TargetRemoteID: target.RemoteID, MaxPairs: cfg.Relay.MaxPairsPerGrant,
		}, now, remoteticket.RelayTTL)
		if err != nil {
			return nil, err
		}
		claims.Relay = &remoteticket.RelayRef{Node: relayNode.NodeID, Addr: relayNode.Public.TCP, WS: relayNode.Public.WS, Grant: grant}
		claims.BandwidthKbps = kbps
		out.Relay = &RemoteRelayView{Node: relayNode.NodeID, Addr: relayNode.Public.TCP, WS: relayNode.Public.WS, Grant: grant, Kbps: kbps}
		out.ICEServers = s.iceServers(*relayNode, cfg.TURN, sid, kbps, grantExpires)
		// 会合服务把 ice 转给被控端（PunchHole.voyage_ice_servers），被控端的仅中继 WebRTC 应答用它；p2p 时不放
		claims.ICE = append([]string(nil), out.ICEServers...)
	} else if len(relays) > 0 {
		out.ICEServers = s.iceServers(relays[0], false, sid, 0, now)
	}
	ticket, expires, err := s.signer.IssueConnect(claims, now, cfg.TicketTTL())
	if err != nil {
		return nil, err
	}
	out.Ticket, out.ExpiresAt = ticket, expires.UnixMilli()

	session := remote.Session{
		AppID: appID, SID: sid, ControllerUserID: &userID, ControllerDeviceID: controllerDevice, ControllerRemoteID: controllerRemoteID,
		TargetDevicePK: &target.ID, TargetDeviceID: target.DeviceID, TargetRemoteID: target.RemoteID, TargetOwnerUserID: target.OwnerUserID,
		TargetBy: by, TargetName: target.Name, SameAccount: own, Passwordless: passwordless, Route: route, Kind: kind,
		Permissions: claims.Permissions, RelayKbps: kbps, ControllerIP: truncateRunes(in.IP, 64), ControllerLocation: controllerLocation,
		TargetIP: target.LastIP, TargetLocation: targetLocation, TicketExpiresAt: expires, CreatedAt: now,
	}
	if relayNode != nil {
		session.RelayNode = relayNode.NodeID
	}
	if err := s.pg.CreateRemoteSession(ctx, session); err != nil {
		return nil, err
	}
	return out, nil
}

// resolveTarget 三种目标写法 → 设备。
func (s *RemoteService) resolveTarget(ctx context.Context, appID, userID int64, t RemoteConnectTarget, by string) (*remote.Device, error) {
	switch by {
	case remote.TargetByDeviceID:
		device, err := s.pg.GetRemoteDeviceByDeviceID(ctx, appID, strings.TrimSpace(t.DeviceID))
		if err != nil {
			return nil, err
		}
		if device == nil || !device.OwnedBy(userID) {
			return nil, remoteDeviceNotFound()
		}
		return device, nil
	case remote.TargetByRemoteID:
		code, ok := remote.NormalizeRemoteID(t.RemoteID)
		if !ok {
			return nil, remoteDeviceNotFound()
		}
		device, err := s.pg.GetRemoteDeviceByRemoteID(ctx, appID, code)
		if err != nil {
			return nil, err
		}
		if device == nil {
			return nil, remoteDeviceNotFound()
		}
		return device, nil
	}
	notFound := apperrors.New(errCodeRemoteNumberNotFound, http.StatusNotFound, "这个远航号码不存在")
	number, err := usernumber.ParseNumber(strings.TrimSpace(t.Number))
	if err != nil {
		return nil, notFound
	}
	// 号码只用于查找：冻结的旧号不在 users.number 上，自然查不到；注销中的账号也当作不存在
	ownerID, err := s.pg.FindUserIDByNumber(ctx, appID, number)
	if err != nil {
		return nil, err
	}
	if ownerID <= 0 {
		return nil, notFound
	}
	if pending, err := s.pg.GetOpenAccountDeletionRequest(ctx, appID, ownerID); err != nil {
		return nil, err
	} else if pending != nil {
		return nil, notFound
	}
	devices, err := s.pg.ListRemoteDevicesByOwner(ctx, appID, ownerID)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	owned := make([]remote.OwnedDevice, 0, len(devices))
	for _, d := range devices {
		owned = append(owned, remote.OwnedDevice{ID: d.ID, Enabled: d.Settings.Enabled, NumberTarget: d.NumberTarget,
			Online: d.Online(now), LastSeenAt: d.LastSeenAt})
	}
	id, ok := remote.NumberTargetFor(owned)
	if !ok {
		return nil, apperrors.New(errCodeRemoteNumberNoDevice, http.StatusNotFound, "对方没有可以用远航号码连接的设备")
	}
	for i := range devices {
		if devices[i].ID == id {
			return &devices[i], nil
		}
	}
	return nil, apperrors.New(errCodeRemoteNumberNoDevice, http.StatusNotFound, "对方没有可以用远航号码连接的设备")
}

// rankedRelays 可用的中继节点（就近、剩余容量、会话数）。
func (s *RemoteService) rankedRelays(ctx context.Context, appID int64, regionA, regionB string, now time.Time) ([]remote.Node, error) {
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, remote.NodeRelay)
	if err != nil {
		return nil, err
	}
	byID := map[string]remote.Node{}
	cands := make([]remote.NodeCandidate, 0, len(nodes))
	for _, n := range nodes {
		if strings.TrimSpace(n.Public.TCP) == "" && strings.TrimSpace(n.Public.WS) == "" {
			continue
		}
		byID[n.NodeID] = n
		cands = append(cands, n.Candidate())
	}
	ranked := remote.RankNodes(cands, regionA, regionB, now, true)
	out := make([]remote.Node, 0, len(ranked))
	for _, c := range ranked {
		out = append(out, byID[c.NodeID])
	}
	return out, nil
}

// iceServers 引擎的 ICE 配置：STUN 取节点的 TURN UDP 地址；withTURN 时再给 TURN UDP / TCP / TLS 的临时凭据（3.4）。
func (s *RemoteService) iceServers(node remote.Node, withTURN bool, sid string, kbps int64, expires time.Time) []string {
	out := []string{}
	if node.Public.TURNUDP != "" {
		out = append(out, "stun:"+node.Public.TURNUDP)
	}
	if !withTURN {
		return out
	}
	key, err := s.nodeKeyBytes(node)
	if err != nil {
		s.log.Warn("远控节点密钥解不开，不下发 TURN", zap.String("node", node.NodeID), zap.Error(err))
		return out
	}
	username := remoteticket.TURNUsername(expires, sid, kbps)
	password := remoteticket.TURNPassword(remoteticket.TURNSecret(key), username)
	if node.Public.TURNUDP != "" {
		out = append(out, remoteticket.TURNURL("turn", username, password, node.Public.TURNUDP, "udp"))
	}
	if node.Public.TURNTCP != "" {
		out = append(out, remoteticket.TURNURL("turn", username, password, node.Public.TURNTCP, "tcp"))
	}
	if node.Public.TURNTLS != "" {
		out = append(out, remoteticket.TURNURL("turns", username, password, node.Public.TURNTLS, "tcp"))
	}
	return out
}
