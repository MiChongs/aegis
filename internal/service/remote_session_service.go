package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	appdomain "aegis/internal/domain/app"
	remote "aegis/internal/domain/remote"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 4.4 会话报告、我的会话记录、举报。
//
// 报告与举报「登录或仅设备」：登录时按账号认双方（控制者 / 被控端主人），没登录时按设备号认
// （控制端设备号 / 被控端设备号，取会话设备号其次 X-Device-Id）。认不出是哪一方时一律回「会话不存在」，不泄露会话。

// RemoteCaller 报告或举报的调用方。
type RemoteCaller struct {
	UserID   int64
	DeviceID string
}

// RemoteReportInput 一方的会话报告（4.4）。时间是毫秒时间戳。
type RemoteReportInput struct {
	Role         string
	Path         string
	StartedAt    int64
	EndedAt      int64
	EndReason    string
	AuthFailures int
	BytesIn      int64
	BytesOut     int64
	AvgRTTMs     int
	Codec        string
}

func (c RemoteCaller) is(role string, s remote.Session) bool {
	device := strings.TrimSpace(c.DeviceID)
	switch role {
	case remote.RoleController:
		return (c.UserID > 0 && s.ControllerUserID != nil && *s.ControllerUserID == c.UserID) ||
			(device != "" && device == s.ControllerDeviceID)
	case remote.RoleTarget:
		return (device != "" && device == s.TargetDeviceID) ||
			(c.UserID > 0 && s.TargetOwnerUserID != nil && *s.TargetOwnerUserID == c.UserID)
	}
	return false
}

// limitDeviceOnly 只凭设备号的调用：每台设备每小时上限（计数服务不可用时放行）。
func (s *RemoteService) limitDeviceOnly(ctx context.Context, app *appdomain.App, caller RemoteCaller, now time.Time) error {
	if caller.UserID > 0 || s.counters == nil {
		return nil
	}
	n, err := s.counters.HitWindow(ctx, "devicecall:"+app.AppKey+":"+caller.DeviceID, time.Hour, now)
	if err != nil {
		s.log.Warn("远控设备调用计数失败，按放行处理", zap.Error(err))
		return nil
	}
	if n > remoteDeviceReports {
		return apperrors.New(errCodeRemoteRateLimited, http.StatusTooManyRequests, "上报过于频繁，请稍后再试")
	}
	return nil
}

// ReportSession 记一方的会话报告；报告优先于事件与推断。返回更新后的会话（用户视角）。
func (s *RemoteService) ReportSession(ctx context.Context, app *appdomain.App, caller RemoteCaller, sid string, in RemoteReportInput) (*RemoteSessionView, error) {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return nil, err
	}
	role := strings.TrimSpace(in.Role)
	if role != remote.RoleController && role != remote.RoleTarget {
		return nil, remoteInvalid("role 只能是 controller 或 target")
	}
	if caller.UserID <= 0 && !validRemoteDeviceID(caller.DeviceID) {
		return nil, remoteSessionNotFound()
	}
	now := s.clock()
	if err := s.limitDeviceOnly(ctx, app, caller, now); err != nil {
		return nil, err
	}
	session, err := s.pg.GetRemoteSession(ctx, app.ID, strings.TrimSpace(sid))
	if err != nil {
		return nil, translateRemote(err)
	}
	if !caller.is(role, *session) {
		return nil, remoteSessionNotFound()
	}
	report, err := cleanRemoteReport(in, *session, now)
	if err != nil {
		return nil, err
	}
	change, err := s.pg.ApplyRemoteSessionReport(ctx, app.ID, session.SID, role, report)
	if err != nil {
		return nil, translateRemote(err)
	}
	if change.Started {
		s.publishSession(ctx, change.Session, "started")
	}
	if change.Ended {
		s.publishSession(ctx, change.Session, "ended")
	}
	views, err := s.sessionViews(ctx, app.ID, caller.UserID, []remote.Session{change.Session}, nil)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// cleanRemoteReport 校验并夹住报告里的值：时间不早于会话创建前 2 分钟、不晚于此刻后 5 分钟，结束不早于开始。
func cleanRemoteReport(in RemoteReportInput, session remote.Session, now time.Time) (remote.Report, error) {
	out := remote.Report{ReportedAt: now}
	if p := strings.TrimSpace(in.Path); p != "" {
		if !remote.ValidPath(p) {
			return out, remoteInvalid("path 不认识")
		}
		out.Path = p
	}
	if r := strings.TrimSpace(in.EndReason); r != "" {
		if !remote.ValidEndReason(r) {
			return out, remoteInvalid("endReason 不认识")
		}
		out.EndReason = r
	}
	if in.AuthFailures < 0 || in.AuthFailures > 1000 || in.BytesIn < 0 || in.BytesOut < 0 || in.AvgRTTMs < 0 || in.AvgRTTMs > 600000 {
		return out, remoteInvalid("报告里的数值超出范围")
	}
	out.AuthFailures, out.BytesIn, out.BytesOut, out.AvgRTTMs = in.AuthFailures, in.BytesIn, in.BytesOut, in.AvgRTTMs
	out.Codec = truncateRunes(strings.TrimSpace(in.Codec), 16)
	earliest, latest := session.CreatedAt.Add(-2*time.Minute), now.Add(remoteSessionGrace)
	clamp := func(ms int64) *time.Time {
		if ms <= 0 {
			return nil
		}
		t := time.UnixMilli(ms)
		if t.Before(earliest) {
			t = earliest
		}
		if t.After(latest) {
			t = latest
		}
		return &t
	}
	out.StartedAt, out.EndedAt = clamp(in.StartedAt), clamp(in.EndedAt)
	if out.StartedAt != nil && out.EndedAt != nil && out.EndedAt.Before(*out.StartedAt) {
		end := *out.StartedAt
		out.EndedAt = &end
	}
	return out, nil
}

// RemotePeerView 会话列表里的对方。
type RemotePeerView struct {
	ID       string `json:"id,omitempty"`
	Nickname string `json:"nickname"`
	Number   string `json:"number"`
	Avatar   string `json:"avatar,omitempty"`
}

// RemoteSessionView 用户端的一条会话记录。
type RemoteSessionView struct {
	SID         string         `json:"sid"`
	Role        string         `json:"role"`
	Peer        RemotePeerView `json:"peer"`
	Device      map[string]any `json:"device"`
	PeerDevice  map[string]any `json:"peerDevice"`
	Kind        string         `json:"kind"`
	Route       string         `json:"route"`
	Path        string         `json:"path"`
	State       string         `json:"state"`
	EndReason   string         `json:"endReason"`
	CreatedAt   int64          `json:"createdAt"`
	StartedAt   *int64         `json:"startedAt"`
	EndedAt     *int64         `json:"endedAt"`
	DurationSec int64          `json:"durationSec"`
	Location    string         `json:"location"`
	SameAccount bool           `json:"sameAccount"`
	Reported    bool           `json:"reported"`
}

// sessionViews 用户视角：我是控制者时对方是被控端主人与那台设备、地点是对方设备的；我是被控端主人时对方是控制者。
func (s *RemoteService) sessionViews(ctx context.Context, appID, viewerID int64, sessions []remote.Session, avatar AvatarResolver) ([]RemoteSessionView, error) {
	ids := []int64{}
	for _, sess := range sessions {
		ids = append(ids, sessionUsers(sess)...)
	}
	users, err := s.pg.GetRemoteUsers(ctx, appID, ids)
	if err != nil {
		return nil, err
	}
	peerOf := func(id *int64) RemotePeerView {
		if id == nil {
			return RemotePeerView{}
		}
		u, ok := users[*id]
		if !ok {
			return RemotePeerView{Nickname: "已注销的用户"}
		}
		view := RemotePeerView{ID: remotePublicID(u.PublicID), Nickname: remoteDisplayName(u), Number: remoteNumber(u.Number)}
		if avatar != nil {
			view.Avatar = avatar(u.ID, u.RawAvatar)
		}
		return view
	}
	now := s.clock()
	out := make([]RemoteSessionView, 0, len(sessions))
	for _, sess := range sessions {
		view := RemoteSessionView{SID: sess.SID, Kind: sess.Kind, Route: sess.Route, Path: sess.Path, State: sess.State,
			EndReason: sess.EndReason, CreatedAt: sess.CreatedAt.UnixMilli(), StartedAt: millis(sess.StartedAt), EndedAt: millis(sess.EndedAt),
			DurationSec: int64(sess.Duration(now) / time.Second), SameAccount: sess.SameAccount, Reported: sess.AbuseReportedAt != nil}
		target := map[string]any{"deviceId": sess.TargetDeviceID, "remoteId": sess.TargetRemoteID, "name": sess.TargetName}
		controller := map[string]any{"deviceId": sess.ControllerDeviceID, "remoteId": sess.ControllerRemoteID}
		isController := sess.ControllerUserID != nil && *sess.ControllerUserID == viewerID
		if isController {
			view.Role, view.Peer, view.Device, view.PeerDevice, view.Location = remote.RoleController, peerOf(sess.TargetOwnerUserID), controller, target, sess.TargetLocation
			if sess.TargetOwnerUserID == nil {
				view.Peer.Nickname = sess.TargetName
			}
		} else {
			view.Role, view.Peer, view.Device, view.PeerDevice, view.Location = remote.RoleTarget, peerOf(sess.ControllerUserID), target, controller, sess.ControllerLocation
		}
		out = append(out, view)
	}
	return out, nil
}

// MySessions 我发起的与连入我设备的会话记录（role 为空时两侧都要）。
func (s *RemoteService) MySessions(ctx context.Context, app *appdomain.App, userID int64, role string, page, pageSize int, avatar AvatarResolver) ([]RemoteSessionView, int64, error) {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return nil, 0, err
	}
	role = strings.TrimSpace(role)
	if role != "" && role != remote.RoleController && role != remote.RoleTarget {
		return nil, 0, remoteInvalid("role 只能是 controller 或 target")
	}
	page, pageSize = clampPage(page, pageSize)
	items, total, err := s.pg.ListRemoteSessions(ctx, pgrepo.RemoteSessionQuery{AppID: app.ID, UserID: userID, Role: role,
		Limit: pageSize, Offset: (page - 1) * pageSize})
	if err != nil {
		return nil, 0, err
	}
	views, err := s.sessionViews(ctx, app.ID, userID, items, avatar)
	return views, total, err
}

func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// RemoteAbuseInput 被控端的举报。
type RemoteAbuseInput struct {
	Reason string
	Detail string
}

// RemoteAbuseResult 举报结果：服务台工单号与禁令到期时间。
type RemoteAbuseResult struct {
	TicketNo     string `json:"ticketNo"`
	BlockedUntil int64  `json:"blockedUntil"`
	Terminated   bool   `json:"terminated"`
}

// ReportAbuse 被控端举报一次会话：在服务台建一张远控举报（附会话与双方信息），临时禁止该控制者再连这台设备，
// 并断开这次会话（kill 命令 + remote.terminate）。同一会话重复举报不重复建单，禁令照常顺延。
func (s *RemoteService) ReportAbuse(ctx context.Context, app *appdomain.App, caller RemoteCaller, sid string, in RemoteAbuseInput) (*RemoteAbuseResult, error) {
	cfg, err := s.enabledConfig(ctx, app)
	if err != nil {
		return nil, err
	}
	if caller.UserID <= 0 && !validRemoteDeviceID(caller.DeviceID) {
		return nil, remoteSessionNotFound()
	}
	now := s.clock()
	if err := s.limitDeviceOnly(ctx, app, caller, now); err != nil {
		return nil, err
	}
	reason := truncateRunes(strings.TrimSpace(in.Reason), 64)
	detail := strings.TrimSpace(in.Detail)
	if reason == "" {
		reason = "other"
	}
	if utf8.RuneCountInString(detail) > 2000 {
		return nil, remoteInvalid("举报说明不能超过 2000 字")
	}
	session, err := s.pg.GetRemoteSession(ctx, app.ID, strings.TrimSpace(sid))
	if err != nil {
		return nil, translateRemote(err)
	}
	if !caller.is(remote.RoleTarget, *session) {
		return nil, remoteSessionNotFound()
	}
	first, ticketNo, err := s.pg.ClaimRemoteSessionAbuse(ctx, app.ID, session.SID, now)
	if err != nil {
		return nil, err
	}
	if first {
		ticketNo, err = s.createAbuseTicket(ctx, app, *session, caller, reason, detail)
		if err != nil {
			s.log.Warn("远控举报建单失败（禁令与断开照常执行）", zap.String("sid", session.SID), zap.Error(err))
		} else if err := s.pg.SetRemoteSessionAbuseTicket(ctx, app.ID, session.SID, ticketNo); err != nil {
			s.log.Warn("远控举报记录工单号失败", zap.String("sid", session.SID), zap.Error(err))
		}
	}
	out := &RemoteAbuseResult{TicketNo: ticketNo}
	if session.ControllerUserID != nil && session.TargetDevicePK != nil {
		block, err := s.pg.UpsertRemoteBlock(ctx, remote.Block{
			AppID: app.ID, ControllerUserID: *session.ControllerUserID, TargetDevicePK: *session.TargetDevicePK, SID: session.SID,
			Reason: reason, Detail: truncateRunes(detail, 500), TicketNo: ticketNo, CreatedBy: "abuse",
			ExpiresAt: now.Add(time.Duration(cfg.Abuse.BlockHours) * time.Hour),
		})
		if err != nil {
			return nil, err
		}
		out.BlockedUntil = block.ExpiresAt.UnixMilli()
	}
	terminated, err := s.terminate(ctx, app.ID, *session, remote.EndedByAbuse, "abuse")
	if err != nil {
		return nil, err
	}
	out.Terminated = terminated
	return out, nil
}

// createAbuseTicket 服务台里的一张远控举报。工单只对管理员开放，用户的诉求一律是意见反馈：
// 举报人是被控端主人时挂在他名下（他能在「我的反馈」里跟进），无主设备记为匿名。
func (s *RemoteService) createAbuseTicket(ctx context.Context, app *appdomain.App, session remote.Session, caller RemoteCaller, reason, detail string) (string, error) {
	if s.tickets == nil {
		return "", fmt.Errorf("ticket service not wired")
	}
	users, err := s.pg.GetRemoteUsers(ctx, app.ID, sessionUsers(session))
	if err != nil {
		return "", err
	}
	describe := func(id *int64) string {
		if id == nil {
			return "（无主设备）"
		}
		u, ok := users[*id]
		if !ok {
			return fmt.Sprintf("用户 %d（已不存在）", *id)
		}
		return fmt.Sprintf("%s（号码 %s，对外 ID %s，用户 ID %d，注册于 %s）", remoteDisplayName(u), remoteNumber(u.Number),
			remotePublicID(u.PublicID), u.ID, u.CreatedAt.Format("2006-01-02"))
	}
	controllerName := "未知用户"
	if session.ControllerUserID != nil {
		if u, ok := users[*session.ControllerUserID]; ok {
			controllerName = remoteDisplayName(u)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "举报原因：%s\n", reason)
	if detail != "" {
		fmt.Fprintf(&b, "说明：%s\n", detail)
	}
	fmt.Fprintf(&b, "\n会话：%s（%s，路线 %s，实际路径 %s，状态 %s）\n", session.SID, session.Kind, session.Route, session.Path, session.State)
	fmt.Fprintf(&b, "发起：%s；开始：%s；结束：%s\n", session.CreatedAt.Format(time.RFC3339), timeText(session.StartedAt), timeText(session.EndedAt))
	fmt.Fprintf(&b, "\n控制者：%s\n控制端设备：%s（设备码 %s），IP %s %s\n", describe(session.ControllerUserID), session.ControllerDeviceID,
		orDash(session.ControllerRemoteID), orDash(session.ControllerIP), session.ControllerLocation)
	fmt.Fprintf(&b, "\n被控端主人：%s\n被控端设备：%s（%s，设备码 %s），IP %s %s\n", describe(session.TargetOwnerUserID), session.TargetName,
		session.TargetDeviceID, session.TargetRemoteID, orDash(session.TargetIP), session.TargetLocation)
	fmt.Fprintf(&b, "同账号：%v；免密：%v；密码错误：%d 次\n", session.SameAccount, session.Passwordless, session.AuthFailures)

	cmd := ticketdomain.CreateCommand{
		AppID: app.ID, Kind: ticketdomain.KindFeedback, RequesterType: ticketdomain.RequesterUser,
		Title:   truncateRunes(fmt.Sprintf("远程控制举报：%s 连接 %s", controllerName, orDash(session.TargetName)), 100),
		Content: b.String(), ContentType: "text", Priority: ticketdomain.PriorityHigh, Source: ticketdomain.SourceApp,
		Tags: []string{"远控举报"},
		Metadata: map[string]any{"remote": map[string]any{
			"sid": session.SID, "reason": reason, "targetRemoteId": session.TargetRemoteID, "targetDeviceId": session.TargetDeviceID,
			"controllerDeviceId": session.ControllerDeviceID, "controllerRemoteId": session.ControllerRemoteID,
			"controllerUserId": session.ControllerUserID, "targetOwnerUserId": session.TargetOwnerUserID,
			"route": session.Route, "path": session.Path, "kind": session.Kind,
		}},
	}
	if owner := session.TargetOwnerUserID; owner != nil && *owner > 0 {
		// 举报来自被控端（主人登录着，或只凭这台设备）：挂在主人名下，他能在「我的反馈」里跟进
		uid := *owner
		cmd.RequesterUserID = &uid
		cmd.RequesterName = remoteDisplayName(users[uid])
	} else {
		// 无主设备没有可挂的用户：以应用的管理员为提单人建一张内部工单（服务台的提单人必须可追溯）
		admins, err := s.pg.ListAppAdminIDs(ctx, app.ID)
		if err != nil {
			return "", err
		}
		if len(admins) == 0 {
			return "", fmt.Errorf("app %d has no admin to file the remote abuse ticket", app.ID)
		}
		first := admins[0]
		for _, id := range admins[1:] {
			if id < first {
				first = id
			}
		}
		cmd.Kind, cmd.RequesterType, cmd.RequesterAdminID = ticketdomain.KindTicket, ticketdomain.RequesterAdmin, &first
		cmd.RequesterName = "系统代建：远控被控端 " + remote.FormatRemoteID(session.TargetRemoteID) + "（无主设备）"
		cmd.Title = truncateRunes("［系统代建］"+cmd.Title, 100)
	}
	item, err := s.tickets.create(ctx, cmd)
	if err != nil {
		return "", err
	}
	return item.TicketNo, nil
}

func timeText(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.Format(time.RFC3339)
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// terminate 结束一个会话：会话记为结束、向这个应用的全部启用节点下发 kill、推 remote.terminate 给双方。
// 已结束的会话也照样下发 kill 与推送（双方可能还连着，只是有一方先报告了结束）。
func (s *RemoteService) terminate(ctx context.Context, appID int64, session remote.Session, endedBy, reason string) (bool, error) {
	now := s.clock()
	updated, changed, err := s.pg.EndRemoteSession(ctx, appID, session.SID, endedBy, reason, now)
	if err != nil {
		return false, translateRemote(err)
	}
	if updated != nil {
		session = *updated
	}
	if err := s.killEverywhere(ctx, appID, session.SID, now); err != nil {
		s.log.Warn("远控下发 kill 失败", zap.String("sid", session.SID), zap.Error(err))
	}
	s.publishTerminate(ctx, session, reason)
	if changed {
		s.publishSession(ctx, session, "ended")
	}
	return changed, nil
}

// killEverywhere 向应用的全部启用节点下发 kill（会合节点拒绝该会话后续的打洞，中继关闭它的全部配对）。
func (s *RemoteService) killEverywhere(ctx context.Context, appID int64, sid string, now time.Time) error {
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, "")
	if err != nil {
		return err
	}
	commands := []remote.Command{}
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		commands = append(commands, remote.Command{ID: newRemoteCommandID(), NodePK: n.ID, Type: remote.CommandKill, SID: sid,
			ExpiresAt: now.Add(remote.CommandKillTTL)})
	}
	return s.pg.EnqueueRemoteCommands(ctx, commands)
}

// blockEverywhere 向应用的全部启用节点下发 block（until 早于此刻即解除）。
func (s *RemoteService) blockEverywhere(ctx context.Context, appID int64, remoteID string, until, now time.Time) error {
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, "")
	if err != nil {
		return err
	}
	commands := []remote.Command{}
	expires := until
	if !expires.After(now) {
		expires = now.Add(remote.CommandKillTTL) // 解除命令也要送到
	}
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		u := until
		commands = append(commands, remote.Command{ID: newRemoteCommandID(), NodePK: n.ID, Type: remote.CommandBlock, RemoteID: remoteID,
			Until: &u, ExpiresAt: expires})
	}
	return s.pg.EnqueueRemoteCommands(ctx, commands)
}

// TerminateUser 封禁账号后断开这个人参与的全部进行中的会话（异步、尽力而为）。接收者为 nil 时什么也不做。
func (s *RemoteService) TerminateUser(appID, userID int64, reason string) {
	if s == nil || appID <= 0 || userID <= 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sessions, err := s.pg.ListOpenRemoteSessions(ctx, pgrepo.RemoteOpenSessionFilter{AppID: appID, UserID: userID, Limit: remoteBatch})
		if err != nil {
			s.log.Warn("封禁后列出远控会话失败", zap.Error(err))
			return
		}
		for _, session := range sessions {
			if _, err := s.terminate(ctx, appID, session, remote.EndedByBan, "banned"); err != nil {
				s.log.Warn("封禁后断开远控会话失败", zap.String("sid", session.SID), zap.Error(err))
			}
		}
	}()
}
