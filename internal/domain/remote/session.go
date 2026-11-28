package remote

import "time"

// ── 会话收尾推断 ──
//
// 双方的会话报告在结束时才发（断网时下次启动补报），P2P 的会话在节点那里也看不到流量，
// 所以「这次连接什么时候结束」常常要等很久才有确切答案。后台维护按已知的事件先收个尾，
// 之后到达的报告照样覆盖推断出的时间与原因（报告永远优先）。
//
//	签了票据却一直没有迹象      票据过期 10 分钟后结束，原因 expired（打洞报过失败时用那个结果）
//	走过中继、配对全部关闭      最后一次中继事件 2 分钟后结束，原因 relay_closed
//	中继配对还开着但没了用量    10 分钟收不到用量（节点每分钟报一次）就按最后一次事件结束，原因 timeout
//	没走中继（P2P）            最后一个迹象 6 小时后结束，原因 timeout

const (
	inferIssuedGrace = 10 * time.Minute
	inferRelayClosed = 2 * time.Minute
	inferRelayIdle   = 10 * time.Minute
	inferP2PIdle     = 6 * time.Hour
)

// SessionClock 推断需要的会话状态。
type SessionClock struct {
	State           string
	CreatedAt       time.Time
	TicketExpiresAt time.Time
	StartedAt       *time.Time
	LastEventAt     *time.Time
	LastRelayAt     *time.Time
	RelayPairsOpen  int
	LastPunchResult string
}

func latest(times ...*time.Time) *time.Time {
	var out *time.Time
	for _, t := range times {
		if t != nil && (out == nil || t.After(*out)) {
			out = t
		}
	}
	return out
}

// InferEnd 此刻能否判定会话已结束；能时给出结束时间与原因。
func InferEnd(s SessionClock, now time.Time) (time.Time, string, bool) {
	if s.State == SessionEnded {
		return time.Time{}, "", false
	}
	if s.LastRelayAt != nil {
		if s.RelayPairsOpen <= 0 && now.Sub(*s.LastRelayAt) >= inferRelayClosed {
			return *s.LastRelayAt, "relay_closed", true
		}
		if s.RelayPairsOpen > 0 && now.Sub(*s.LastRelayAt) >= inferRelayIdle {
			return *s.LastRelayAt, "timeout", true
		}
		return time.Time{}, "", false
	}
	if s.State == SessionIssued {
		if now.Before(s.TicketExpiresAt.Add(inferIssuedGrace)) {
			return time.Time{}, "", false
		}
		end := s.CreatedAt
		if last := latest(s.LastEventAt); last != nil && last.After(end) {
			end = *last
		}
		reason := "expired"
		if s.LastPunchResult != "" && s.LastPunchResult != "ok" {
			reason = s.LastPunchResult
		}
		return end, reason, true
	}
	last := latest(s.StartedAt, s.LastEventAt)
	if last == nil {
		last = &s.CreatedAt
	}
	if now.Sub(*last) >= inferP2PIdle {
		return *last, "timeout", true
	}
	return time.Time{}, "", false
}
