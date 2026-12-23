package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"aegis/internal/config"
	authdomain "aegis/internal/domain/auth"
	realtimedomain "aegis/internal/domain/realtime"

	"go.uber.org/zap"
)

// 没有接实时连接的客户端，按带登录态的接口请求推断在线（docs/online-live.md「没有接实时的客户端」）。
//
// 用户端鉴权中间件每校验通过一次就报一次活动（AuthService.ObserveActivity），这里按设备节流后
// 写成一条 Source = http 的在线记录，窗口内没有新请求即到期下线。原则：
//
//   - 不拖慢请求：入队即返回，队列满了就丢，下一次请求再补。
//   - 不重复算人：同一台设备已有实时连接时不记；之后连上实时，活动记录由实时连接接管。
//   - 退出即下线：令牌被拉黑（退出登录、改密、被挤下线、管理员移除）后随之摘掉。

const (
	activityQueueSize = 4096
	activityWorkers   = 4
	// activityRevokeGrace 令牌被拉黑后等多久再摘活动记录。续期会先拉黑旧令牌，客户端紧接着
	// 用新令牌发请求；等这一会儿，续期就不会表现成「下线又上线」。
	activityRevokeGrace = 6 * time.Second
	activityRevokeLimit = 20000
)

type activityItem struct {
	id        string
	session   authdomain.Session
	ip        string
	userAgent string
}

type activitySeen struct {
	at      time.Time
	tokenID string
}

type activityTracker struct {
	window time.Duration
	every  time.Duration
	grace  time.Duration
	queue  chan activityItem

	mu      sync.Mutex
	seen    map[string]activitySeen
	revoked map[string]time.Time // 令牌编号 → 被拉黑的时刻
}

// StartActivityPresence 开始按接口请求推断在线。配置关闭时什么都不做。
func (s *RealtimeService) StartActivityPresence(cfg config.PresenceConfig) {
	if s == nil || s.repository == nil || !cfg.HTTPEnabled {
		return
	}
	s.startActivity(cfg.HTTPWindow, cfg.TouchInterval(), activityRevokeGrace)
}

func (s *RealtimeService) startActivity(window, every, grace time.Duration) {
	tracker := &activityTracker{
		window:  window,
		every:   every,
		grace:   grace,
		queue:   make(chan activityItem, activityQueueSize),
		seen:    make(map[string]activitySeen),
		revoked: make(map[string]time.Time),
	}
	if !s.activity.CompareAndSwap(nil, tracker) {
		return
	}
	for range activityWorkers {
		go s.activityWorker(tracker)
	}
	go s.activityMaintenance(tracker)
}

// ObserveActivity 报告一次带登录态的请求。只做内存里的节流判断与入队，不访问 Redis。
func (s *RealtimeService) ObserveActivity(session *authdomain.Session, ip, userAgent string) {
	if s == nil || session == nil || session.AppID <= 0 || session.UserID <= 0 {
		return
	}
	tracker := s.activity.Load()
	if tracker == nil {
		return
	}
	item := activityItem{id: activityConnectionID(session), session: *session, ip: ip, userAgent: userAgent}
	if !tracker.admit(item.id, session.TokenID, time.Now()) {
		return
	}
	select {
	case tracker.queue <- item:
	default:
		tracker.forget(item.id)
	}
}

// OnTokenRevoked 令牌被拉黑（SessionRepository.OnTokenRevoked）。稍后确认没有被新令牌接续再下线。
func (s *RealtimeService) OnTokenRevoked(tokenID string) {
	if s == nil {
		return
	}
	if tracker := s.activity.Load(); tracker != nil {
		tracker.revoke(tokenID, time.Now())
	}
}

// admit 这台设备现在要不要写一次。换了令牌必写：记录要跟着新令牌走，否则旧令牌失效时会被误摘。
func (t *activityTracker) admit(id, tokenID string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, gone := t.revoked[tokenID]; gone {
		return false
	}
	if last, ok := t.seen[id]; ok && last.tokenID == tokenID && now.Sub(last.at) < t.every {
		return false
	}
	t.seen[id] = activitySeen{at: now, tokenID: tokenID}
	return true
}

func (t *activityTracker) forget(id string) {
	t.mu.Lock()
	delete(t.seen, id)
	t.mu.Unlock()
}

func (t *activityTracker) revoke(tokenID string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.revoked) < activityRevokeLimit {
		if _, ok := t.revoked[tokenID]; !ok {
			t.revoked[tokenID] = now
		}
	}
}

func (t *activityTracker) isRevoked(tokenID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.revoked[tokenID]
	return ok
}

// due 取出等满宽限期的令牌，顺带修剪节流表。
func (t *activityTracker) due(now time.Time) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for token, at := range t.revoked {
		if now.Sub(at) >= t.grace {
			out = append(out, token)
			delete(t.revoked, token)
		}
	}
	for id, last := range t.seen {
		if now.Sub(last.at) >= t.every {
			delete(t.seen, id)
		}
	}
	return out
}

func (s *RealtimeService) activityWorker(tracker *activityTracker) {
	for {
		select {
		case <-s.stopCh:
			return
		case item := <-tracker.queue:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if err := s.recordActivity(ctx, tracker, item); err != nil {
				tracker.forget(item.id)
				s.log.Debug("record activity presence failed", zap.Error(err), zap.Int64("userId", item.session.UserID))
			}
			cancel()
		}
	}
}

func (s *RealtimeService) activityMaintenance(tracker *activityTracker) {
	ticker := time.NewTicker(max(tracker.grace/3, 10*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case now := <-ticker.C:
			for _, token := range tracker.due(now) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				conn, err := s.repository.ActivityByToken(ctx, token)
				if err == nil && conn != nil {
					tracker.forget(conn.ConnectionID)
					s.dropActivity(ctx, *conn, true)
				}
				cancel()
			}
		}
	}
}

func (s *RealtimeService) recordActivity(ctx context.Context, tracker *activityTracker, item activityItem) error {
	if tracker.isRevoked(item.session.TokenID) {
		return nil
	}
	conns, err := s.repository.UserConnections(ctx, item.session.AppID, item.session.UserID)
	if err != nil {
		return err
	}
	var existing *realtimedomain.PresenceConnection
	covered := false
	for i := range conns {
		if conns[i].ConnectionID == item.id {
			existing = &conns[i]
		} else if conns[i].IsRealtime() && sameDevice(conns[i], &item.session, item.ip, item.userAgent) {
			covered = true
		}
	}
	if covered {
		if existing != nil {
			s.dropActivity(ctx, *existing, false)
		}
		return nil
	}
	now := time.Now().UTC()
	conn := s.presenceOf(&item.session, item.id, item.ip, item.userAgent, now, now)
	conn.Source = realtimedomain.SourceActivity
	conn.AccruedAt = now
	if existing != nil {
		conn.ConnectedAt = existing.ConnectedAt
		conn.AccruedAt = existing.AccruedAt
		if now.Sub(conn.AccruedAt) >= onlineAccrualInterval {
			s.accrueRange(conn.AppID, conn.UserID, conn.AccruedAt, now)
			conn.AccruedAt = now
		}
		return s.repository.UpsertConnection(ctx, conn, tracker.window)
	}
	// 同一台设备的头几个请求可能同时落在几个实例上，只让一个写入并发上线事件
	won, err := s.repository.TryLock(ctx, "online:"+item.id, 5*time.Second)
	if err != nil {
		return err
	}
	if !won {
		tracker.forget(item.id)
		return nil
	}
	if err := s.repository.UpsertConnection(ctx, conn, tracker.window); err != nil {
		return err
	}
	s.publishPresence(presenceEvent("online", conn, now))
	return nil
}

// dropActivity 摘掉一条活动记录并记下最后一段在线时长。announce 为假时不发下线事件（由实时连接接管）。
func (s *RealtimeService) dropActivity(ctx context.Context, conn realtimedomain.PresenceConnection, announce bool) bool {
	claimed, err := s.repository.ClaimRemoval(ctx, conn)
	if err != nil {
		s.log.Debug("remove activity presence failed", zap.Error(err), zap.String("connectionId", conn.ConnectionID))
	}
	if !claimed {
		return false
	}
	s.accrueRange(conn.AppID, conn.UserID, conn.AccruedAt, conn.LastSeenAt)
	if announce {
		s.publishPresence(presenceEvent("offline", conn, conn.LastSeenAt))
	}
	return true
}

// dropUserActivity 摘掉一个用户的全部活动记录（强制下线）。
func (s *RealtimeService) dropUserActivity(appID, userID int64) {
	if s.repository == nil || appID <= 0 || s.activity.Load() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conns, err := s.repository.UserConnections(ctx, appID, userID)
	if err != nil {
		return
	}
	for _, conn := range conns {
		if !conn.IsRealtime() {
			s.dropActivity(ctx, conn, true)
		}
	}
}

// adoptActivity 实时连接接管同一台设备的活动记录，返回它原来的上线时刻（没有时为零值）。
// 对看的人来说这台设备一直在线，因此不发「下线又上线」。
func (s *RealtimeService) adoptActivity(ctx context.Context, client *realtimeClient) time.Time {
	var since time.Time
	session := client.session
	if s.repository == nil || session.AppID <= 0 || s.activity.Load() == nil {
		return since
	}
	conns, err := s.repository.UserConnections(ctx, session.AppID, session.UserID)
	if err != nil {
		return since
	}
	for _, conn := range conns {
		if conn.IsRealtime() || !sameDevice(conn, session, client.ip, client.userAgent) {
			continue
		}
		if s.dropActivity(ctx, conn, false) && (since.IsZero() || conn.ConnectedAt.Before(since)) {
			since = conn.ConnectedAt
		}
	}
	return since
}

// sameDevice 在线记录与这次会话是不是同一台设备。两边都报了设备标识就只看标识；
// 缺标识时看令牌，再退到「同一地址上的同一个客户端」。
func sameDevice(conn realtimedomain.PresenceConnection, session *authdomain.Session, ip, userAgent string) bool {
	if conn.DeviceID != "" && session.DeviceID != "" {
		return conn.DeviceID == session.DeviceID
	}
	if conn.TokenID != "" && conn.TokenID == session.TokenID {
		return true
	}
	return ip != "" && conn.IP == ip && strings.TrimSpace(userAgent) != "" && conn.UserAgent == userAgent
}

// activityConnectionID 一台设备恒定的记录编号：设备标识，其次登录链，最后令牌。
func activityConnectionID(session *authdomain.Session) string {
	device := session.DeviceID
	if device == "" {
		device = session.RefreshFamilyID
	}
	if device == "" {
		device = session.TokenID
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d:%d:%s", session.AppID, session.UserID, device))
	return "http-" + hex.EncodeToString(sum[:12])
}
