package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"aegis/internal/cluster"
	"aegis/internal/config"
	appdomain "aegis/internal/domain/app"
	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
)

// 远程控制（docs/remote-control.md，契约 Voyage 仓库 remote/docs/protocol.md）。
//
// Aegis 做所有判断：谁能连谁、是否免密、走哪条路、用哪个中继节点、限速多少，结论签成凭证（pkg/remoteticket）。
// 会合服务、中继节点、被控端引擎只持有公钥，运行时不回头问 Aegis；节点用节点密钥签名调节点接口，
// 心跳拿 JWKS 与命令，事件至少一次上报、这里按去重键只入库一次。
//
//	remote_device_service.go   4.1 登记本机、4.2 我的设备（含号码目标）
//	remote_connect_service.go  4.3 发起连接：判定顺序、节点选择、限速档位、签票
//	remote_session_service.go  4.4 会话报告、记录、举报
//	remote_node_service.go     5.x 节点认证、心跳、事件
//	remote_admin_service.go    管理端：总览、设备、会话、节点、配置、禁令
//	remote_maintenance.go      后台：节点离线、会话收尾、过期清理

// 远控的错误码：独立号段 42330–42349（docs/remote-control.md#错误码）。
const (
	errCodeRemoteDisabled            = 42330 // 403 应用没开通远控
	errCodeRemoteDeviceNotFound      = 42331 // 404 设备不存在（或不是我的）
	errCodeRemoteNumberNotFound      = 42332 // 404 号码不存在、已换掉，或账号注销中
	errCodeRemoteNumberNoDevice      = 42333 // 404 对方没有可用号码连接的设备
	errCodeRemoteDeviceDisabled      = 42334 // 403 目标关了被远控
	errCodeRemoteOtherAccountsDenied = 42335 // 403 目标不允许其他账号连接
	errCodeRemoteRelayDenied         = 42336 // 403 目标或应用不允许中继
	errCodeRemoteRateLimited         = 42337 // 429 发起太频繁
	errCodeRemoteBlocked             = 42338 // 403 风控、举报禁令、封禁或密码错误过多
	errCodeRemoteNoNode              = 42339 // 503 没有可用的会合服务或中继节点
	errCodeRemoteInvalidPK           = 42340 // 422 设备公钥不合法，或不允许在这里换钥
	errCodeRemoteSessionNotFound     = 42341 // 404 会话不存在或不属于你
	errCodeRemoteInvalidDevice       = 42342 // 422 设备号缺失或格式不对
	errCodeRemoteInvalidRequest      = 42343 // 422 目标、路线、种类、平台或报告不合法
	errCodeRemoteProofRequired       = 42344 // 403 改绑主人需要设备持钥证明
	errCodeRemoteLoginRequired       = 42345 // 401 应用不允许未登录登记被控设备
	errCodeRemoteNodeNotFound        = 42346 // 404 节点不存在
	errCodeRemoteNodeIDTaken         = 42347 // 409 节点编号已被占用
	errCodeRemoteNodeUnauthorized    = 42348 // 401 节点认证失败
	errCodeRemoteInvalidConfig       = 42349 // 422 远控配置不合法
)

// 维护节奏与上限。
const (
	remoteMaintainEvery  = 30 * time.Second
	remoteCleanupEvery   = 10 * time.Minute
	remoteBatch          = 500
	remoteCommandsPerHB  = 100
	remoteEventsPerBatch = 500
	remoteDeviceReports  = 120 // 只凭设备号的报告：每台每小时
	remoteGeoTimeout     = 1500 * time.Millisecond
	remoteSessionGrace   = 5 * time.Minute
)

// RemoteService 远程控制。
type RemoteService struct {
	log       *zap.Logger
	pg        *pgrepo.Repository
	counters  *redisrepo.RemoteRepository
	signer    *remoteticket.Signer
	nodeKey   []byte
	retention time.Duration

	risk      *RiskService
	locations *LocationService
	tickets   *TicketService
	events    UserEventPublisher

	maintainTask clusterTask
	closeCh      chan struct{}
	closeOnce    sync.Once
	lastCleanup  time.Time
	now          func() time.Time
}

// NewRemoteService 创建远控服务。签名钥匙取 REMOTE_TICKET_KEYS，没配时从 JWT_SECRET 派生；
// 节点密钥用主密钥派生的钥匙加密保存。
func NewRemoteService(log *zap.Logger, pg *pgrepo.Repository, counters *redisrepo.RemoteRepository, cfg config.RemoteControlConfig, masterKey string) (*RemoteService, error) {
	if log == nil {
		log = zap.NewNop()
	}
	keys, err := remoteticket.ParseSeeds(cfg.TicketKeys)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		seed, err := remoteticket.DeriveSeed(cfg.DeriveSecret)
		if err != nil {
			return nil, err
		}
		key, err := remoteticket.KeyFromSeed(seed)
		if err != nil {
			return nil, err
		}
		keys = []remoteticket.Key{key}
	}
	signer, err := remoteticket.NewSigner(keys)
	if err != nil {
		return nil, err
	}
	// 主密钥按用途派生，与其它模块的密文钥匙互不复用。
	nodeKey := sha256.Sum256([]byte("aegis.remote.node-key\x00" + masterKey))
	retention := cfg.EventRetention
	if retention <= 0 {
		retention = 30 * 24 * time.Hour
	}
	return &RemoteService{
		log: log.Named("remote"), pg: pg, counters: counters, signer: signer, nodeKey: nodeKey[:], retention: retention,
		closeCh: make(chan struct{}), now: time.Now,
	}, nil
}

// SetRisk 接上风控（场景 remote_connect）；没有时不评估。
func (s *RemoteService) SetRisk(risk *RiskService) { s.risk = risk }

// SetLocations 接上 GeoIP（节点就近与会话地点）；没有时不就近。
func (s *RemoteService) SetLocations(locations *LocationService) { s.locations = locations }

// SetTickets 接上服务台（举报建单）。
func (s *RemoteService) SetTickets(tickets *TicketService) { s.tickets = tickets }

// SetEventPublisher 接上实时推送（remote.devices / remote.session / remote.terminate）。
func (s *RemoteService) SetEventPublisher(publisher UserEventPublisher) { s.events = publisher }

// SetCluster 多副本下后台维护只由一个实例执行。
func (s *RemoteService) SetCluster(c *cluster.Cluster) { s.maintainTask.bind(c, "remote.maintain") }

// JWKS 票据公钥（含轮换中的旧钥）。
func (s *RemoteService) JWKS() remoteticket.JWKS { return s.signer.JWKS() }

func (s *RemoteService) clock() time.Time { return s.now() }

// ── 配置 ──

func (s *RemoteService) config(ctx context.Context, appID int64) (remote.Config, error) {
	cfg, _, err := s.pg.GetRemoteConfig(ctx, appID)
	return cfg, err
}

// enabledConfig 应用开通了远控时的配置，否则 REMOTE_DISABLED。
func (s *RemoteService) enabledConfig(ctx context.Context, app *appdomain.App) (remote.Config, error) {
	if app == nil {
		return remote.Config{}, remoteDisabled()
	}
	cfg, err := s.config(ctx, app.ID)
	if err != nil {
		return cfg, err
	}
	if !cfg.Enabled {
		return cfg, remoteDisabled()
	}
	return cfg, nil
}

// ── 错误 ──

func remoteDisabled() error {
	return apperrors.New(errCodeRemoteDisabled, http.StatusForbidden, "远程控制暂未开放")
}

func remoteInvalid(message string) error {
	return apperrors.New(errCodeRemoteInvalidRequest, http.StatusUnprocessableEntity, message)
}

func remoteDeviceNotFound() error {
	return apperrors.New(errCodeRemoteDeviceNotFound, http.StatusNotFound, "设备不存在")
}

func remoteSessionNotFound() error {
	return apperrors.New(errCodeRemoteSessionNotFound, http.StatusNotFound, "会话不存在")
}

func remoteBlocked(message string) error {
	return apperrors.New(errCodeRemoteBlocked, http.StatusForbidden, message)
}

func remoteRateLimited() error {
	return apperrors.New(errCodeRemoteRateLimited, http.StatusTooManyRequests, "发起连接过于频繁，请稍后再试")
}

func remoteNoNode() error {
	return apperrors.New(errCodeRemoteNoNode, http.StatusServiceUnavailable, "远程控制服务暂不可用，请稍后再试")
}

// translateRemote 仓储的哨兵错误 → 业务错误码。
func translateRemote(err error) error {
	switch {
	case errors.Is(err, pgrepo.ErrRemoteDeviceNotFound):
		return remoteDeviceNotFound()
	case errors.Is(err, pgrepo.ErrRemoteSessionNotFound):
		return remoteSessionNotFound()
	case errors.Is(err, pgrepo.ErrRemoteNodeNotFound):
		return apperrors.New(errCodeRemoteNodeNotFound, http.StatusNotFound, "节点不存在")
	case errors.Is(err, pgrepo.ErrRemoteNodeIDTaken):
		return apperrors.New(errCodeRemoteNodeIDTaken, http.StatusConflict, "节点编号已被占用")
	case errors.Is(err, remote.ErrInvalidConfig):
		return apperrors.New(errCodeRemoteInvalidConfig, http.StatusUnprocessableEntity, strings.TrimPrefix(err.Error(), remote.ErrInvalidConfig.Error()+": "))
	}
	return err
}

// ── 实时事件 ──

func (s *RemoteService) publish(ctx context.Context, appID, userID int64, eventType string, data map[string]any) {
	if s.events == nil || appID <= 0 || userID <= 0 {
		return
	}
	if err := s.events.PublishUserEvent(context.WithoutCancel(ctx), appID, userID, eventType, data); err != nil {
		s.log.Debug("远控实时事件推送失败", zap.String("type", eventType), zap.Error(err))
	}
}

// publishDevices remote.devices：刷新「我的设备」。
func (s *RemoteService) publishDevices(ctx context.Context, appID, ownerID int64, deviceID, change string) {
	s.publish(ctx, appID, ownerID, remote.EventDevices, map[string]any{"deviceId": deviceID, "change": change})
}

func (s *RemoteService) publishTouched(ctx context.Context, appID int64, touched []pgrepo.RemoteDeviceTouch) {
	for _, t := range touched {
		s.publishDevices(ctx, appID, t.OwnerUserID, t.DeviceID, remote.DeviceUpdated)
	}
}

// publishTerminate remote.terminate：推给会话双方（控制者与被控端主人）的全部在线连接，客户端按 sid 判断是不是自己的。
func (s *RemoteService) publishTerminate(ctx context.Context, session remote.Session, reason string) {
	data := map[string]any{"sid": session.SID, "reason": reason}
	for _, uid := range sessionUsers(session) {
		s.publish(ctx, session.AppID, uid, remote.EventTerminate, data)
	}
}

func sessionUsers(session remote.Session) []int64 {
	var out []int64
	if session.ControllerUserID != nil && *session.ControllerUserID > 0 {
		out = append(out, *session.ControllerUserID)
	}
	if session.TargetOwnerUserID != nil && *session.TargetOwnerUserID > 0 &&
		(len(out) == 0 || out[0] != *session.TargetOwnerUserID) {
		out = append(out, *session.TargetOwnerUserID)
	}
	return out
}

// publishSession remote.session：会话开始 / 结束，推给被控端主人（role=target，peer 是控制者）
// 与控制者（role=controller，peer 是被控端主人或设备），同账号的其他设备据此提示「你的某台设备正在被远控」。
func (s *RemoteService) publishSession(ctx context.Context, session remote.Session, state string) {
	if s.events == nil {
		return
	}
	ids := []int64{}
	if session.ControllerUserID != nil {
		ids = append(ids, *session.ControllerUserID)
	}
	if session.TargetOwnerUserID != nil {
		ids = append(ids, *session.TargetOwnerUserID)
	}
	users, err := s.pg.GetRemoteUsers(ctx, session.AppID, ids)
	if err != nil {
		s.log.Debug("远控会话事件取用户失败", zap.Error(err))
		users = map[int64]pgrepo.RemoteUser{}
	}
	peerOf := func(id *int64) map[string]any {
		if id == nil {
			return map[string]any{"nick": session.TargetName, "num": ""}
		}
		u := users[*id]
		return map[string]any{"nick": remoteDisplayName(u), "num": remoteNumber(u.Number)}
	}
	if session.TargetOwnerUserID != nil {
		s.publish(ctx, session.AppID, *session.TargetOwnerUserID, remote.EventSession, map[string]any{
			"sid": session.SID, "deviceId": session.TargetDeviceID, "role": remote.RoleTarget, "state": state,
			"peer": peerOf(session.ControllerUserID),
		})
	}
	if session.ControllerUserID != nil && (session.TargetOwnerUserID == nil || *session.TargetOwnerUserID != *session.ControllerUserID) {
		peer := peerOf(session.TargetOwnerUserID)
		if session.TargetOwnerUserID == nil {
			peer = map[string]any{"nick": session.TargetName, "num": ""}
		}
		s.publish(ctx, session.AppID, *session.ControllerUserID, remote.EventSession, map[string]any{
			"sid": session.SID, "deviceId": session.ControllerDeviceID, "role": remote.RoleController, "state": state, "peer": peer,
		})
	}
}

// ── 展示 ──

func remoteDisplayName(u pgrepo.RemoteUser) string {
	if name := strings.TrimSpace(u.Nickname); name != "" {
		return name
	}
	return maskListenAccount(u.Account)
}

func remoteNumber(n int64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func remotePublicID(id int64) string {
	if id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func millis(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	v := t.UnixMilli()
	return &v
}

// regionOf GeoIP → 地区键（只读缓存优先，限时远程解析；解析不了时为空，不参与就近）。
func (s *RemoteService) regionOf(ctx context.Context, ip string) (string, string) {
	if s.locations == nil || strings.TrimSpace(ip) == "" {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, remoteGeoTimeout)
	defer cancel()
	loc := s.locations.Resolve(ctx, ip)
	if loc.IsPrivate {
		return "", "局域网"
	}
	label := strings.TrimSpace(loc.Location)
	if label == "" {
		label = strings.TrimSpace(strings.Join(nonEmpty(loc.Country, loc.Region, loc.City), " "))
	}
	return remote.RegionFromLocation(loc.CountryCode, loc.Country, loc.Region), truncateRunes(strings.TrimSpace(label), 128)
}

// ── 节点密钥 ──

func (s *RemoteService) sealNodeKey(text string) (string, error) {
	return encryptSecret(s.nodeKey, text)
}

// nodeKeyBytes 解开一个节点的密钥（32 字节原始值）。
func (s *RemoteService) nodeKeyBytes(node remote.Node) ([]byte, error) {
	text, err := decryptSecret(s.nodeKey, node.KeyCipher)
	if err != nil {
		return nil, err
	}
	return remoteticket.ParseNodeKey(text)
}
