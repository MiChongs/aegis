package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	firewalldomain "aegis/internal/domain/firewall"
	notificationdomain "aegis/internal/domain/notification"
	securitydomain "aegis/internal/domain/security"
	userdomain "aegis/internal/domain/user"
	riskcontrol "aegis/services/risk/control"
	riskevents "aegis/services/risk/events"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// 风控判出来、要在主服务里执行的处置：封号 / 解封、防火墙封 IP / 解封、踢下线。
// 命令走 RISK_CMD 工作队列，主服务多实例共用一个持久消费者；按命令 ID 记「已执行」，重投不会重复封。

type riskAccountBanner interface {
	BanUser(ctx context.Context, appID int64, userID int64, input userdomain.AccountBanCreateInput) (*userdomain.AccountBan, error)
	RevokeBan(ctx context.Context, appID int64, userID int64, banID int64, input userdomain.AccountBanRevokeInput) (*userdomain.AccountBan, error)
	GetActiveBan(ctx context.Context, appID int64, userID int64) (*userdomain.AccountBan, error)
}

type riskFirewall interface {
	BanIPWithOptions(ctx context.Context, ip string, reason string, durationSec int64, adminID int64, opts BanIPOptions) (*firewalldomain.IPBan, error)
	UnbanIP(ctx context.Context, banID int64, adminID int64) error
	ListBans(ctx context.Context, filter firewalldomain.IPBanFilter) (*firewalldomain.IPBanPage, error)
}

type riskSessionRevoker interface {
	AdminRevokeUserSessions(ctx context.Context, appID int64, userID int64) error
}

// SetAccountBanService 接账号封禁
func (s *RiskService) SetAccountBanService(bans riskAccountBanner) {
	s.mu.Lock()
	s.accountBans = bans
	s.mu.Unlock()
}

// SetFirewall 接防火墙
func (s *RiskService) SetFirewall(firewall riskFirewall) {
	s.mu.Lock()
	s.firewall = firewall
	s.mu.Unlock()
}

// SetNotificationService 接站内信：风控平台判出异地登录、设置为要提醒本人时发「异常登录提醒」
func (s *RiskService) SetNotificationService(n notificationDeliverer) {
	s.mu.Lock()
	s.notifications = n
	s.mu.Unlock()
}

// SetSessionRevoker 接踢下线
func (s *RiskService) SetSessionRevoker(sessions riskSessionRevoker) {
	s.mu.Lock()
	s.sessions = sessions
	s.mu.Unlock()
}

// StartCommands 开始消费 RISK_CMD 里归主服务执行的命令
func (s *RiskService) StartCommands(ctx context.Context) error {
	if s == nil || s.bus == nil {
		return nil
	}
	subjects := make([]string, 0, len(riskevents.MainServerCommands()))
	for _, k := range riskevents.MainServerCommands() {
		subjects = append(subjects, riskevents.CommandSubject(k))
	}
	cons, err := s.bus.JetStream().CreateOrUpdateConsumer(ctx, riskevents.StreamCommands, jetstream.ConsumerConfig{
		Durable: "aegis-server-commands", FilterSubjects: subjects, AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: time.Minute, MaxDeliver: 20, BackOff: []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 2 * time.Minute},
	})
	if err != nil {
		return err
	}
	cc, err := cons.Consume(func(m jetstream.Msg) {
		var cmd riskevents.Command
		if err := json.Unmarshal(m.Data(), &cmd); err != nil || cmd.ID == "" {
			_ = m.Term()
			return
		}
		hctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.execute(hctx, cmd); err != nil {
			s.log.Warn("风控命令执行失败，稍后重试", zap.String("id", cmd.ID), zap.String("kind", cmd.Kind), zap.Error(err))
			_ = m.Nak()
			return
		}
		_ = m.Ack()
	})
	if err != nil {
		return err
	}
	s.stopCommands = cc.Stop
	return nil
}

func (s *RiskService) doneKey(id string) string { return s.prefix + "risk:cmd:done:" + id }

// riskCommandAutomatic 是否是系统自动判出来的处置。管理员在控制台发起的（带操作人）与解除类命令不受「自动处置」开关约束
func riskCommandAutomatic(cmd riskevents.Command) bool {
	return cmd.Operator == "" && cmd.Kind != "account_unban" && cmd.Kind != "firewall_unban"
}

// riskCommandModule 命令归哪个开关管：异常登录提醒是行为分析的产物，其余都是处置
func riskCommandModule(kind string) string {
	if kind == riskevents.CmdGeoAnomalyNotify {
		return riskcontrol.ModuleBehavior
	}
	return riskcontrol.ModuleDisposal
}

// execute 执行一条命令；已执行过的直接返回
func (s *RiskService) execute(ctx context.Context, cmd riskevents.Command) error {
	if s.redis != nil {
		if n, err := s.redis.Exists(ctx, s.doneKey(cmd.ID)).Result(); err == nil && n > 0 {
			return nil
		}
	}
	if riskCommandAutomatic(cmd) && !s.Allowed(cmd.AppID, riskCommandModule(cmd.Kind)) {
		s.log.Info("风控开关已关闭，命令不执行", zap.String("id", cmd.ID), zap.String("kind", cmd.Kind), zap.Int64("appid", cmd.AppID))
		return s.markDone(ctx, cmd)
	}
	s.mu.RLock()
	bans, firewall, sessions, notifications := s.accountBans, s.firewall, s.sessions, s.notifications
	s.mu.RUnlock()
	var until *time.Time
	if cmd.DurationSeconds > 0 {
		t := time.UnixMilli(cmd.TS).UTC().Add(time.Duration(cmd.DurationSeconds) * time.Second)
		if !t.After(time.Now()) {
			return s.markDone(ctx, cmd) // 处置时长在排队期间已经过了，不再执行
		}
		until = &t
	}
	reason := cmd.Reason
	if reason == "" {
		reason = "风控平台处置"
	}
	operator := userdomain.BanOperator{AdminName: "风控平台"}
	if cmd.Operator != "" {
		operator.AdminName = "风控平台（" + cmd.Operator + "）"
	}
	switch cmd.Kind {
	case "account_ban", "account_unban", "revoke_sessions":
		uid, err := strconv.ParseInt(cmd.Value, 10, 64)
		if err != nil || uid <= 0 || cmd.AppID <= 0 {
			return s.markDone(ctx, cmd) // 认不出用户：没法执行，也不该一直重试
		}
		switch cmd.Kind {
		case "account_ban":
			if bans == nil {
				return errors.New("账号封禁服务未接入")
			}
			if active, err := bans.GetActiveBan(ctx, cmd.AppID, uid); err == nil && active != nil {
				break // 已经在封禁中：不叠一条
			}
			banType := userdomain.AccountBanTypeTemporary
			if until == nil {
				banType = userdomain.AccountBanTypePermanent
			}
			level := cmd.Level
			if level != userdomain.AccountBanLevelPlatform {
				level = userdomain.AccountBanLevelApp
			}
			reasonCode := cmd.ReasonCode
			if !userdomain.ValidBanReasonCode(reasonCode) {
				reasonCode = "fraud"
			}
			if _, err := bans.BanUser(ctx, cmd.AppID, uid, userdomain.AccountBanCreateInput{
				BanType: banType, BanScope: userdomain.AccountBanScopeAll, Reason: reason, EndAt: until, Operator: operator,
				Evidence: map[string]any{"source": "risk", "commandId": cmd.ID, "decisionId": cmd.DecisionID, "via": cmd.Source},
				Level:    level, ReasonCode: reasonCode, PublicReason: cmd.PublicReason, Source: userdomain.AccountBanSourceRisk,
			}); err != nil {
				return err
			}
			// account.ban 事件由封号服务的 user.onBanned 钩子统一上报（ObserveHook），这里不重复发
		case "account_unban":
			if bans == nil {
				return errors.New("账号封禁服务未接入")
			}
			active, err := bans.GetActiveBan(ctx, cmd.AppID, uid)
			if err == nil && active != nil {
				if _, err := bans.RevokeBan(ctx, cmd.AppID, uid, active.ID, userdomain.AccountBanRevokeInput{Reason: reason, Operator: operator}); err != nil {
					return err
				}
			}
			s.Report(ctx, riskevents.Event{Type: riskevents.TypeAccountUnban, AppID: cmd.AppID, UserID: uid})
		case "revoke_sessions":
			if sessions == nil {
				return errors.New("会话服务未接入")
			}
			if err := sessions.AdminRevokeUserSessions(ctx, cmd.AppID, uid); err != nil {
				return err
			}
		}
	case "firewall_ban":
		if firewall == nil {
			return errors.New("防火墙未接入")
		}
		if _, err := netip.ParseAddr(cmd.Value); err != nil {
			return s.markDone(ctx, cmd)
		}
		if _, err := firewall.BanIPWithOptions(ctx, cmd.Value, reason, cmd.DurationSeconds, 0,
			BanIPOptions{Source: "risk", TriggerRule: "risk:" + cmd.Source + ":" + cmd.ID}); err != nil {
			return err
		}
	case "firewall_unban":
		if firewall == nil {
			return errors.New("防火墙未接入")
		}
		page, err := firewall.ListBans(ctx, firewalldomain.IPBanFilter{IP: cmd.Value, Status: "active", Page: 1, PageSize: 50})
		if err != nil {
			return err
		}
		for _, b := range page.Items {
			if err := firewall.UnbanIP(ctx, b.ID, 0); err != nil {
				return err
			}
		}
	case riskevents.CmdGeoAnomalyNotify:
		uid, err := strconv.ParseInt(cmd.Value, 10, 64)
		if err != nil || uid <= 0 || cmd.AppID <= 0 {
			return s.markDone(ctx, cmd)
		}
		if notifications == nil {
			return errors.New("站内信未接入")
		}
		if _, err := notifications.Deliver(ctx, geoAnomalyNotice(cmd, uid)); err != nil {
			return err
		}
	default:
		return s.markDone(ctx, cmd)
	}
	return s.markDone(ctx, cmd)
}

// geoAnomalyNotice 异常登录提醒的站内信：何时、在哪里、从哪个 IP 登录（风控平台 risk-ingest 判出，见 geopolicy）
func geoAnomalyNotice(cmd riskevents.Command, uid int64) notificationdomain.DeliverInput {
	str := func(k string) string { v, _ := cmd.Detail[k].(string); return strings.TrimSpace(v) }
	ip := str("ip")
	var place []string
	if c := str("country"); c != "" && c != "CN" {
		place = append(place, c)
	}
	for _, k := range []string{"province", "city"} {
		if v := str(k); v != "" && !slices.Contains(place, v) {
			place = append(place, v)
		}
	}
	where := strings.Join(place, " ")
	if where == "" {
		where = ip
	}
	at := time.UnixMilli(cmd.TS)
	if v, ok := cmd.Detail["at"].(float64); ok && v > 0 {
		at = time.UnixMilli(int64(v))
	}
	content := fmt.Sprintf("检测到您的账号于 %s 在 %s 登录（IP：%s）。如非本人操作，请立即修改密码。", at.Format("2006-01-02 15:04 MST"), where, ip)
	return notificationdomain.DeliverInput{
		AppID: cmd.AppID, UserID: uid, Type: "security", Title: "异常登录提醒", Content: content, Level: "warning",
		Metadata: map[string]any{"scene": "geo_login", "ip": ip, "signals": cmd.Detail["signals"], "commandId": cmd.ID},
		Action:   notificationdomain.RouteAction(notificationdomain.RouteSecurity, "查看账号安全"),
	}
}

func (s *RiskService) markDone(ctx context.Context, cmd riskevents.Command) error {
	if s.redis == nil {
		return nil
	}
	// 记录保留到工作队列的最长保留时间之后，期间的重投都会被识别出来
	return s.redis.Set(ctx, s.doneKey(cmd.ID), cmd.Kind, 8*24*time.Hour).Err()
}

// ── IP 情报：只读缓存，没有就后台查 ──

func (s *RiskService) ipRepKey(ip string) string { return s.prefix + "risk:iprep:" + ip }

func (s *RiskService) cachedIPReputation(ctx context.Context, ip string) (*securitydomain.IPRiskRecord, bool) {
	if s.redis == nil {
		return nil, false
	}
	raw, err := s.redis.Get(ctx, s.ipRepKey(ip)).Bytes()
	if err == nil {
		var rec securitydomain.IPRiskRecord
		if json.Unmarshal(raw, &rec) == nil {
			return &rec, true
		}
	}
	if errors.Is(err, redis.Nil) {
		go s.refreshIPReputation(ip)
	}
	return nil, false
}

func (s *RiskService) refreshIPReputation(ip string) {
	if addr, err := netip.ParseAddr(ip); err != nil || addr.IsPrivate() || addr.IsLoopback() {
		return
	}
	s.mu.RLock()
	provider, cfg := s.ipRep, s.cfg.IPReputation
	s.mu.RUnlock()
	if provider == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout+time.Second)
	defer cancel()
	// 同一个 IP 并发只查一次
	if ok, err := s.redis.SetNX(ctx, s.ipRepKey(ip)+":lock", 1, 30*time.Second).Result(); err != nil || !ok {
		return
	}
	rec, err := provider.Lookup(ctx, ip)
	if err != nil || rec == nil {
		return
	}
	rec = normalizeIPRiskRecord(ip, rec)
	raw, _ := json.Marshal(rec)
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	_ = s.redis.Set(ctx, s.ipRepKey(ip), raw, ttl).Err()
}

// ── 小工具 ──

func toFloat64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func jsonMarshal(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("extra 无法序列化：%w", err)
	}
	return raw, nil
}
