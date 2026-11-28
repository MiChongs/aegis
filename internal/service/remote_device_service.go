package service

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	appdomain "aegis/internal/domain/app"
	devicedomain "aegis/internal/domain/device"
	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
)

// 4.1 登记本机、4.2 我的设备。
//
// ── 谁能改绑、谁能换钥 ──
//
// 设备号会出现在连接票据里（tdev / cdev），对端读得到；公钥也不是秘密。所以「请求里带了这个设备号和公钥」
// 不能证明请求来自这台设备。如果谁拿着别人的设备号登录自己的账号再登记一次就能成为主人，
// 他就能免密连进那台电脑。因此：
//
//	改绑主人（含认领无主设备）  要设备持钥证明（proof，用设备私钥签名），或与上次登记同一个 IP
//	已有主人的设备换公钥        要主人本人登录；不能同时换主人
//	无主设备换公钥              与上次登记同一个 IP，或设备已 7 天没出现过；每天次数受限
//
// 首次登记、同一主人刷新、同一把公钥的刷新都不受限制。

const remoteDormantAfter = 7 * 24 * time.Hour

// RemoteRegisterInput 一次登记（4.1）。DeviceID 由处理器按「会话设备号，其次 X-Device-Id」取，请求体里的不采信。
type RemoteRegisterInput struct {
	App           *appdomain.App
	UserID        int64
	DeviceID      string
	IP            string
	Name          string
	Platform      string
	OS            string
	OSVersion     string
	AppVersion    string
	EngineVersion string
	PK            string
	Capabilities  map[string]any
	Settings      remote.SettingsPatch
	ProofTS       int64
	ProofSig      string
}

// RemoteOwnerView 设备主人（对外 ID、昵称、当前号码）。
type RemoteOwnerView struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname"`
	Number   string `json:"number"`
}

// RemoteRendezvousView 一个会合服务地址。
type RemoteRendezvousView struct {
	Node string `json:"node"`
	Host string `json:"host"`
	Port int    `json:"port"`
	WS   string `json:"ws,omitempty"`
}

// RemoteRegistration 4.1 的回复。
type RemoteRegistration struct {
	RemoteID              string                 `json:"remoteId"`
	Owner                 *RemoteOwnerView       `json:"owner"`
	NumberTarget          bool                   `json:"numberTarget"`
	DeviceTicket          string                 `json:"deviceTicket"`
	DeviceTicketExpiresAt int64                  `json:"deviceTicketExpiresAt"`
	Rendezvous            []RemoteRendezvousView `json:"rendezvous"`
	ServerKey             string                 `json:"serverKey"`
	JWKS                  remoteticket.JWKS      `json:"jwks"`
	ServerTime            int64                  `json:"serverTime"`
}

func validRemoteDeviceID(id string) bool {
	return devicedomain.NormalizeID(id) != "" && utf8.RuneCountInString(id) <= 128
}

func remoteInvalidDevice() error {
	return apperrors.New(errCodeRemoteInvalidDevice, http.StatusUnprocessableEntity, "设备号缺失或格式不对")
}

func remoteInvalidPK(message string) error {
	return apperrors.New(errCodeRemoteInvalidPK, http.StatusUnprocessableEntity, message)
}

func ownerOfDevice(d *remote.Device) int64 {
	if d == nil || d.OwnerUserID == nil {
		return 0
	}
	return *d.OwnerUserID
}

func remoteDormant(d *remote.Device, now time.Time) bool {
	last := d.LastRegister
	if d.LastSeenAt != nil && d.LastSeenAt.After(last) {
		last = *d.LastSeenAt
	}
	return now.Sub(last) >= remoteDormantAfter
}

// checkTakeover 已有设备的改绑与换钥判定（见文件头）。
func (s *RemoteService) checkTakeover(ctx context.Context, cfg remote.Config, in RemoteRegisterInput, current *remote.Device,
	newOwner int64, pkh string, proven bool, now time.Time) error {
	prevOwner := ownerOfDevice(current)
	pkChanged := current.PKHash != pkh
	sameIP := current.RegisteredIP != "" && current.RegisteredIP == in.IP
	if newOwner != prevOwner {
		if pkChanged && prevOwner > 0 {
			return remoteInvalidPK("设备密钥已变化，不能同时更换主人：请先在原账号里解绑这台设备")
		}
		if pkChanged {
			if !sameIP && !remoteDormant(current, now) {
				return remoteInvalidPK("设备密钥已变化：请在这台电脑上重新开启被远控")
			}
			return s.limitKeyChange(ctx, cfg, in, now)
		}
		if !proven && !sameIP {
			return apperrors.New(errCodeRemoteProofRequired, http.StatusForbidden, "这台设备需要先完成设备验证才能绑定到当前账号")
		}
		return nil
	}
	if !pkChanged {
		return nil
	}
	if prevOwner > 0 {
		if in.UserID == prevOwner {
			return nil
		}
		return remoteInvalidPK("设备密钥已变化：请登录设备主人的账号后重新开启被远控")
	}
	if !sameIP && !remoteDormant(current, now) {
		return remoteInvalidPK("设备密钥已变化：请在这台电脑上重新开启被远控")
	}
	return s.limitKeyChange(ctx, cfg, in, now)
}

// limitKeyChange 无主设备每天换钥次数。计数服务不可用时放行并记日志。
func (s *RemoteService) limitKeyChange(ctx context.Context, cfg remote.Config, in RemoteRegisterInput, now time.Time) error {
	if s.counters == nil {
		return nil
	}
	n, err := s.counters.HitWindow(ctx, "keychange:"+in.App.AppKey+":"+in.DeviceID, 24*time.Hour, now)
	if err != nil {
		s.log.Warn("远控换钥计数失败，按放行处理", zap.Error(err))
		return nil
	}
	if n > int64(cfg.RateLimit.AnonymousKeyChangesPerDay) {
		return remoteRateLimited()
	}
	return nil
}

func settingsVisiblyChanged(a, b remote.DeviceSettings) bool {
	return a.Enabled != b.Enabled || a.AllowSameAccount != b.AllowSameAccount || a.AllowRelay != b.AllowRelay ||
		a.AllowOtherAccounts != b.AllowOtherAccounts || a.NumberTarget != b.NumberTarget || a.ApproveMode != b.ApproveMode ||
		a.SameAccountConfirm != b.SameAccountConfirm || !slices.Equal(a.Permissions, b.Permissions)
}

// RegisterDevice 4.1：登记或刷新本机，回设备码、主人、号码目标、设备票据、会合服务与 JWKS。
func (s *RemoteService) RegisterDevice(ctx context.Context, in RemoteRegisterInput) (*RemoteRegistration, error) {
	cfg, err := s.enabledConfig(ctx, in.App)
	if err != nil {
		return nil, err
	}
	if in.UserID <= 0 && !cfg.AllowAnonymousDevices {
		return nil, apperrors.New(errCodeRemoteLoginRequired, http.StatusUnauthorized, "请先登录后再开启被远控")
	}
	in.DeviceID = strings.TrimSpace(in.DeviceID)
	if !validRemoteDeviceID(in.DeviceID) {
		return nil, remoteInvalidDevice()
	}
	in.Platform = strings.ToLower(strings.TrimSpace(in.Platform))
	if !remote.ValidPlatform(in.Platform) {
		return nil, remoteInvalid("platform 只能是 windows、linux 或 macos")
	}
	pk, err := remoteticket.ParsePublicKey(in.PK)
	if err != nil {
		return nil, remoteInvalidPK("设备公钥须为 base64 编码的 32 字节 Ed25519 公钥")
	}
	pkText := base64.StdEncoding.EncodeToString(pk)
	pkh := remoteticket.PKHash(pk)
	now := s.clock()
	proven := false
	if strings.TrimSpace(in.ProofSig) != "" {
		if err := remoteticket.VerifyDeviceProof(pk, in.App.AppKey, in.DeviceID, in.ProofTS, in.ProofSig, now); err != nil {
			return nil, apperrors.New(errCodeRemoteProofRequired, http.StatusForbidden, "设备验证无效或已过期，请校准系统时间后重试")
		}
		proven = true
	}

	var (
		result  *pgrepo.RemoteDeviceRegisterResult
		current *remote.Device
	)
	for attempt := 0; attempt < 3 && result == nil; attempt++ {
		current, err = s.pg.GetRemoteDeviceByDeviceID(ctx, in.App.ID, in.DeviceID)
		if err != nil {
			return nil, err
		}
		owner := ownerOfDevice(current)
		if in.UserID > 0 {
			owner = in.UserID
		}
		if current != nil {
			if err := s.checkTakeover(ctx, cfg, in, current, owner, pkh, proven, now); err != nil {
				return nil, err
			}
		}
		base := remote.DefaultDeviceSettings()
		if current != nil {
			base = current.Settings
		}
		reg := pgrepo.RemoteDeviceRegistration{
			AppID: in.App.ID, DeviceID: in.DeviceID, Now: now, Owner: owner,
			Name: truncateRunes(strings.TrimSpace(in.Name), 64), Platform: in.Platform,
			OS: truncateRunes(strings.TrimSpace(in.OS), 64), OSVersion: truncateRunes(strings.TrimSpace(in.OSVersion), 32),
			AppVersion: truncateRunes(strings.TrimSpace(in.AppVersion), 32), EngineVersion: truncateRunes(strings.TrimSpace(in.EngineVersion), 32),
			PK: pkText, PKHash: pkh, Capabilities: in.Capabilities, Settings: in.Settings.Apply(base),
			NumberTarget: in.Settings.NumberTarget, IP: truncateRunes(strings.TrimSpace(in.IP), 64),
		}
		if current != nil {
			reg.Expect = &pgrepo.RemoteDeviceExpect{ID: current.ID, PKHash: current.PKHash, Owner: ownerOfDevice(current)}
		}
		result, err = s.pg.RegisterRemoteDevice(ctx, reg)
		if errors.Is(err, pgrepo.ErrRemoteDeviceConflict) {
			result = nil
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	if result == nil {
		return nil, apperrors.New(40900, http.StatusConflict, "这台设备正在登记，请稍后重试")
	}
	device := result.Device
	owner := ownerOfDevice(&device)
	switch {
	case result.PreviousOwner > 0:
		s.publishDevices(ctx, in.App.ID, result.PreviousOwner, device.DeviceID, remote.DeviceRemoved)
		s.publishDevices(ctx, in.App.ID, owner, device.DeviceID, remote.DeviceRegistered)
	case result.Created || (current != nil && ownerOfDevice(current) != owner):
		s.publishDevices(ctx, in.App.ID, owner, device.DeviceID, remote.DeviceRegistered)
	case current != nil && (current.Name != device.Name || settingsVisiblyChanged(current.Settings, device.Settings)):
		s.publishDevices(ctx, in.App.ID, owner, device.DeviceID, remote.DeviceUpdated)
	}
	s.publishTouched(ctx, in.App.ID, result.Touched)
	if result.PKChanged {
		s.log.Info("远控设备换了公钥", zap.Int64("appid", in.App.ID), zap.String("remoteId", device.RemoteID), zap.Bool("owned", owner > 0))
	}

	out := &RemoteRegistration{RemoteID: device.RemoteID, NumberTarget: device.NumberTarget, JWKS: s.signer.JWKS(), ServerTime: now.UnixMilli()}
	subject := ""
	if owner > 0 {
		users, err := s.pg.GetRemoteUsers(ctx, in.App.ID, []int64{owner})
		if err != nil {
			return nil, err
		}
		if u, ok := users[owner]; ok {
			subject = remotePublicID(u.PublicID)
			out.Owner = &RemoteOwnerView{ID: subject, Nickname: remoteDisplayName(u), Number: remoteNumber(u.Number)}
		}
	}
	ticket, expires, err := s.signer.IssueDevice(remoteticket.DeviceClaims{
		Common: remoteticket.Common{Subject: subject, App: in.App.AppKey},
		Device: device.DeviceID, RemoteID: device.RemoteID, PKHash: device.PKHash, Platform: device.Platform,
	}, now, remoteticket.DeviceTTL)
	if err != nil {
		return nil, err
	}
	out.DeviceTicket, out.DeviceTicketExpiresAt = ticket, expires.UnixMilli()
	region, _ := s.regionOf(ctx, in.IP)
	out.Rendezvous, out.ServerKey, err = s.rendezvousFor(ctx, in.App.ID, region, "", now)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// rendezvousFor 可用的会合服务（就近在前）与它们共用的服务端公钥。
func (s *RemoteService) rendezvousFor(ctx context.Context, appID int64, regionA, regionB string, now time.Time) ([]RemoteRendezvousView, string, error) {
	nodes, err := s.pg.ListRemoteNodes(ctx, appID, remote.NodeRendezvous)
	if err != nil {
		return nil, "", err
	}
	byID := map[string]remote.Node{}
	cands := make([]remote.NodeCandidate, 0, len(nodes))
	for _, n := range nodes {
		if strings.TrimSpace(n.Public.TCP) == "" {
			continue
		}
		byID[n.NodeID] = n
		cands = append(cands, n.Candidate())
	}
	out := []RemoteRendezvousView{}
	serverKey := ""
	for _, c := range remote.RankNodes(cands, regionA, regionB, now, false) {
		n := byID[c.NodeID]
		host, port := remote.HostPort(n.Public.TCP)
		if host == "" {
			continue
		}
		if port == 0 {
			port = 21116
		}
		out = append(out, RemoteRendezvousView{Node: n.NodeID, Host: host, Port: port, WS: n.Public.WS})
		if serverKey == "" {
			serverKey = n.ServerKey
		}
	}
	return out, serverKey, nil
}

// ── 4.2 我的设备 ──

// RemoteDeviceSettingsView 列表里给的那几项设置。
type RemoteDeviceSettingsView struct {
	Enabled          bool `json:"enabled"`
	AllowSameAccount bool `json:"allowSameAccount"`
	AllowRelay       bool `json:"allowRelay"`
	NumberTarget     bool `json:"numberTarget"`
}

// RemoteDeviceView 「我的设备」里的一台。
type RemoteDeviceView struct {
	DeviceID     string                   `json:"deviceId"`
	RemoteID     string                   `json:"remoteId"`
	Name         string                   `json:"name"`
	Platform     string                   `json:"platform"`
	OS           string                   `json:"os"`
	Online       bool                     `json:"online"`
	LastSeenAt   *int64                   `json:"lastSeenAt"`
	Capabilities map[string]any           `json:"capabilities"`
	Settings     RemoteDeviceSettingsView `json:"settings"`
	Current      bool                     `json:"current"`
}

// RemoteMyDevices GET /remote/devices 的回复。
type RemoteMyDevices struct {
	Number string             `json:"number"`
	Items  []RemoteDeviceView `json:"items"`
}

func remoteDeviceView(d remote.Device, current string, now time.Time) RemoteDeviceView {
	return RemoteDeviceView{
		DeviceID: d.DeviceID, RemoteID: d.RemoteID, Name: d.Name, Platform: d.Platform, OS: d.OS, Online: d.Online(now),
		LastSeenAt: millis(d.LastSeenAt), Capabilities: d.Capabilities, Current: current != "" && d.DeviceID == current,
		Settings: RemoteDeviceSettingsView{Enabled: d.Settings.Enabled, AllowSameAccount: d.Settings.AllowSameAccount,
			AllowRelay: d.Settings.AllowRelay, NumberTarget: d.NumberTarget},
	}
}

// MyDevices 我的设备（我的远航号码 + 设备列表，最近在线的在前）。
func (s *RemoteService) MyDevices(ctx context.Context, app *appdomain.App, userID int64, currentDeviceID string) (*RemoteMyDevices, error) {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return nil, err
	}
	devices, err := s.pg.ListRemoteDevicesByOwner(ctx, app.ID, userID)
	if err != nil {
		return nil, err
	}
	users, err := s.pg.GetRemoteUsers(ctx, app.ID, []int64{userID})
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := &RemoteMyDevices{Number: remoteNumber(users[userID].Number), Items: make([]RemoteDeviceView, 0, len(devices))}
	for _, d := range devices {
		out.Items = append(out.Items, remoteDeviceView(d, strings.TrimSpace(currentDeviceID), now))
	}
	return out, nil
}

// RenameDevice 给我的一台设备改名（1–64 字）。
func (s *RemoteService) RenameDevice(ctx context.Context, app *appdomain.App, userID int64, deviceID, name string) (*RemoteDeviceView, error) {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return nil, remoteInvalid("设备名称须为 1–64 个字")
	}
	device, err := s.pg.RenameRemoteDevice(ctx, app.ID, userID, strings.TrimSpace(deviceID), name, s.clock())
	if err != nil {
		return nil, translateRemote(err)
	}
	s.publishDevices(ctx, app.ID, userID, device.DeviceID, remote.DeviceRenamed)
	view := remoteDeviceView(*device, "", s.clock())
	return &view, nil
}

// UnbindDevice 解绑我的一台设备：之后它没有主人（仍可凭设备码 + 密码被连），号码目标交给最近在线的另一台。
func (s *RemoteService) UnbindDevice(ctx context.Context, app *appdomain.App, userID int64, deviceID string) error {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return err
	}
	owner, touch, err := s.pg.UnbindRemoteDevice(ctx, app.ID, strings.TrimSpace(deviceID), userID, s.clock())
	if err != nil {
		return translateRemote(err)
	}
	s.publishDevices(ctx, app.ID, owner, strings.TrimSpace(deviceID), remote.DeviceRemoved)
	if touch != nil {
		s.publishTouched(ctx, app.ID, []pgrepo.RemoteDeviceTouch{*touch})
	}
	return nil
}

// SetNumberTarget 把我的一台设备设为号码连接的目标（同账号其余设备置假）。
func (s *RemoteService) SetNumberTarget(ctx context.Context, app *appdomain.App, userID int64, deviceID string) (*RemoteMyDevices, error) {
	if _, err := s.enabledConfig(ctx, app); err != nil {
		return nil, err
	}
	deviceID = strings.TrimSpace(deviceID)
	cleared, err := s.pg.SetRemoteNumberTarget(ctx, app.ID, userID, deviceID, s.clock())
	if err != nil {
		return nil, translateRemote(err)
	}
	s.publishDevices(ctx, app.ID, userID, deviceID, remote.DeviceUpdated)
	for _, id := range cleared {
		s.publishDevices(ctx, app.ID, userID, id, remote.DeviceUpdated)
	}
	return s.MyDevices(ctx, app, userID, "")
}
