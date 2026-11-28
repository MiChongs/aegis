package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/remoteticket"
)

// 节点接口（protocol.md 第 5 节）：会合服务与中继节点共用，不带应用前缀。
//
// 认证：X-Remote-Node / X-Remote-Timestamp（±300 秒）/ X-Remote-Nonce（300 秒内不重复）/ X-Remote-Signature
// （HMAC-SHA256，密钥是解码后的 32 字节节点密钥）。停用、签名不对、超窗、重放一律 401，节点退避重试。
// nonce 存 Redis；Redis 不可用时只靠签名与时间窗放行（心跳是幂等的，事件按去重键入库，重放无害）并记日志。

func newRemoteCommandID() string { return remoteticket.NewID() }

func remoteNodeUnauthorized() error {
	return apperrors.New(errCodeRemoteNodeUnauthorized, http.StatusUnauthorized, "节点认证失败")
}

// RemoteNodeAuth 节点请求的认证材料（原样取自请求头与请求体）。
type RemoteNodeAuth struct {
	NodeID    string
	Timestamp string
	Nonce     string
	Signature string
	Method    string
	Path      string
	Body      []byte
}

// AuthenticateNode 校验节点签名，返回节点。
func (s *RemoteService) AuthenticateNode(ctx context.Context, auth RemoteNodeAuth) (*remote.Node, error) {
	nodeID := strings.TrimSpace(auth.NodeID)
	if nodeID == "" || len(nodeID) > 64 {
		return nil, remoteNodeUnauthorized()
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(auth.Timestamp), 10, 64)
	now := s.clock()
	if err != nil || !remoteticket.TimestampFresh(ts, now) || !remoteticket.ValidNonce(auth.Nonce) {
		return nil, remoteNodeUnauthorized()
	}
	node, err := s.pg.GetRemoteNodeByNodeID(ctx, nodeID)
	if errors.Is(err, pgrepo.ErrRemoteNodeNotFound) {
		return nil, remoteNodeUnauthorized()
	}
	if err != nil {
		return nil, err
	}
	if !node.Enabled {
		return nil, remoteNodeUnauthorized()
	}
	key, err := s.nodeKeyBytes(*node)
	if err != nil {
		s.log.Warn("远控节点密钥解不开（主密钥换过？），拒绝认证", zap.String("node", nodeID), zap.Error(err))
		return nil, remoteNodeUnauthorized()
	}
	if !remoteticket.VerifyRequest(key, auth.Method, auth.Path, ts, auth.Nonce, auth.Body, auth.Signature) {
		return nil, remoteNodeUnauthorized()
	}
	if s.counters != nil {
		fresh, err := s.counters.AcquireNodeNonce(ctx, nodeID, auth.Nonce, remoteticket.NodeClockWindow)
		if err != nil {
			s.log.Warn("远控节点 nonce 检查失败，只凭签名与时间窗放行", zap.String("node", nodeID), zap.Error(err))
		} else if !fresh {
			return nil, remoteNodeUnauthorized()
		}
	}
	return node, nil
}

// RemoteHeartbeatReply 心跳回复（原样 JSON，不套响应信封：节点按契约读顶层字段）。
type RemoteHeartbeatReply struct {
	OK         bool              `json:"ok"`
	ServerTime int64             `json:"serverTime"`
	JWKS       remoteticket.JWKS `json:"jwks"`
	Config     map[string]any    `json:"config"`
	Commands   []map[string]any  `json:"commands"`
}

// Heartbeat 记心跳、带下 JWKS、节点配置与待执行的命令。节点重启过（startedAt 变了）时补发仍有效的封禁。
func (s *RemoteService) Heartbeat(ctx context.Context, node *remote.Node, hb remote.Heartbeat, ip string) (*RemoteHeartbeatReply, error) {
	if hb.Kind != "" && hb.Kind != node.Kind {
		return nil, remoteInvalid("心跳的 kind 与登记的节点种类不一致")
	}
	now := s.clock()
	restarted, err := s.pg.RecordRemoteHeartbeat(ctx, node.ID, hb, truncateRunes(ip, 64), now)
	if err != nil {
		return nil, err
	}
	if restarted {
		s.reissueBans(ctx, *node, now)
	}
	cfg, err := s.config(ctx, node.AppID)
	if err != nil {
		return nil, err
	}
	commands, err := s.pg.TakeRemoteCommands(ctx, node.ID, now, remoteCommandsPerHB)
	if err != nil {
		return nil, err
	}
	wire := make([]map[string]any, 0, len(commands))
	for _, c := range commands {
		wire = append(wire, c.Wire())
	}
	return &RemoteHeartbeatReply{
		OK: true, ServerTime: now.UnixMilli(), JWKS: s.signer.JWKS(), Commands: wire,
		// 登记与打洞一律要票据，节点不接受从这里远程关掉（protocol.md 第 6 节），所以 config 里只有中继配对的两项
		Config: map[string]any{"maxPairsPerGrant": cfg.Relay.MaxPairsPerGrant, "pairTimeoutSec": cfg.Relay.PairTimeoutSec},
	}, nil
}

// reissueBans 节点重启后内存里的封禁表没了：把应用里仍有效的封禁重新下发给它。
func (s *RemoteService) reissueBans(ctx context.Context, node remote.Node, now time.Time) {
	bans, err := s.pg.ActiveRemoteBans(ctx, node.AppID, now)
	if err != nil {
		s.log.Warn("远控节点重启后取封禁失败", zap.String("node", node.NodeID), zap.Error(err))
		return
	}
	commands := make([]remote.Command, 0, len(bans))
	for _, d := range bans {
		until := *d.BannedUntil
		commands = append(commands, remote.Command{ID: newRemoteCommandID(), NodePK: node.ID, Type: remote.CommandBlock,
			RemoteID: d.RemoteID, Until: &until, ExpiresAt: until})
	}
	if err := s.pg.EnqueueRemoteCommands(ctx, commands); err != nil {
		s.log.Warn("远控节点重启后补发封禁失败", zap.String("node", node.NodeID), zap.Error(err))
	}
}

// RemoteEventsReply 事件上报的回复（带 serverTime，节点与心跳回复一样据此校时）。
type RemoteEventsReply struct {
	OK         bool  `json:"ok"`
	ServerTime int64 `json:"serverTime"`
	Accepted   int   `json:"accepted"`
	Duplicates int   `json:"duplicates"`
	Ignored    int   `json:"ignored"`
	Invalid    int   `json:"invalid"`
}

// Events 一批节点事件：每条按去重键只入库一次并更新设备 / 会话 / 命令；格式坏的单条跳过（不让整批反复重试）。
// 数据库出错时整批回错，节点重发，已入库的按去重键跳过 —— 至少一次投递、恰好一次生效。
func (s *RemoteService) Events(ctx context.Context, node *remote.Node, body []byte) (*RemoteEventsReply, error) {
	var batch struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(body, &batch); err != nil {
		return nil, remoteInvalid("事件批次不是合法的 JSON")
	}
	if len(batch.Events) > remoteEventsPerBatch {
		return nil, remoteInvalid("一批事件至多 500 条")
	}
	now := s.clock()
	out := &RemoteEventsReply{OK: true, ServerTime: now.UnixMilli()}
	var presence []pgrepo.RemotePresenceChange
	var started []remote.Session
	for _, raw := range batch.Events {
		var ev remote.NodeEvent
		if err := json.Unmarshal(raw, &ev); err != nil || strings.TrimSpace(ev.Type) == "" {
			out.Invalid++
			continue
		}
		outcome, err := s.pg.ApplyRemoteNodeEvent(ctx, *node, ev, raw, now)
		if err != nil {
			return nil, err
		}
		switch {
		case outcome.Duplicate:
			out.Duplicates++
		case outcome.Ignored:
			out.Ignored++
		default:
			out.Accepted++
		}
		if outcome.Presence != nil {
			presence = append(presence, *outcome.Presence)
		}
		if outcome.Started != nil {
			started = append(started, *outcome.Started)
		}
	}
	for _, p := range presence {
		change := remote.DeviceOffline
		if p.Online {
			change = remote.DeviceOnline
		}
		s.publishDevices(ctx, node.AppID, p.OwnerUserID, p.DeviceID, change)
	}
	for _, session := range started {
		s.publishSession(ctx, session, "started")
	}
	return out, nil
}
