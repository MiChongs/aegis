package service

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
	"aegis/pkg/timeutil"
)

// 管理端（控制台「远程控制」，权限 app:remote:read / app:remote:manage）：总览、设备、会话、节点、配置、禁令。
// 管理端看到的 userId 是应用内主键（跳用户详情用），publicId 是对外 ID。

var (
	remoteNodeIDPattern = regexp.MustCompile(`^(rdv|rly)-[a-z0-9]+(-[a-z0-9]+)*$`)
	remoteRegionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]{1,16})?$`)
)

// RemoteAdminUser 管理端里的一个账号。
type RemoteAdminUser struct {
	UserID   int64  `json:"userId"`
	PublicID string `json:"publicId"`
	Number   string `json:"number"`
	Nickname string `json:"nickname"`
}

func (s *RemoteService) adminUsers(ctx context.Context, appID int64, ids []int64) (map[int64]RemoteAdminUser, error) {
	users, err := s.pg.GetRemoteUsers(ctx, appID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]RemoteAdminUser, len(users))
	for id, u := range users {
		out[id] = RemoteAdminUser{UserID: u.ID, PublicID: remotePublicID(u.PublicID), Number: remoteNumber(u.Number), Nickname: remoteDisplayName(u)}
	}
	return out, nil
}

func adminUserRef(users map[int64]RemoteAdminUser, id *int64) *RemoteAdminUser {
	if id == nil {
		return nil
	}
	if u, ok := users[*id]; ok {
		return &u
	}
	return &RemoteAdminUser{UserID: *id, Nickname: "已不存在的用户"}
}

// ── 总览 ──

// RemoteAdminNode 管理端的一个节点。
type RemoteAdminNode struct {
	remote.Node
	Online          bool   `json:"online"`
	EffectiveRegion string `json:"effectiveRegion"`
	LoadKbps        int64  `json:"loadKbps"`
}

func adminNode(n remote.Node, now time.Time) RemoteAdminNode {
	return RemoteAdminNode{Node: n, Online: n.Online(now), EffectiveRegion: n.EffectiveRegion(), LoadKbps: n.Load.KbpsIn + n.Load.KbpsOut}
}

// RemoteAdminOverview 总览：在线设备、进行中会话、今日会话、中继流量、各节点状态。
type RemoteAdminOverview struct {
	Enabled bool `json:"enabled"`
	pgrepo.RemoteOverview
	// RelayKbpsNow 此刻在线中继节点报告的进出总速率。
	RelayKbpsNow int64             `json:"relayKbpsNow"`
	OnlineNodes  int               `json:"onlineNodes"`
	Nodes        []RemoteAdminNode `json:"nodes"`
	DayStart     int64             `json:"dayStart"`
	ServerTime   int64             `json:"serverTime"`
}

// AdminOverview 总览。今日按服务器默认时区的零点算，跨零点的会话算在开始那天。
func (s *RemoteService) AdminOverview(ctx context.Context, appID int64) (*RemoteAdminOverview, error) {
	cfg, err := s.config(ctx, appID)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	local := now.In(timeutil.DefaultLocation())
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	counts, err := s.pg.RemoteOverviewCounts(ctx, appID, dayStart, now)
	if err != nil {
		return nil, err
	}
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, "")
	if err != nil {
		return nil, err
	}
	out := &RemoteAdminOverview{Enabled: cfg.Enabled, RemoteOverview: *counts, Nodes: make([]RemoteAdminNode, 0, len(nodes)),
		DayStart: dayStart.UnixMilli(), ServerTime: now.UnixMilli()}
	for _, n := range nodes {
		view := adminNode(n, now)
		if view.Online {
			out.OnlineNodes++
			if n.Kind == remote.NodeRelay {
				out.RelayKbpsNow += view.LoadKbps
			}
		}
		out.Nodes = append(out.Nodes, view)
	}
	return out, nil
}

// ── 设备 ──

// RemoteAdminDevice 管理端的一台设备。
type RemoteAdminDevice struct {
	remote.Device
	Online bool             `json:"online"`
	Banned bool             `json:"banned"`
	Owner  *RemoteAdminUser `json:"owner"`
}

// RemoteAdminDeviceQuery 设备列表筛选。
type RemoteAdminDeviceQuery struct {
	Keyword  string
	OwnerID  int64
	Online   *bool
	Banned   *bool
	Platform string
	Page     int
	PageSize int
}

func (s *RemoteService) adminDevices(ctx context.Context, appID int64, devices []remote.Device) ([]RemoteAdminDevice, error) {
	ids := []int64{}
	for _, d := range devices {
		if d.OwnerUserID != nil {
			ids = append(ids, *d.OwnerUserID)
		}
	}
	users, err := s.adminUsers(ctx, appID, ids)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := make([]RemoteAdminDevice, 0, len(devices))
	for _, d := range devices {
		out = append(out, RemoteAdminDevice{Device: d, Online: d.Online(now), Banned: d.Banned(now), Owner: adminUserRef(users, d.OwnerUserID)})
	}
	return out, nil
}

// AdminDevices 设备列表。
func (s *RemoteService) AdminDevices(ctx context.Context, appID int64, q RemoteAdminDeviceQuery) ([]RemoteAdminDevice, int64, error) {
	page, pageSize := clampPage(q.Page, q.PageSize)
	items, total, err := s.pg.ListRemoteDevicesAdmin(ctx, pgrepo.RemoteDeviceQuery{AppID: appID, Keyword: q.Keyword, OwnerID: q.OwnerID,
		Online: q.Online, Banned: q.Banned, Platform: strings.ToLower(strings.TrimSpace(q.Platform)), Now: s.clock(),
		Limit: pageSize, Offset: (page - 1) * pageSize})
	if err != nil {
		return nil, 0, err
	}
	views, err := s.adminDevices(ctx, appID, items)
	return views, total, err
}

// RemoteAdminDeviceDetail 设备详情：设备、主人与最近的会话。
type RemoteAdminDeviceDetail struct {
	RemoteAdminDevice
	Sessions []RemoteAdminSession `json:"sessions"`
}

func (s *RemoteService) adminDeviceByRemoteID(ctx context.Context, appID int64, remoteID string) (*remote.Device, error) {
	code, ok := remote.NormalizeRemoteID(remoteID)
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

// AdminDevice 设备详情。
func (s *RemoteService) AdminDevice(ctx context.Context, appID int64, remoteID string) (*RemoteAdminDeviceDetail, error) {
	device, err := s.adminDeviceByRemoteID(ctx, appID, remoteID)
	if err != nil {
		return nil, err
	}
	views, err := s.adminDevices(ctx, appID, []remote.Device{*device})
	if err != nil {
		return nil, err
	}
	sessions, _, err := s.AdminSessions(ctx, appID, RemoteAdminSessionQuery{RemoteID: device.RemoteID, PageSize: 20})
	if err != nil {
		return nil, err
	}
	return &RemoteAdminDeviceDetail{RemoteAdminDevice: views[0], Sessions: sessions}, nil
}

// AdminUnbindDevice 管理端解绑（主人的「我的设备」里少一台并收到 remote.devices）。
func (s *RemoteService) AdminUnbindDevice(ctx context.Context, appID int64, remoteID string) error {
	device, err := s.adminDeviceByRemoteID(ctx, appID, remoteID)
	if err != nil {
		return err
	}
	owner, touch, err := s.pg.UnbindRemoteDevice(ctx, appID, device.DeviceID, 0, s.clock())
	if err != nil {
		return translateRemote(err)
	}
	s.publishDevices(ctx, appID, owner, device.DeviceID, remote.DeviceRemoved)
	if touch != nil {
		s.publishTouched(ctx, appID, []pgrepo.RemoteDeviceTouch{*touch})
	}
	return nil
}

// AdminBanDevice 封禁设备码一段时间（1 分钟–365 天）：Aegis 不再给它签票，会合与中继节点经心跳命令 block 拒绝它，
// 它正在参与的会话立即断开。
func (s *RemoteService) AdminBanDevice(ctx context.Context, appID int64, remoteID string, minutes int, reason, operator string) (*RemoteAdminDevice, error) {
	if minutes < 1 || minutes > 365*24*60 {
		return nil, remoteInvalid("封禁时长须在 1 分钟到 365 天之间")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return nil, remoteInvalid("封禁原因不能超过 500 字")
	}
	device, err := s.adminDeviceByRemoteID(ctx, appID, remoteID)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	until := now.Add(time.Duration(minutes) * time.Minute)
	updated, err := s.pg.BanRemoteDevice(ctx, appID, device.RemoteID, &until, strings.TrimSpace(reason), operator, now)
	if err != nil {
		return nil, translateRemote(err)
	}
	if err := s.blockEverywhere(ctx, appID, device.RemoteID, until, now); err != nil {
		return nil, err
	}
	sessions, err := s.pg.ListOpenRemoteSessions(ctx, pgrepo.RemoteOpenSessionFilter{AppID: appID, DeviceID: device.DeviceID, Limit: remoteBatch})
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if _, err := s.terminate(ctx, appID, session, remote.EndedByBan, "banned"); err != nil {
			s.log.Warn("封禁设备后断开会话失败", zap.String("sid", session.SID), zap.Error(err))
		}
	}
	views, err := s.adminDevices(ctx, appID, []remote.Device{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// AdminUnbanDevice 提前解除封禁（向节点下发一条已到期的 block）。
func (s *RemoteService) AdminUnbanDevice(ctx context.Context, appID int64, remoteID string) (*RemoteAdminDevice, error) {
	device, err := s.adminDeviceByRemoteID(ctx, appID, remoteID)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	updated, err := s.pg.BanRemoteDevice(ctx, appID, device.RemoteID, nil, "", "", now)
	if err != nil {
		return nil, translateRemote(err)
	}
	if err := s.blockEverywhere(ctx, appID, device.RemoteID, now, now); err != nil {
		return nil, err
	}
	views, err := s.adminDevices(ctx, appID, []remote.Device{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ── 会话 ──

// RemoteAdminSession 管理端的一条会话。
type RemoteAdminSession struct {
	remote.Session
	Controller     *RemoteAdminUser `json:"controller"`
	TargetOwner    *RemoteAdminUser `json:"targetOwner"`
	DurationSec    int64            `json:"durationSec"`
	RelayBytesSum  int64            `json:"relayBytes"`
	RelayLiveBytes int64            `json:"relayLiveBytes"`
}

// RemoteAdminSessionQuery 会话列表筛选。
type RemoteAdminSessionQuery struct {
	RemoteID string
	UserID   int64
	Route    string
	State    string
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

func (s *RemoteService) adminSessions(ctx context.Context, appID int64, sessions []remote.Session) ([]RemoteAdminSession, error) {
	ids := []int64{}
	for _, sess := range sessions {
		ids = append(ids, sessionUsers(sess)...)
	}
	users, err := s.adminUsers(ctx, appID, ids)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := make([]RemoteAdminSession, 0, len(sessions))
	for _, sess := range sessions {
		up, down := sess.RelayTotals()
		out = append(out, RemoteAdminSession{Session: sess, Controller: adminUserRef(users, sess.ControllerUserID),
			TargetOwner: adminUserRef(users, sess.TargetOwnerUserID), DurationSec: int64(sess.Duration(now) / time.Second),
			RelayBytesSum: up + down, RelayLiveBytes: sess.RelayLiveUp + sess.RelayLiveDown})
	}
	return out, nil
}

// AdminSessions 会话列表（按设备码、用户、时间、路线、状态筛）。
func (s *RemoteService) AdminSessions(ctx context.Context, appID int64, q RemoteAdminSessionQuery) ([]RemoteAdminSession, int64, error) {
	page, pageSize := clampPage(q.Page, q.PageSize)
	route := strings.ToLower(strings.TrimSpace(q.Route))
	if route != "" && !remote.ValidRoute(route) {
		return nil, 0, remoteInvalid("route 只能是 auto、p2p 或 relay")
	}
	state := strings.ToLower(strings.TrimSpace(q.State))
	if state != "" && state != remote.SessionIssued && state != remote.SessionActive && state != remote.SessionEnded {
		return nil, 0, remoteInvalid("state 只能是 issued、active 或 ended")
	}
	remoteID := ""
	if strings.TrimSpace(q.RemoteID) != "" {
		code, ok := remote.NormalizeRemoteID(q.RemoteID)
		if !ok {
			return []RemoteAdminSession{}, 0, nil
		}
		remoteID = code
	}
	items, total, err := s.pg.ListRemoteSessions(ctx, pgrepo.RemoteSessionQuery{AppID: appID, UserID: q.UserID, RemoteID: remoteID,
		Route: route, State: state, From: q.From, To: q.To, Limit: pageSize, Offset: (page - 1) * pageSize})
	if err != nil {
		return nil, 0, err
	}
	views, err := s.adminSessions(ctx, appID, items)
	return views, total, err
}

// RemoteAdminSessionDetail 会话详情：会话、双方与节点事件。
type RemoteAdminSessionDetail struct {
	RemoteAdminSession
	Events []pgrepo.RemoteSessionEvent `json:"events"`
}

// AdminSession 会话详情。
func (s *RemoteService) AdminSession(ctx context.Context, appID int64, sid string) (*RemoteAdminSessionDetail, error) {
	session, err := s.pg.GetRemoteSession(ctx, appID, strings.TrimSpace(sid))
	if err != nil {
		return nil, translateRemote(err)
	}
	views, err := s.adminSessions(ctx, appID, []remote.Session{*session})
	if err != nil {
		return nil, err
	}
	events, err := s.pg.ListRemoteSessionEvents(ctx, appID, session.SID, 500)
	if err != nil {
		return nil, err
	}
	return &RemoteAdminSessionDetail{RemoteAdminSession: views[0], Events: events}, nil
}

// AdminTerminateSession 强制断开：节点收到 kill、双方收到 remote.terminate，会话记为管理端结束。
func (s *RemoteService) AdminTerminateSession(ctx context.Context, appID int64, sid string) (*RemoteAdminSession, error) {
	session, err := s.pg.GetRemoteSession(ctx, appID, strings.TrimSpace(sid))
	if err != nil {
		return nil, translateRemote(err)
	}
	if _, err := s.terminate(ctx, appID, *session, remote.EndedByAdmin, "kill"); err != nil {
		return nil, err
	}
	updated, err := s.pg.GetRemoteSession(ctx, appID, session.SID)
	if err != nil {
		return nil, translateRemote(err)
	}
	views, err := s.adminSessions(ctx, appID, []remote.Session{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ── 节点 ──

// RemoteNodeInput 新建节点。
type RemoteNodeInput struct {
	Kind    string
	NodeID  string
	Name    string
	Region  string
	Note    string
	Enabled *bool
}

// RemoteNodeWithKey 新建或重置密钥后的节点：nodeKey 只在这一次回复里出现。
type RemoteNodeWithKey struct {
	Node    RemoteAdminNode `json:"node"`
	NodeKey string          `json:"nodeKey"`
}

func cleanRemoteRegion(region string) (string, error) {
	region = strings.ToLower(strings.TrimSpace(region))
	if region != "" && !remoteRegionPattern.MatchString(region) {
		return "", remoteInvalid("地区形如 hk、cn-sh（小写国家码，可带一段子区）")
	}
	return region, nil
}

// AdminNodes 应用的全部节点。
func (s *RemoteService) AdminNodes(ctx context.Context, appID int64) ([]RemoteAdminNode, error) {
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, "")
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := make([]RemoteAdminNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, adminNode(n, now))
	}
	return out, nil
}

// RemoteAdminNodeDetail 节点详情：节点与最近的命令。
type RemoteAdminNodeDetail struct {
	RemoteAdminNode
	Commands []remote.Command `json:"commands"`
}

// AdminNode 节点详情。
func (s *RemoteService) AdminNode(ctx context.Context, appID int64, nodeID string) (*RemoteAdminNodeDetail, error) {
	node, err := s.pg.GetRemoteNode(ctx, appID, strings.TrimSpace(nodeID))
	if err != nil {
		return nil, translateRemote(err)
	}
	commands, err := s.pg.ListRemoteCommands(ctx, node.ID, 50)
	if err != nil {
		return nil, err
	}
	return &RemoteAdminNodeDetail{RemoteAdminNode: adminNode(*node, s.clock()), Commands: commands}, nil
}

// AdminCreateNode 登记节点：编号不填时按「种类前缀-地区-序号」生成（rly-hk-1），密钥随机生成、只回这一次。
func (s *RemoteService) AdminCreateNode(ctx context.Context, appID int64, in RemoteNodeInput, operator string) (*RemoteNodeWithKey, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != remote.NodeRendezvous && kind != remote.NodeRelay {
		return nil, remoteInvalid("kind 只能是 rendezvous 或 relay")
	}
	region, err := cleanRemoteRegion(in.Region)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(name) > 64 || utf8.RuneCountInString(note) > 500 {
		return nil, remoteInvalid("名称至多 64 字，备注至多 500 字")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	_, keyText, err := remoteticket.GenerateNodeKey()
	if err != nil {
		return nil, err
	}
	cipher, err := s.sealNodeKey(keyText)
	if err != nil {
		return nil, err
	}
	custom := strings.ToLower(strings.TrimSpace(in.NodeID))
	if custom != "" && (len(custom) > 64 || !remoteNodeIDPattern.MatchString(custom) || !strings.HasPrefix(custom, remote.NodeIDPrefix(kind))) {
		return nil, remoteInvalid("节点编号形如 " + remote.NodeIDPrefix(kind) + "hk-1（小写字母、数字与连字符，种类前缀不能改）")
	}
	for attempt := 0; attempt < 5; attempt++ {
		nodeID := custom
		if nodeID == "" {
			if nodeID, err = s.nextNodeID(ctx, kind, region); err != nil {
				return nil, err
			}
		}
		node, err := s.pg.CreateRemoteNode(ctx, remote.Node{AppID: appID, NodeID: nodeID, Kind: kind, Name: name, Region: region,
			Enabled: enabled, Note: note, KeyCipher: cipher, CreatedBy: operator})
		if err == nil {
			return &RemoteNodeWithKey{Node: adminNode(*node, s.clock()), NodeKey: keyText}, nil
		}
		if custom != "" || !errors.Is(err, pgrepo.ErrRemoteNodeIDTaken) {
			return nil, translateRemote(err)
		}
	}
	return nil, translateRemote(pgrepo.ErrRemoteNodeIDTaken)
}

func (s *RemoteService) nextNodeID(ctx context.Context, kind, region string) (string, error) {
	area := region
	if area == "" {
		area = "node"
	}
	prefix := remote.NodeIDPrefix(kind) + area + "-"
	used, err := s.pg.RemoteNodeIDsWithPrefix(ctx, prefix)
	if err != nil {
		return "", err
	}
	next := 1
	for _, id := range used {
		if n := pgrepo.RemoteNodeIDNumber(id, prefix); n >= next {
			next = n + 1
		}
	}
	return prefix + strconv.Itoa(next), nil
}

// RemoteNodeUpdate 修改节点（没带的字段不动）。
type RemoteNodeUpdate struct {
	Name    *string
	Region  *string
	Enabled *bool
	Note    *string
}

// AdminUpdateNode 改名称、地区、启停（停用后它的请求一律 401，不再分配新会话）、备注。
func (s *RemoteService) AdminUpdateNode(ctx context.Context, appID int64, nodeID string, in RemoteNodeUpdate) (*RemoteAdminNode, error) {
	patch := pgrepo.RemoteNodePatch{Enabled: in.Enabled}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if utf8.RuneCountInString(name) > 64 {
			return nil, remoteInvalid("名称至多 64 字")
		}
		patch.Name = &name
	}
	if in.Region != nil {
		region, err := cleanRemoteRegion(*in.Region)
		if err != nil {
			return nil, err
		}
		patch.Region = &region
	}
	if in.Note != nil {
		note := strings.TrimSpace(*in.Note)
		if utf8.RuneCountInString(note) > 500 {
			return nil, remoteInvalid("备注至多 500 字")
		}
		patch.Note = &note
	}
	node, err := s.pg.UpdateRemoteNode(ctx, appID, strings.TrimSpace(nodeID), patch)
	if err != nil {
		return nil, translateRemote(err)
	}
	view := adminNode(*node, s.clock())
	return &view, nil
}

// AdminResetNodeKey 重置节点密钥：旧密钥立即失效，新密钥只回这一次（部署方改 VOYAGE_NODE_KEY 后重启节点）。
func (s *RemoteService) AdminResetNodeKey(ctx context.Context, appID int64, nodeID string) (*RemoteNodeWithKey, error) {
	_, keyText, err := remoteticket.GenerateNodeKey()
	if err != nil {
		return nil, err
	}
	cipher, err := s.sealNodeKey(keyText)
	if err != nil {
		return nil, err
	}
	node, err := s.pg.RotateRemoteNodeKey(ctx, appID, strings.TrimSpace(nodeID), cipher)
	if err != nil {
		return nil, translateRemote(err)
	}
	return &RemoteNodeWithKey{Node: adminNode(*node, s.clock()), NodeKey: keyText}, nil
}

// AdminDeleteNode 删除节点（它的命令与事件一并删除）。
func (s *RemoteService) AdminDeleteNode(ctx context.Context, appID int64, nodeID string) error {
	return translateRemote(s.pg.DeleteRemoteNode(ctx, appID, strings.TrimSpace(nodeID)))
}

// ── 配置 ──

// RemoteAdminConfig 配置与是否保存过。
type RemoteAdminConfig struct {
	remote.Config
	Saved bool `json:"saved"`
}

// AdminConfig 读远控配置（没保存过时是默认值）。
func (s *RemoteService) AdminConfig(ctx context.Context, appID int64) (*RemoteAdminConfig, error) {
	cfg, saved, err := s.pg.GetRemoteConfig(ctx, appID)
	if err != nil {
		return nil, err
	}
	return &RemoteAdminConfig{Config: cfg, Saved: saved}, nil
}

// AdminSaveConfig 保存远控配置：没带的字段保留原值，校验不过回 42349 并说明是哪一项。
func (s *RemoteService) AdminSaveConfig(ctx context.Context, appID int64, patch remote.ConfigPatch, operator string) (*RemoteAdminConfig, error) {
	current, _, err := s.pg.GetRemoteConfig(ctx, appID)
	if err != nil {
		return nil, err
	}
	next := patch.Apply(current)
	if err := next.Validate(); err != nil {
		return nil, translateRemote(err)
	}
	if err := s.pg.SaveRemoteConfig(ctx, appID, next, operator); err != nil {
		return nil, err
	}
	return &RemoteAdminConfig{Config: next, Saved: true}, nil
}

// ── 禁令 ──

// RemoteAdminBlock 管理端的一条举报禁令。
type RemoteAdminBlock struct {
	remote.Block
	Controller *RemoteAdminUser `json:"controller"`
}

// AdminBlocks 仍有效的举报禁令。
func (s *RemoteService) AdminBlocks(ctx context.Context, appID int64, page, pageSize int) ([]RemoteAdminBlock, int64, error) {
	page, pageSize = clampPage(page, pageSize)
	items, total, err := s.pg.ListRemoteBlocks(ctx, appID, s.clock(), pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(items))
	for _, b := range items {
		ids = append(ids, b.ControllerUserID)
	}
	users, err := s.adminUsers(ctx, appID, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]RemoteAdminBlock, 0, len(items))
	for _, b := range items {
		id := b.ControllerUserID
		out = append(out, RemoteAdminBlock{Block: b, Controller: adminUserRef(users, &id)})
	}
	return out, total, nil
}

// AdminDeleteBlock 提前解除一条禁令。
func (s *RemoteService) AdminDeleteBlock(ctx context.Context, appID, blockID int64) error {
	ok, err := s.pg.DeleteRemoteBlock(ctx, appID, blockID)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.New(40400, http.StatusNotFound, "禁令不存在")
	}
	return nil
}
