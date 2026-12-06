package platform

import "time"

// ── 违规记分与信用分 ──
//
// 信用分 = 100 − 未到期且未撤销的记分之和，最低 0。
// 它不直接触发任何处置：处置永远是人做的决定。它的执行点是处置面板与结案时给出的
// 「建议档位」（Recommend），以及总览列表的「信用分偏低」筛选。

// CreditFull 满分。
const CreditFull = 100

// Strike 一条违规记分。
type Strike struct {
	ID               int64      `json:"id"`
	AppID            int64      `json:"appid"`
	AppName          string     `json:"appName,omitempty"`
	AppKey           string     `json:"appKey,omitempty"`
	CaseID           *int64     `json:"caseId,omitempty"`
	Points           int        `json:"points"`
	Category         string     `json:"category"`
	Severity         string     `json:"severity"`
	Reason           string     `json:"reason,omitempty"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	RevokedByName    string     `json:"revokedByName,omitempty"`
	RevokeReason     string     `json:"revokeReason,omitempty"`
	CreatedByAdminID *int64     `json:"createdByAdminId,omitempty"`
	CreatedByName    string     `json:"createdByName,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	// Active 未到期且未撤销（读取时按当前时间算出）
	Active bool `json:"active"`
}

// ForApp 应用侧视图：去掉平台工作人员身份。
func (s Strike) ForApp() Strike {
	s.CreatedByAdminID = nil
	s.CreatedByName = ""
	s.RevokedByName = ""
	return s
}

// StrikeActive 记分在 now 时刻是否计入信用分。
func StrikeActive(s Strike, now time.Time) bool {
	return s.RevokedAt == nil && s.ExpiresAt.After(now)
}

// StrikeInput 手动记分。
type StrikeInput struct {
	CaseID   *int64 `json:"caseId,omitempty"`
	Points   int    `json:"points"`
	Category string `json:"category"`
	Severity string `json:"severity"`
	Reason   string `json:"reason"`
	// ValidityDays 0 表示用策略默认有效期
	ValidityDays int `json:"validityDays,omitempty"`
}

// StrikeQuery 记分查询。
type StrikeQuery struct {
	AppID  int64 `json:"appid"`
	Active bool  `json:"active"`
	Page   int   `json:"page"`
	Limit  int   `json:"limit"`
}

// StrikeListResult 记分分页。
type StrikeListResult struct {
	Items      []Strike `json:"items"`
	Page       int      `json:"page"`
	Limit      int      `json:"limit"`
	Total      int64    `json:"total"`
	TotalPages int      `json:"totalPages"`
}

// 信用等级。
const (
	CreditGood    = "good"    // 高于「建议限制」阈值
	CreditWatch   = "watch"   // 建议限制
	CreditWarning = "warning" // 建议冻结
	CreditDanger  = "danger"  // 建议停运或封禁
)

// Credit 应用的信用分摘要。
type Credit struct {
	Score         int    `json:"score"`
	ActivePoints  int    `json:"activePoints"`
	ActiveStrikes int    `json:"activeStrikes"`
	Level         string `json:"level"`
	// Recommendation 建议档位（状态键）；空表示无需处置
	Recommendation string `json:"recommendation,omitempty"`
	// NextExpiryAt 最近一条有效记分的到期时刻（届时信用分回升）
	NextExpiryAt *time.Time `json:"nextExpiryAt,omitempty"`
	// RestoreAt 全部有效记分到期的时刻
	RestoreAt *time.Time `json:"restoreAt,omitempty"`
}

// ComputeCredit 由记分列表算出信用分摘要。
func ComputeCredit(strikes []Strike, thresholds CreditThresholds, now time.Time) Credit {
	credit := Credit{}
	for _, item := range strikes {
		if !StrikeActive(item, now) {
			continue
		}
		credit.ActivePoints += item.Points
		credit.ActiveStrikes++
		expires := item.ExpiresAt
		if credit.NextExpiryAt == nil || expires.Before(*credit.NextExpiryAt) {
			value := expires
			credit.NextExpiryAt = &value
		}
		if credit.RestoreAt == nil || expires.After(*credit.RestoreAt) {
			value := expires
			credit.RestoreAt = &value
		}
	}
	credit.Score = CreditScore(credit.ActivePoints)
	credit.Recommendation = Recommend(credit.Score, thresholds)
	credit.Level = CreditLevel(credit.Score, thresholds)
	return credit
}

// CreditScore 有效记分换算成信用分。
func CreditScore(activePoints int) int {
	score := CreditFull - activePoints
	if score < 0 {
		return 0
	}
	return score
}

// Recommend 信用分对应的建议档位。
func Recommend(score int, t CreditThresholds) string {
	switch {
	case score <= t.Ban:
		return StateBanned
	case score <= t.Suspend:
		return StateSuspended
	case score <= t.Freeze:
		return StateFrozen
	case score <= t.Restrict:
		return StateRestricted
	default:
		return ""
	}
}

// CreditLevel 信用等级（控制台配色用）。
func CreditLevel(score int, t CreditThresholds) string {
	switch {
	case score <= t.Suspend:
		return CreditDanger
	case score <= t.Freeze:
		return CreditWarning
	case score <= t.Restrict:
		return CreditWatch
	default:
		return CreditGood
	}
}
