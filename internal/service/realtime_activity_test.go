package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	authdomain "aegis/internal/domain/auth"
	realtimedomain "aegis/internal/domain/realtime"
	redisrepo "aegis/internal/repository/redis"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	redislib "github.com/redis/go-redis/v9"
)

type activityHarness struct {
	t        *testing.T
	svc      *RealtimeService
	repo     *redisrepo.RealtimeRepository
	sessions *redisrepo.SessionRepository
	mu       sync.Mutex
	events   []realtimedomain.PresenceEvent
}

// newActivityHarness 节流间隔 50ms、撤销宽限 60ms，其余与线上一致。
func newActivityHarness(t *testing.T, window time.Duration) *activityHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	h := &activityHarness{t: t, repo: redisrepo.NewRealtimeRepository(client, "t"), sessions: redisrepo.NewSessionRepository(client, "t")}
	svc, err := NewRealtimeService(nil, &AuthService{}, h.repo, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	svc.OnPresence(func(evt realtimedomain.PresenceEvent) {
		h.mu.Lock()
		h.events = append(h.events, evt)
		h.mu.Unlock()
	})
	svc.startActivity(window, 50*time.Millisecond, 60*time.Millisecond)
	h.sessions.OnTokenRevoked(svc.OnTokenRevoked)
	t.Cleanup(func() { svc.Close(context.Background()) })
	return h
}

func (h *activityHarness) kinds() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, evt := range h.events {
		out = append(out, evt.Kind)
	}
	return strings.Join(out, ",")
}

func (h *activityHarness) eventually(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("3 秒内没有等到：%s（事件 %s）", what, h.kinds())
}

func (h *activityHarness) connections() []realtimedomain.PresenceConnection {
	conns, err := h.repo.UserConnections(context.Background(), 7, 1)
	if err != nil {
		h.t.Fatal(err)
	}
	return conns
}

func activitySession(device, token string) *authdomain.Session {
	return &authdomain.Session{AppID: 7, UserID: 1, Account: "alice", DeviceID: device, TokenID: token, DevicePlatform: "android"}
}

func TestActivityMarksUserOnlineWithoutRealtime(t *testing.T) {
	h := newActivityHarness(t, time.Minute)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "223.5.5.5", "app/1")
	h.eventually("上线", func() bool { return len(h.connections()) == 1 })

	conn := h.connections()[0]
	if conn.IsRealtime() || conn.Precision == "" || conn.CountryCode != "CN" || conn.Country != "中国" {
		t.Fatalf("活动记录应带来源、坐标与国家：%+v", conn)
	}
	stats, err := h.repo.AppOnlineStats(context.Background(), 7)
	if err != nil || stats.OnlineUsers != 1 || stats.RealtimeUsers != 0 {
		t.Fatalf("应算在线但不算实时：%+v %v", stats, err)
	}
	if ids, _ := h.svc.FilterOnlineUsers(context.Background(), 7, []int64{1}); len(ids) != 0 {
		t.Fatalf("收不到推送的人不应进推送名单：%v", ids)
	}

	// 再来一次：续期，不再发上线事件，也不改上线时刻
	time.Sleep(60 * time.Millisecond)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "223.5.5.5", "app/1")
	h.eventually("续期", func() bool { return h.connections()[0].LastSeenAt.After(conn.LastSeenAt) })
	if got := h.connections()[0]; !got.ConnectedAt.Equal(conn.ConnectedAt) || h.kinds() != "online" {
		t.Fatalf("续期不应重置上线时刻或重复上线：%+v 事件 %s", got, h.kinds())
	}
}

func TestActivityThrottleFollowsTokenChange(t *testing.T) {
	tracker := &activityTracker{every: time.Minute, seen: map[string]activitySeen{}, revoked: map[string]time.Time{}}
	now := time.Now()
	if !tracker.admit("x", "a", now) || tracker.admit("x", "a", now.Add(time.Second)) {
		t.Fatal("间隔内同一令牌只写一次")
	}
	if !tracker.admit("x", "b", now.Add(2*time.Second)) {
		t.Fatal("换了令牌要立刻写，记录才跟得上续期")
	}
	if !tracker.admit("x", "b", now.Add(2*time.Minute)) {
		t.Fatal("过了间隔应再写")
	}
}

func TestActivityGoesOfflineWhenTokenRevoked(t *testing.T) {
	h := newActivityHarness(t, time.Minute)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "", "app/1")
	h.eventually("上线", func() bool { return len(h.connections()) == 1 })
	if err := h.sessions.BlacklistToken(context.Background(), "tok", time.Minute); err != nil {
		t.Fatal(err)
	}
	h.eventually("下线", func() bool { return len(h.connections()) == 0 && h.kinds() == "online,offline" })
}

// 续期先拉黑旧令牌：紧接着用新令牌的请求应接续同一条记录，不出现下线再上线。
func TestActivitySurvivesTokenRefresh(t *testing.T) {
	h := newActivityHarness(t, time.Minute)
	h.svc.ObserveActivity(activitySession("d1", "old"), "", "app/1")
	h.eventually("上线", func() bool { return len(h.connections()) == 1 })
	if err := h.sessions.BlacklistToken(context.Background(), "old", time.Minute); err != nil {
		t.Fatal(err)
	}
	h.svc.ObserveActivity(activitySession("d1", "new"), "", "app/1")
	h.eventually("换成新令牌", func() bool { c := h.connections(); return len(c) == 1 && c[0].TokenID == "new" })
	time.Sleep(200 * time.Millisecond)
	if len(h.connections()) != 1 || h.kinds() != "online" {
		t.Fatalf("续期不应产生下线：%s", h.kinds())
	}
}

func TestDisconnectUserRemovesActivity(t *testing.T) {
	h := newActivityHarness(t, time.Minute)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "", "app/1")
	h.eventually("上线", func() bool { return len(h.connections()) == 1 })
	h.svc.DisconnectUser(context.Background(), 7, 1)
	if len(h.connections()) != 0 || h.kinds() != "online,offline" {
		t.Fatalf("强制下线应摘掉活动记录：%s", h.kinds())
	}
}

// 同一台设备连上实时后由实时连接接管：只算一条、上线时刻沿用、不发多余事件；另一台设备不受影响。
func TestRealtimeConnectionAdoptsActivity(t *testing.T) {
	h := newActivityHarness(t, time.Minute)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "", "app/1")
	h.svc.ObserveActivity(activitySession("d2", "tok2"), "", "app/1")
	h.eventually("两台设备上线", func() bool { return len(h.connections()) == 2 })
	var since time.Time
	for _, conn := range h.connections() {
		if conn.DeviceID == "d1" {
			since = conn.ConnectedAt
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = h.svc.Upgrade(w, r, activitySession("d1", "tok"), "", "app/1")
	}))
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, _, err := ws.ReadMessage(); err != nil { // welcome
		t.Fatal(err)
	}
	conns := h.connections()
	if len(conns) != 2 {
		t.Fatalf("接管后应仍是两条：%+v", conns)
	}
	for _, conn := range conns {
		if conn.DeviceID == "d1" && (!conn.IsRealtime() || !conn.ConnectedAt.Equal(since)) {
			t.Fatalf("d1 应由实时连接接管并沿用上线时刻：%+v", conn)
		}
	}
	// 实时连接在，接口请求不再另记
	time.Sleep(60 * time.Millisecond)
	h.svc.ObserveActivity(activitySession("d1", "tok"), "", "app/1")
	time.Sleep(100 * time.Millisecond)
	if len(h.connections()) != 2 || h.kinds() != "online,online" {
		t.Fatalf("不应重复计数或多发事件：%d 条，%s", len(h.connections()), h.kinds())
	}
	if ids, _ := h.svc.FilterOnlineUsers(context.Background(), 7, []int64{1}); len(ids) != 1 {
		t.Fatalf("有实时连接的人应能收到推送：%v", ids)
	}
}
