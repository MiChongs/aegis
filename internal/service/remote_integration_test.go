package service

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"

	"aegis/internal/config"
	appdomain "aegis/internal/domain/app"
	authdomain "aegis/internal/domain/auth"
	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
)

func remoteErrCode(err error) int {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return 0
}

func wantRemoteCode(t *testing.T, err error, code int, what string) {
	t.Helper()
	if got := remoteErrCode(err); got != code {
		t.Fatalf("%s：应回 %d，得到 %v", what, code, err)
	}
}

type remoteTestDevice struct {
	deviceID string
	private  ed25519.PrivateKey
}

func newRemoteTestDevice(id string) remoteTestDevice {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	return remoteTestDevice{deviceID: id, private: private}
}

func (d remoteTestDevice) pk() string {
	return base64.StdEncoding.EncodeToString(d.private.Public().(ed25519.PublicKey))
}

// 远程控制端到端集成测试：真实 Postgres + miniredis。
//
// 节点登记与签名心跳 → 设备登记（主人、号码目标、设备票据）→ 号码目标切换 → 在线上报 →
// 三种目标写法连接（号码解析、无号码设备、注销中账号）→ 票据 / 放行凭证 / TURN 凭据核验 →
// 节点事件（打洞、中继、去重）→ 双方报告 → 举报（建单、禁令、kill 命令、command.done）→
// 封禁与解封 → 改绑与换钥的防接管 → 密码错误暂停 → 限频 → 后台维护（离线、收尾推断、清理）→ 管理端总览与配置。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres?lc_messages=C go test ./internal/service -run TestRemoteControlIntegration
func TestRemoteControlIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(31300)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'remote-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	app := &appdomain.App{ID: appID, AppKey: "remote-test"}
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ('remote-admin', 'x', '远控管理员', FALSE) RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO admin_assignments (admin_id, role_key, appid) VALUES ($1, 'app_operator', $2)`, adminID, appID); err != nil {
		t.Fatal(err)
	}

	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	svc, err := NewRemoteService(zaptest.NewLogger(t), pg, redisrepo.NewRemoteRepository(rdb, "test"),
		config.RemoteControlConfig{DeriveSecret: "jwt-secret"}, "master-key")
	if err != nil {
		t.Fatal(err)
	}
	events := &recordingPublisher{}
	svc.SetEventPublisher(events)
	svc.SetTickets(NewTicketService(zap.NewNop(), pg, nil, nil, nil))
	clock := time.Now().Truncate(time.Millisecond)
	svc.now = func() time.Time { return clock }
	keys, err := remoteticket.ParseJWKS(mustRemoteJSON(t, svc.JWKS()))
	if err != nil {
		t.Fatal(err)
	}
	verifyAt := func() remoteticket.VerifyOptions { return remoteticket.VerifyOptions{Now: clock} }

	// ── 没开通时一律 REMOTE_DISABLED ──
	_, err = svc.RegisterDevice(ctx, RemoteRegisterInput{App: app, DeviceID: "dev-x", Platform: "linux", PK: newRemoteTestDevice("x").pk()})
	wantRemoteCode(t, err, errCodeRemoteDisabled, "没开通远控")
	enabled := true
	if _, err := svc.AdminSaveConfig(ctx, appID, remote.ConfigPatch{Enabled: &enabled}, "tester"); err != nil {
		t.Fatal(err)
	}
	badTTL := 10
	_, err = svc.AdminSaveConfig(ctx, appID, remote.ConfigPatch{TicketTTLSeconds: &badTTL}, "tester")
	wantRemoteCode(t, err, errCodeRemoteInvalidConfig, "票据有效期超范围")
	if cfg, _ := svc.AdminConfig(ctx, appID); !cfg.Enabled || cfg.TicketTTLSeconds != 60 {
		t.Fatalf("部分更新应保留其它字段：%+v", cfg)
	}

	// ── 节点：登记、签名心跳 ──
	rdv, err := svc.AdminCreateNode(ctx, appID, RemoteNodeInput{Kind: "rendezvous", Region: "hk", Name: "会合"}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	rly, err := svc.AdminCreateNode(ctx, appID, RemoteNodeInput{Kind: "relay", Region: "hk"}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if rdv.Node.NodeID != "rdv-hk-1" || rly.Node.NodeID != "rly-hk-1" || rdv.NodeKey == "" {
		t.Fatalf("节点编号 %s / %s", rdv.Node.NodeID, rly.Node.NodeID)
	}
	rly2, err := svc.AdminCreateNode(ctx, appID, RemoteNodeInput{Kind: "relay", Region: "hk"}, "tester")
	if err != nil || rly2.Node.NodeID != "rly-hk-2" {
		t.Fatalf("第二个中继应是 rly-hk-2：%+v %v", rly2, err)
	}
	if _, err := svc.AdminCreateNode(ctx, appID, RemoteNodeInput{Kind: "relay", NodeID: "rly-hk-2"}, "tester"); remoteErrCode(err) != errCodeRemoteNodeIDTaken {
		t.Fatalf("编号重复应回 %d：%v", errCodeRemoteNodeIDTaken, err)
	}
	if err := svc.AdminDeleteNode(ctx, appID, "rly-hk-2"); err != nil {
		t.Fatal(err)
	}

	nodeCall := func(nodeID, keyText, path string, body any) (*remote.Node, []byte, error) {
		raw, _ := json.Marshal(body)
		key, err := remoteticket.ParseNodeKey(keyText)
		if err != nil {
			t.Fatal(err)
		}
		nonceBytes := make([]byte, 16)
		_, _ = rand.Read(nonceBytes)
		nonce := hex.EncodeToString(nonceBytes)
		ts := clock.Unix()
		sig := remoteticket.SignRequest(key, "POST", path, ts, nonce, raw)
		node, err := svc.AuthenticateNode(ctx, RemoteNodeAuth{NodeID: nodeID, Timestamp: strconv.FormatInt(ts, 10), Nonce: nonce,
			Signature: sig, Method: "POST", Path: path, Body: raw})
		return node, raw, err
	}
	heartbeat := func(nodeID, keyText string, hb remote.Heartbeat) *RemoteHeartbeatReply {
		t.Helper()
		node, _, err := nodeCall(nodeID, keyText, "/api/remote/node/heartbeat", hb)
		if err != nil {
			t.Fatalf("%s 心跳认证失败：%v", nodeID, err)
		}
		reply, err := svc.Heartbeat(ctx, node, hb, "203.0.113.9")
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	sendEvents := func(nodeID, keyText string, evs ...map[string]any) *RemoteEventsReply {
		t.Helper()
		node, raw, err := nodeCall(nodeID, keyText, "/api/remote/node/events", map[string]any{"events": evs})
		if err != nil {
			t.Fatalf("%s 事件认证失败：%v", nodeID, err)
		}
		reply, err := svc.Events(ctx, node, raw)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	rdvBeat := remote.Heartbeat{Kind: "rendezvous", Version: "1.0.0", Region: "hk", ServerKey: "rdv-server-key",
		Public: remote.NodePublic{TCP: "rd.example.com:21116", WS: "wss://rd.example.com/ws/id"}, StartedAt: clock.Add(-time.Hour).UnixMilli()}
	rlyBeat := remote.Heartbeat{Kind: "relay", Version: "1.0.0", Region: "hk", CapacityKbps: 1000000,
		Public: remote.NodePublic{TCP: "relay.example.com:21117", WS: "wss://relay.example.com/ws/relay",
			TURNUDP: "relay.example.com:3478", TURNTCP: "relay.example.com:3478", TURNTLS: "relay.example.com:5349"},
		StartedAt: clock.Add(-time.Hour).UnixMilli()}
	reply := heartbeat(rdv.Node.NodeID, rdv.NodeKey, rdvBeat)
	if _, stale := reply.Config["registerRequiresTicket"]; !reply.OK || len(reply.JWKS.Keys) == 0 || reply.Config["maxPairsPerGrant"] != 8 ||
		reply.Config["pairTimeoutSec"] != 30 || stale || reply.ServerTime != clock.UnixMilli() {
		t.Fatalf("心跳回复 %+v", reply)
	}
	heartbeat(rly.Node.NodeID, rly.NodeKey, rlyBeat)

	// 节点认证：签名错、重放、错种类、停用
	if _, err := svc.AuthenticateNode(ctx, RemoteNodeAuth{NodeID: rdv.Node.NodeID, Timestamp: strconv.FormatInt(clock.Unix(), 10),
		Nonce: "00112233445566778899aabbccddeeff", Signature: "bogus", Method: "POST", Path: "/api/remote/node/heartbeat"}); remoteErrCode(err) != errCodeRemoteNodeUnauthorized {
		t.Fatalf("签名错应回 401：%v", err)
	}
	{
		raw, _ := json.Marshal(rdvBeat)
		key, _ := remoteticket.ParseNodeKey(rdv.NodeKey)
		auth := RemoteNodeAuth{NodeID: rdv.Node.NodeID, Timestamp: strconv.FormatInt(clock.Unix(), 10), Nonce: "ffeeddccbbaa99887766554433221100",
			Method: "POST", Path: "/api/remote/node/heartbeat", Body: raw}
		auth.Signature = remoteticket.SignRequest(key, auth.Method, auth.Path, clock.Unix(), auth.Nonce, raw)
		if _, err := svc.AuthenticateNode(ctx, auth); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AuthenticateNode(ctx, auth); remoteErrCode(err) != errCodeRemoteNodeUnauthorized {
			t.Fatalf("重放的 nonce 应回 401：%v", err)
		}
		stale := auth
		stale.Nonce = "0123456789abcdef0123456789abcdef"
		stale.Timestamp = strconv.FormatInt(clock.Add(-301*time.Second).Unix(), 10)
		stale.Signature = remoteticket.SignRequest(key, auth.Method, auth.Path, clock.Add(-301*time.Second).Unix(), stale.Nonce, raw)
		if _, err := svc.AuthenticateNode(ctx, stale); remoteErrCode(err) != errCodeRemoteNodeUnauthorized {
			t.Fatalf("超窗的时间戳应回 401：%v", err)
		}
	}
	if node, _, err := nodeCall(rdv.Node.NodeID, rdv.NodeKey, "/api/remote/node/heartbeat", rlyBeat); err != nil {
		t.Fatal(err)
	} else if _, err := svc.Heartbeat(ctx, node, rlyBeat, ""); remoteErrCode(err) != errCodeRemoteInvalidRequest {
		t.Fatalf("心跳种类不符应回 %d：%v", errCodeRemoteInvalidRequest, err)
	}

	// ── 用户 ──
	alice := insertTestUser(t, ctx, pool, appID, "remote-alice", "0")
	bob := insertTestUser(t, ctx, pool, appID, "remote-bob", "0")
	carol := insertTestUser(t, ctx, pool, appID, "remote-carol", "0")
	numberOf := func(id int64) string {
		var n int64
		if err := pool.QueryRow(ctx, `SELECT number FROM users WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(n, 10)
	}
	session := func(userID int64, device string) *authdomain.Session {
		return &authdomain.Session{AppID: appID, UserID: userID, DeviceID: device}
	}

	// ── 登记：主人、号码目标、设备票据 ──
	laptop := newRemoteTestDevice("alice-laptop")
	desktop := newRemoteTestDevice("alice-desktop")
	kiosk := newRemoteTestDevice("kiosk-anon")
	register := func(userID int64, d remoteTestDevice, ip string, patch remote.SettingsPatch) (*RemoteRegistration, error) {
		return svc.RegisterDevice(ctx, RemoteRegisterInput{App: app, UserID: userID, DeviceID: d.deviceID, IP: ip, Name: d.deviceID,
			Platform: "linux", OS: "Kubuntu 26.10", PK: d.pk(), Capabilities: map[string]any{"kwin": true, "display": "wayland"}, Settings: patch})
	}
	regLaptop, err := register(alice, laptop, "198.51.100.1", remote.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	if !regLaptop.NumberTarget || regLaptop.Owner == nil || regLaptop.Owner.Number != numberOf(alice) || len(regLaptop.Rendezvous) != 1 ||
		regLaptop.Rendezvous[0].Host != "rd.example.com" || regLaptop.Rendezvous[0].Port != 21116 || regLaptop.ServerKey != "rdv-server-key" {
		t.Fatalf("第一台设备的登记结果 %+v", regLaptop)
	}
	if !remote.AcceptableRemoteID(regLaptop.RemoteID) {
		t.Fatalf("设备码 %s 不合规", regLaptop.RemoteID)
	}
	ticket, err := remoteticket.VerifyDevice(regLaptop.DeviceTicket, keys, verifyAt())
	if err != nil {
		t.Fatal(err)
	}
	if ticket.RemoteID != regLaptop.RemoteID || ticket.Device != laptop.deviceID || ticket.Subject != regLaptop.Owner.ID ||
		ticket.PKHash != remoteticket.PKHash(laptop.private.Public().(ed25519.PublicKey)) {
		t.Fatalf("设备票据 %+v", ticket)
	}
	regDesktop, err := register(alice, desktop, "198.51.100.2", remote.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	if regDesktop.NumberTarget {
		t.Fatal("账号的第二台设备默认不是号码目标")
	}
	regKiosk, err := register(0, kiosk, "198.51.100.3", remote.SettingsPatch{})
	if err != nil {
		t.Fatal(err)
	}
	if regKiosk.Owner != nil || regKiosk.NumberTarget {
		t.Fatalf("无主设备 %+v", regKiosk)
	}
	again, err := register(alice, laptop, "198.51.100.1", remote.SettingsPatch{})
	if err != nil || again.RemoteID != regLaptop.RemoteID {
		t.Fatalf("同一设备再登记设备码不变：%v %v", again, err)
	}

	// 号码目标切换
	if _, err := svc.SetNumberTarget(ctx, app, alice, desktop.deviceID); err != nil {
		t.Fatal(err)
	}
	mine, err := svc.MyDevices(ctx, app, alice, laptop.deviceID)
	if err != nil {
		t.Fatal(err)
	}
	if mine.Number != numberOf(alice) || len(mine.Items) != 2 {
		t.Fatalf("我的设备 %+v", mine)
	}
	for _, item := range mine.Items {
		if (item.DeviceID == desktop.deviceID) != item.Settings.NumberTarget {
			t.Fatalf("号码目标应只有台式机：%+v", mine.Items)
		}
		if (item.DeviceID == laptop.deviceID) != item.Current {
			t.Fatal("current 标错")
		}
	}
	if _, err := svc.SetNumberTarget(ctx, app, bob, desktop.deviceID); remoteErrCode(err) != errCodeRemoteDeviceNotFound {
		t.Fatalf("别人的设备不能设为我的号码目标：%v", err)
	}

	// ── 在线上报 ──
	presence := sendEvents(rdv.Node.NodeID, rdv.NodeKey,
		map[string]any{"type": "presence", "rid": regDesktop.RemoteID, "online": true, "ip": "198.51.100.2", "nat": "symmetric", "at": clock.UnixMilli()},
		map[string]any{"type": "presence", "rid": regKiosk.RemoteID, "online": true, "ip": "198.51.100.3", "at": clock.UnixMilli()},
		map[string]any{"type": "presence", "rid": "999999999", "online": true, "at": clock.UnixMilli()},
		map[string]any{"bogus": true},
	)
	if presence.Accepted != 2 || presence.Ignored != 1 || presence.Invalid != 1 {
		t.Fatalf("在线上报 %+v", presence)
	}
	if events.count(remote.EventDevices) == 0 {
		t.Fatal("在线变化应推 remote.devices")
	}
	dup := sendEvents(rdv.Node.NodeID, rdv.NodeKey,
		map[string]any{"type": "presence", "rid": regDesktop.RemoteID, "online": true, "ip": "198.51.100.2", "nat": "symmetric", "at": clock.UnixMilli()})
	if dup.Duplicates != 1 {
		t.Fatalf("重发的事件应按去重键跳过：%+v", dup)
	}

	// ── 连接：远航号码 → 号码目标设备 ──
	conn, err := svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc", IP: "203.0.113.20",
		Target: RemoteConnectTarget{Number: numberOf(alice)}})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Target.By != remote.TargetByNumber || conn.Target.RemoteID != regDesktop.RemoteID || !conn.Target.Online || conn.SameAccount ||
		conn.Passwordless || conn.Route != remote.RouteAuto || conn.Relay == nil || conn.Relay.Node != rly.Node.NodeID {
		t.Fatalf("号码连接 %+v", conn)
	}
	claims, err := remoteticket.VerifyConnect(conn.Ticket, keys, remoteticket.AudiencePeer, verifyAt())
	if err != nil {
		t.Fatal(err)
	}
	if claims.Session != conn.SID || claims.TargetRemoteID != regDesktop.RemoteID || claims.TargetDevice != desktop.deviceID ||
		claims.ControllerDevice != "bob-pc" || claims.Number != numberOf(bob) || claims.Own || claims.Relay == nil ||
		claims.Relay.Grant != conn.Relay.Grant || len(claims.Permissions) != len(remote.KnownPermissions) {
		t.Fatalf("连接票据 %+v", claims)
	}
	grant, err := remoteticket.VerifyRelay(conn.Relay.Grant, keys, rly.Node.NodeID, verifyAt())
	if err != nil || grant.Session != conn.SID || grant.MaxPairs != 8 || grant.Kbps != 0 {
		t.Fatalf("放行凭证 %+v %v", grant, err)
	}
	if len(conn.ICEServers) != 4 || conn.ICEServers[0] != "stun:relay.example.com:3478" {
		t.Fatalf("ICE 配置 %v", conn.ICEServers)
	}
	if len(claims.ICE) != len(conn.ICEServers) || claims.ICE[1] != conn.ICEServers[1] {
		t.Fatalf("连接票据的 ice 应与回复的 iceServers 相同：%v", claims.ICE)
	}
	turnURL, _ := url.Parse(conn.ICEServers[1])
	turnPass, _ := turnURL.User.Password()
	nodeKey, _ := remoteticket.ParseNodeKey(rly.NodeKey)
	if turnPass != remoteticket.TURNPassword(remoteticket.TURNSecret(nodeKey), turnURL.User.Username()) {
		t.Fatal("TURN 密码应能由节点密钥算出")
	}

	// 设备号连接只认我的设备
	own, err := svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(alice, laptop.deviceID), DeviceID: laptop.deviceID,
		Target: RemoteConnectTarget{DeviceID: desktop.deviceID}, Route: "p2p"})
	if err != nil {
		t.Fatal(err)
	}
	if !own.SameAccount || !own.Passwordless || own.Relay != nil || own.Route != remote.RouteP2P || own.Target.By != remote.TargetByDeviceID {
		t.Fatalf("同账号 p2p 连接 %+v", own)
	}
	if ownClaims, err := remoteticket.VerifyConnect(own.Ticket, keys, remoteticket.AudienceRendezvous, verifyAt()); err != nil || ownClaims.ICE != nil || ownClaims.Relay != nil {
		t.Fatalf("p2p 的票据不带 ice 与 rly：%+v %v", ownClaims, err)
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{DeviceID: desktop.deviceID}})
	wantRemoteCode(t, err, errCodeRemoteDeviceNotFound, "按设备号连别人的设备")
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: "98765432109"}})
	wantRemoteCode(t, err, errCodeRemoteNumberNotFound, "不存在的号码")
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: numberOf(carol)}})
	wantRemoteCode(t, err, errCodeRemoteNumberNoDevice, "没有设备的账号")
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: numberOf(alice), RemoteID: regKiosk.RemoteID}})
	wantRemoteCode(t, err, errCodeRemoteInvalidRequest, "目标给了两种写法")

	// carol：两台开启被远控、没有号码目标 → 无设备；关掉一台 → 用剩下那台
	carolA, carolB := newRemoteTestDevice("carol-a"), newRemoteTestDevice("carol-b")
	off := false
	if _, err := register(carol, carolA, "198.51.100.30", remote.SettingsPatch{NumberTarget: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := register(carol, carolB, "198.51.100.31", remote.SettingsPatch{}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: numberOf(carol)}})
	wantRemoteCode(t, err, errCodeRemoteNumberNoDevice, "两台开启、没有号码目标")
	if _, err := register(carol, carolB, "198.51.100.31", remote.SettingsPatch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	viaNumber, err := svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: numberOf(carol)}})
	if err != nil || viaNumber.Target.DeviceID != carolA.deviceID {
		t.Fatalf("只剩一台开启时用它：%+v %v", viaNumber, err)
	}
	// 注销中的账号按号码查不到
	if _, err := pool.Exec(ctx, `INSERT INTO account_deletion_requests (appid, user_id, mode, status, scheduled_at)
VALUES ($1, $2, 'cooling', 'scheduled', NOW() + INTERVAL '7 days')`, appID, carol); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{Number: numberOf(carol)}})
	wantRemoteCode(t, err, errCodeRemoteNumberNotFound, "注销中的账号")

	// ── 节点事件推进会话 ──
	// 节点口径：relay.usage 按 uuid 报增量，关闭前补一条剩余增量；relay.close 报这条连接的累计
	sessionEvents := sendEvents(rly.Node.NodeID, rly.NodeKey,
		map[string]any{"type": "relay.open", "sid": conn.SID, "uuid": "u1", "via": "tcp", "kbps": 0, "at": clock.UnixMilli()},
		map[string]any{"type": "relay.open", "sid": conn.SID, "uuid": "t1", "via": "turn", "kbps": 0, "at": clock.UnixMilli() + 1},
		map[string]any{"type": "relay.usage", "sid": conn.SID, "uuid": "u1", "bytesUp": 1000, "bytesDown": 2000, "at": clock.Add(time.Minute).UnixMilli()},
		map[string]any{"type": "relay.usage", "sid": conn.SID, "uuid": "t1", "bytesUp": 100, "bytesDown": 200, "at": clock.Add(time.Minute).UnixMilli() + 1},
		map[string]any{"type": "relay.usage", "sid": conn.SID, "uuid": "u1", "bytesUp": 500, "bytesDown": 500, "at": clock.Add(89 * time.Second).UnixMilli()},
		map[string]any{"type": "relay.close", "sid": conn.SID, "uuid": "u1", "via": "tcp", "bytesUp": 1500, "bytesDown": 2500,
			"durationMs": 90000, "reason": "closed", "at": clock.Add(90 * time.Second).UnixMilli()},
	)
	if sessionEvents.Accepted != 6 {
		t.Fatalf("中继事件 %+v", sessionEvents)
	}
	stored, err := pg.GetRemoteSession(ctx, appID, conn.SID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != remote.SessionActive || stored.RelayPairsOpen != 1 || stored.RelayBytesUp != 1600 || stored.RelayBytesDown != 2700 ||
		len(stored.RelayPairs) != 2 || stored.RelayUsedNode != rly.Node.NodeID || stored.StartedAt == nil {
		t.Fatalf("中继事件后的会话 %+v", stored)
	}
	// TURN 分配关闭时报的累计与增量之和相同：不重复计
	sendEvents(rly.Node.NodeID, rly.NodeKey, map[string]any{"type": "relay.close", "sid": conn.SID, "uuid": "t1", "via": "turn",
		"bytesUp": 100, "bytesDown": 200, "durationMs": 90000, "reason": "closed", "at": clock.Add(91 * time.Second).UnixMilli()})
	stored, _ = pg.GetRemoteSession(ctx, appID, conn.SID)
	if stored.RelayPairsOpen != 0 || stored.RelayBytesUp != 1600 || stored.RelayBytesDown != 2700 {
		t.Fatalf("关闭后的中继流量 %+v", stored)
	}
	if events.count(remote.EventSession) == 0 {
		t.Fatal("会话开始应推 remote.session")
	}

	// ── 双方报告 ──
	_, err = svc.ReportSession(ctx, app, RemoteCaller{DeviceID: "stranger"}, conn.SID, RemoteReportInput{Role: "target"})
	wantRemoteCode(t, err, errCodeRemoteSessionNotFound, "不相干的设备报告")
	view, err := svc.ReportSession(ctx, app, RemoteCaller{DeviceID: desktop.deviceID}, conn.SID, RemoteReportInput{
		Role: "target", Path: "relay_tcp", StartedAt: clock.UnixMilli(), EndedAt: clock.Add(90 * time.Second).UnixMilli(),
		EndReason: "peer_closed", AuthFailures: 2})
	if err != nil {
		t.Fatal(err)
	}
	if view.State != remote.SessionEnded || view.Path != "relay_tcp" || view.DurationSec != 90 {
		t.Fatalf("被控端报告后 %+v", view)
	}
	if _, err := svc.ReportSession(ctx, app, RemoteCaller{UserID: bob}, conn.SID, RemoteReportInput{Role: "controller", Path: "relay_tcp",
		EndedAt: clock.Add(100 * time.Second).UnixMilli(), EndReason: "closed", AuthFailures: 1}); err != nil {
		t.Fatal(err)
	}
	stored, _ = pg.GetRemoteSession(ctx, appID, conn.SID)
	if stored.EndedBy != remote.EndedByReport || stored.AuthFailures != 2 || !stored.EndedAt.Equal(clock.Add(100*time.Second)) {
		t.Fatalf("双方报告合并 %+v", stored)
	}
	list, total, err := svc.MySessions(ctx, app, bob, "controller", 1, 20, nil)
	if err != nil || total != 2 || list[0].Role != remote.RoleController {
		t.Fatalf("我发起的会话 %d %+v %v", total, list, err)
	}
	targetList, targetTotal, err := svc.MySessions(ctx, app, alice, "target", 1, 20, nil)
	if err != nil || targetTotal < 1 || targetList[len(targetList)-1].Peer.Number != numberOf(bob) {
		t.Fatalf("连入我设备的会话 %d %+v %v", targetTotal, targetList, err)
	}

	// ── 举报：建单、禁令、断开 ──
	kioskConn, err := svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{RemoteID: remote.FormatRemoteID(regKiosk.RemoteID)}})
	if err != nil {
		t.Fatal(err)
	}
	if kioskConn.Target.By != remote.TargetByRemoteID || kioskConn.SameAccount {
		t.Fatalf("设备码连接 %+v", kioskConn)
	}
	abuse, err := svc.ReportAbuse(ctx, app, RemoteCaller{DeviceID: kiosk.deviceID}, kioskConn.SID, RemoteAbuseInput{Reason: "fraud", Detail: "冒充客服"})
	if err != nil {
		t.Fatal(err)
	}
	if abuse.TicketNo == "" || abuse.BlockedUntil <= clock.UnixMilli() || !abuse.Terminated {
		t.Fatalf("举报结果 %+v", abuse)
	}
	var ticketKind, requesterType string
	if err := pool.QueryRow(ctx, `SELECT kind, requester_type FROM tickets WHERE ticket_no = $1`, abuse.TicketNo).Scan(&ticketKind, &requesterType); err != nil {
		t.Fatal(err)
	}
	if ticketKind != "ticket" || requesterType != "admin" {
		t.Fatalf("无主设备的举报应以管理员代建内部工单：%s / %s", ticketKind, requesterType)
	}
	again2, err := svc.ReportAbuse(ctx, app, RemoteCaller{DeviceID: kiosk.deviceID}, kioskConn.SID, RemoteAbuseInput{Reason: "fraud"})
	if err != nil || again2.TicketNo != abuse.TicketNo {
		t.Fatalf("重复举报不重复建单：%+v %v", again2, err)
	}
	if events.count(remote.EventTerminate) == 0 {
		t.Fatal("举报应推 remote.terminate")
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{RemoteID: regKiosk.RemoteID}})
	wantRemoteCode(t, err, errCodeRemoteBlocked, "被举报后再连")
	hb := heartbeat(rly.Node.NodeID, rly.NodeKey, rlyBeat)
	var killID string
	for _, c := range hb.Commands {
		if c["type"] == "kill" && c["sid"] == kioskConn.SID {
			killID, _ = c["id"].(string)
		}
	}
	if killID == "" {
		t.Fatalf("心跳应带下 kill：%+v", hb.Commands)
	}
	sendEvents(rly.Node.NodeID, rly.NodeKey, map[string]any{"type": "command.done", "id": killID, "ok": true})
	for _, c := range heartbeat(rly.Node.NodeID, rly.NodeKey, rlyBeat).Commands {
		if c["id"] == killID {
			t.Fatal("执行完的命令不再下发")
		}
	}

	// ── 封禁设备码：block 下发给节点，连接拒绝；节点重启后补发 ──
	if _, err := svc.AdminBanDevice(ctx, appID, regDesktop.RemoteID, 60, "测试封禁", "tester"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(bob, "bob-pc"), DeviceID: "bob-pc",
		Target: RemoteConnectTarget{RemoteID: regDesktop.RemoteID}})
	wantRemoteCode(t, err, errCodeRemoteBlocked, "封禁的设备码")
	blocked := false
	for _, c := range heartbeat(rdv.Node.NodeID, rdv.NodeKey, rdvBeat).Commands {
		if c["type"] == "block" && c["rid"] == regDesktop.RemoteID {
			blocked = true
			sendEvents(rdv.Node.NodeID, rdv.NodeKey, map[string]any{"type": "command.done", "id": c["id"]})
		}
	}
	if !blocked {
		t.Fatal("封禁应下发 block 给会合节点")
	}
	restartBeat := rdvBeat
	restartBeat.StartedAt = clock.UnixMilli()
	heartbeat(rdv.Node.NodeID, rdv.NodeKey, restartBeat) // 记下新的启动时间，补发排进队列
	reissued := false
	for _, c := range heartbeat(rdv.Node.NodeID, rdv.NodeKey, restartBeat).Commands {
		if c["type"] == "block" && c["rid"] == regDesktop.RemoteID {
			reissued = true
		}
	}
	if !reissued {
		t.Fatal("节点重启后应补发仍有效的封禁")
	}
	if _, err := svc.AdminUnbanDevice(ctx, appID, regDesktop.RemoteID); err != nil {
		t.Fatal(err)
	}

	// ── 防接管：改绑要设备证明或同一 IP；换钥要主人 ──
	_, err = svc.RegisterDevice(ctx, RemoteRegisterInput{App: app, UserID: bob, DeviceID: desktop.deviceID, IP: "203.0.113.66",
		Platform: "linux", PK: desktop.pk()})
	wantRemoteCode(t, err, errCodeRemoteProofRequired, "别的账号拿着设备号改绑")
	_, err = svc.RegisterDevice(ctx, RemoteRegisterInput{App: app, DeviceID: desktop.deviceID, IP: "198.51.100.2",
		Platform: "linux", PK: newRemoteTestDevice("evil").pk()})
	wantRemoteCode(t, err, errCodeRemoteInvalidPK, "未登录给有主设备换钥")
	ts := clock.UnixMilli()
	rebound, err := svc.RegisterDevice(ctx, RemoteRegisterInput{App: app, UserID: bob, DeviceID: desktop.deviceID, IP: "203.0.113.66",
		Platform: "linux", PK: desktop.pk(), ProofTS: ts, ProofSig: remoteticket.SignDeviceProof(desktop.private, app.AppKey, desktop.deviceID, ts)})
	if err != nil {
		t.Fatal(err)
	}
	if rebound.Owner == nil || rebound.Owner.Number != numberOf(bob) || !rebound.NumberTarget {
		t.Fatalf("带设备证明改绑后 %+v", rebound)
	}
	aliceNow, _ := svc.MyDevices(ctx, app, alice, "")
	if len(aliceNow.Items) != 1 || !aliceNow.Items[0].Settings.NumberTarget || aliceNow.Items[0].DeviceID != laptop.deviceID {
		t.Fatalf("改绑走了号码目标设备，原主人剩下的那台应接任：%+v", aliceNow.Items)
	}
	if _, err := register(alice, laptop, "198.51.100.1", remote.SettingsPatch{}); err != nil {
		t.Fatal(err)
	}
	newLaptop := remoteTestDevice{deviceID: laptop.deviceID, private: newRemoteTestDevice("x").private}
	if _, err := register(alice, newLaptop, "198.51.100.1", remote.SettingsPatch{}); err != nil {
		t.Fatalf("主人登录后可以换钥：%v", err)
	}
	if err := svc.UnbindDevice(ctx, app, alice, laptop.deviceID); err != nil {
		t.Fatal(err)
	}
	if left, _ := svc.MyDevices(ctx, app, alice, ""); len(left.Items) != 0 {
		t.Fatalf("解绑后我的设备应为空：%+v", left.Items)
	}

	// ── 密码错误过多暂停签发 ──
	failing, err := svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(alice, "alice-phone"), DeviceID: "alice-phone",
		Target: RemoteConnectTarget{RemoteID: rebound.RemoteID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReportSession(ctx, app, RemoteCaller{UserID: alice}, failing.SID, RemoteReportInput{Role: "controller",
		EndedAt: clock.UnixMilli(), EndReason: "wrong_password", AuthFailures: 21}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(alice, "alice-phone"), DeviceID: "alice-phone",
		Target: RemoteConnectTarget{RemoteID: rebound.RemoteID}})
	wantRemoteCode(t, err, errCodeRemoteBlocked, "一小时内密码错误超过 20 次")

	// ── 限频：每分钟上限 ──
	perMinute := 2
	if _, err := svc.AdminSaveConfig(ctx, appID, remote.ConfigPatch{RateLimit: &remote.RateLimitPatch{PerMinute: &perMinute}}, "tester"); err != nil {
		t.Fatal(err)
	}
	mr.FlushAll()
	for i := 0; i < 3; i++ {
		_, err = svc.Connect(ctx, RemoteConnectInput{App: app, Session: session(carol, "carol-phone"), DeviceID: "carol-phone",
			Target: RemoteConnectTarget{RemoteID: "135792468"}})
	}
	wantRemoteCode(t, err, errCodeRemoteRateLimited, "超过每分钟上限（查不到的目标也计数）")

	// ── 管理端总览 ──
	overview, err := svc.AdminOverview(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	if overview.Devices < 4 || overview.TodaySessions < 5 || overview.ActiveBlocks != 1 || overview.OnlineNodes != 2 || overview.TodayRelayBytes != 4300 {
		t.Fatalf("总览 %+v", overview.RemoteOverview)
	}

	// ── 后台维护：节点不再心跳 → 设备离线；没连上的会话收尾；过期禁令清理 ──
	clock = clock.Add(2 * time.Hour)
	svc.Maintain(ctx)
	if d, _ := pg.GetRemoteDeviceByRemoteID(ctx, appID, regKiosk.RemoteID); d == nil || d.Presence || d.Online(clock) {
		t.Fatalf("会合节点 90 秒没心跳，设备应记为离线：%+v", d)
	}
	stuck, _ := pg.GetRemoteSession(ctx, appID, viaNumber.SID)
	if stuck.State != remote.SessionEnded || stuck.EndedBy != remote.EndedByInferred || stuck.EndReason != "expired" {
		t.Fatalf("没连上的会话应按过期收尾：%+v", stuck)
	}
	clock = clock.Add(8 * 24 * time.Hour)
	svc.lastCleanup = time.Time{}
	svc.Maintain(ctx)
	blocks, blockTotal, err := svc.AdminBlocks(ctx, appID, 1, 20)
	if err != nil || blockTotal != 0 || len(blocks) != 0 {
		t.Fatalf("过期禁令应清理：%d %v", blockTotal, err)
	}
	if overview, _ := svc.AdminOverview(ctx, appID); overview.ActiveSessions != 0 || overview.OnlineDevices != 0 || overview.OnlineNodes != 0 {
		t.Fatalf("维护之后 %+v", overview.RemoteOverview)
	}
	detail, err := svc.AdminSession(ctx, appID, conn.SID)
	if err != nil || len(detail.Events) != 7 || detail.Controller == nil || detail.Controller.UserID != bob {
		t.Fatalf("会话详情 %+v %v", detail, err)
	}
	devices, devicesTotal, err := svc.AdminDevices(ctx, appID, RemoteAdminDeviceQuery{Keyword: numberOf(bob)})
	if err != nil || devicesTotal != 1 || devices[0].DeviceID != desktop.deviceID {
		t.Fatalf("按主人号码搜设备：%d %+v %v", devicesTotal, devices, err)
	}
}

func mustRemoteJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
