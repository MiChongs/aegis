package ticket

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 工单排队（docs/ticket-queue.md）。
//
// 按应用配置，开启后指定类型（默认只有意见反馈）的新单先进队列，按会员档位与优先级排出处理顺序：
//
//	在队列里 = 状态「待受理」且没有受理人，并且入过队（queued_at 非空）。
//	被指派、被领取、被自动派单、状态改走，就出队；出队时刻由数据库触发器记下，任何代码路径都不会漏。
//
// 两种排序模式：
//
//	strict   严格分级：档位高的永远在前，同一档位先到先得。会员体验最明确，但普通用户可能一直排不到。
//	weighted 提前量：每个档位配「提前 N 分钟」，排序按「入队时刻 − 提前量」先到先得。
//	         领航者提前 240 分钟 = 当作比实际早 4 小时提交；普通用户等得够久照样排到前面，不会饿死。
//
// 两种模式都折算成同一对排序键（rank 降序、orderAt 升序），所以查询、索引与位置计算只有一套。
// 这里只放纯函数：校验、定级、排序键、预计等待。存取在仓储层，权限与派单在服务层。

// 排序模式。
const (
	QueueModeStrict   = "strict"
	QueueModeWeighted = "weighted"
)

// 排队相关时间线事件。
const (
	EventQueued        = "queued"
	EventQueuePinned   = "queue_pinned"
	EventQueueUnpinned = "queue_unpinned"
	EventQueueClaimed  = "queue_claimed"
	EventDispatched    = "queue_dispatched"
)

// 数值边界。
const (
	QueueMaxLevels         = 32
	QueueMaxBoostMinutes   = 60 * 24 * 30 // 提前量至多 30 天
	QueueMaxAgentCapacity  = 500
	QueueMaxLength         = 1_000_000
	QueueLabelMaxRunes     = 24
	QueueNoticeMaxRunes    = 200
	QueueThroughputWindow  = 24 * time.Hour
	QueueMinThroughputRows = 3
)

// QueueLevel 一个会员档位在队列里的待遇。Levels 的顺序即档位高低（越靠前越高），严格分级按它排。
type QueueLevel struct {
	TierID int64 `json:"tierId"`
	// Label 用户看到的通道名，如「领航者专属通道」；空时用档位名
	Label string `json:"label"`
	// BoostMinutes 提前量（weighted 模式）：当作比实际早这么多分钟入队
	BoostMinutes int `json:"boostMinutes"`
	// TierName 档位当前名称（读取时回填，不落库）
	TierName string `json:"tierName,omitempty"`
}

// QueuePolicy 一个应用的排队策略。没有这一行等于未开启（老行为不变：建单即可被处理组自动派人）。
type QueuePolicy struct {
	AppID   int64 `json:"appid"`
	Enabled bool  `json:"enabled"`
	// Kinds 哪些类型进队列：feedback / ticket
	Kinds []string `json:"kinds"`
	Mode  string   `json:"mode"`
	// Levels 会员档位的待遇，靠前的档位高
	Levels []QueueLevel `json:"levels"`
	// BaseLabel 不持有任何已配档位的人所在的通道名
	BaseLabel string `json:"baseLabel"`
	// PriorityBoost 优先级的提前量（分钟），两种模式都生效：urgent / high / normal / low
	PriorityBoost map[string]int `json:"priorityBoost"`
	// AutoDispatch 自动派单：处理组成员手上未结的单少于 AgentCapacity 时，把队首派给他
	AutoDispatch  bool `json:"autoDispatch"`
	AgentCapacity int  `json:"agentCapacity"`
	// MaxLength 队列上限，满了新单拒收；0 = 不限
	MaxLength int `json:"maxLength"`
	// ShowPosition / ShowEstimate 用户端是否显示前面还有几位、预计等待
	ShowPosition bool `json:"showPosition"`
	ShowEstimate bool `json:"showEstimate"`
	// Notice 排队卡片上的说明，如「工作日 9:00–18:00 处理，节假日顺延」
	Notice string `json:"notice"`

	Configured    bool       `json:"configured"`
	UpdatedByName string     `json:"updatedByName,omitempty"`
	UpdatedAt     *time.Time `json:"updatedAt,omitempty"`
}

// DefaultQueuePolicy 没有配置时的推荐默认值：未开启；开启后只排意见反馈、提前量模式、
// 紧急提前 4 小时 / 高提前 1 小时，显示位置与预计等待，不自动派单。
func DefaultQueuePolicy(appID int64) QueuePolicy {
	return QueuePolicy{
		AppID:         appID,
		Enabled:       false,
		Kinds:         []string{KindFeedback},
		Mode:          QueueModeWeighted,
		Levels:        []QueueLevel{},
		BaseLabel:     "普通通道",
		PriorityBoost: map[string]int{PriorityUrgent: 240, PriorityHigh: 60},
		AgentCapacity: 5,
		ShowPosition:  true,
		ShowEstimate:  true,
	}
}

// QueuePolicyError 策略校验失败；Message 可直接给调用方。
type QueuePolicyError struct{ Message string }

func (e *QueuePolicyError) Error() string { return e.Message }

func queueInvalid(format string, args ...any) error {
	return &QueuePolicyError{Message: fmt.Sprintf(format, args...)}
}

// NormalizeQueuePolicy 校验并整理策略。
func NormalizeQueuePolicy(in QueuePolicy) (QueuePolicy, error) {
	out := in
	out.Mode = strings.TrimSpace(strings.ToLower(in.Mode))
	if out.Mode == "" {
		out.Mode = QueueModeWeighted
	}
	if out.Mode != QueueModeStrict && out.Mode != QueueModeWeighted {
		return out, queueInvalid("排序模式只能是 strict（严格分级）或 weighted（提前量）")
	}

	kinds := make([]string, 0, 2)
	for _, kind := range in.Kinds {
		kind = strings.TrimSpace(strings.ToLower(kind))
		if !ValidKind(kind) {
			return out, queueInvalid("排队类型只能是 feedback 或 ticket")
		}
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		if in.Enabled {
			return out, queueInvalid("开启排队时至少选择一种类型")
		}
		kinds = []string{KindFeedback}
	}
	out.Kinds = kinds

	if len(in.Levels) > QueueMaxLevels {
		return out, queueInvalid("会员通道最多 %d 个", QueueMaxLevels)
	}
	levels := make([]QueueLevel, 0, len(in.Levels))
	seen := make(map[int64]struct{}, len(in.Levels))
	for _, level := range in.Levels {
		if level.TierID <= 0 {
			return out, queueInvalid("会员通道必须选择档位")
		}
		if _, ok := seen[level.TierID]; ok {
			return out, queueInvalid("同一档位只能配一个通道")
		}
		seen[level.TierID] = struct{}{}
		level.Label = strings.TrimSpace(level.Label)
		if utf8.RuneCountInString(level.Label) > QueueLabelMaxRunes {
			return out, queueInvalid("通道名不能超过 %d 字", QueueLabelMaxRunes)
		}
		if level.BoostMinutes < 0 || level.BoostMinutes > QueueMaxBoostMinutes {
			return out, queueInvalid("提前量须在 0 到 %d 分钟之间", QueueMaxBoostMinutes)
		}
		level.TierName = ""
		levels = append(levels, level)
	}
	out.Levels = levels

	out.BaseLabel = strings.TrimSpace(in.BaseLabel)
	if out.BaseLabel == "" {
		out.BaseLabel = "普通通道"
	}
	if utf8.RuneCountInString(out.BaseLabel) > QueueLabelMaxRunes {
		return out, queueInvalid("通道名不能超过 %d 字", QueueLabelMaxRunes)
	}

	boost := make(map[string]int, len(in.PriorityBoost))
	for priority, minutes := range in.PriorityBoost {
		priority = strings.TrimSpace(strings.ToLower(priority))
		if _, ok := ValidPriorities[priority]; !ok {
			return out, queueInvalid("未知的优先级：%s", priority)
		}
		if minutes < 0 || minutes > QueueMaxBoostMinutes {
			return out, queueInvalid("提前量须在 0 到 %d 分钟之间", QueueMaxBoostMinutes)
		}
		if minutes > 0 {
			boost[priority] = minutes
		}
	}
	out.PriorityBoost = boost

	if in.AgentCapacity <= 0 {
		out.AgentCapacity = 5
	}
	if out.AgentCapacity > QueueMaxAgentCapacity {
		return out, queueInvalid("每人同时处理上限不能超过 %d", QueueMaxAgentCapacity)
	}
	if in.MaxLength < 0 || in.MaxLength > QueueMaxLength {
		return out, queueInvalid("队列上限须在 0 到 %d 之间", QueueMaxLength)
	}
	out.Notice = strings.TrimSpace(in.Notice)
	if utf8.RuneCountInString(out.Notice) > QueueNoticeMaxRunes {
		return out, queueInvalid("排队说明不能超过 %d 字", QueueNoticeMaxRunes)
	}
	return out, nil
}

// Covers 这种类型的单是否走队列。
func (p QueuePolicy) Covers(kind string) bool {
	return p.Enabled && slices.Contains(p.Kinds, kind)
}

// QueuePlacement 一张单在队列里的定级结果：落库的排序键与用户看到的通道。
type QueuePlacement struct {
	// TierID 定级所依据的档位（0 = 普通通道）
	TierID int64
	Label  string
	// Rank 严格分级的级别（越大越先）；提前量模式恒为 0
	Rank int
	// OrderAt 排序用的虚拟时刻：入队时刻减去提前量
	OrderAt time.Time
	// BoostMinutes 实际生效的提前量（档位 + 优先级）
	BoostMinutes int
	// Priority 是否走了会员通道
	Priority bool
}

// Place 按他持有的档位与工单优先级定级。heldTierIDs 为空 = 非会员；tierNames 用来在通道名为空时回落到档位名。
// 同时持有多个已配档位时取最高的那个（Levels 里最靠前的）。
func (p QueuePolicy) Place(heldTierIDs []int64, tierNames map[int64]string, priority string, queuedAt time.Time) QueuePlacement {
	placement := QueuePlacement{Label: p.BaseLabel}
	levelIndex := -1
	for i, level := range p.Levels {
		if slices.Contains(heldTierIDs, level.TierID) {
			levelIndex = i
			break
		}
	}
	boost := p.PriorityBoost[priority]
	if levelIndex >= 0 {
		level := p.Levels[levelIndex]
		placement.TierID = level.TierID
		placement.Priority = true
		placement.Label = level.Label
		if placement.Label == "" {
			placement.Label = strings.TrimSpace(tierNames[level.TierID])
		}
		if placement.Label == "" {
			placement.Label = "会员通道"
		}
		if p.Mode == QueueModeStrict {
			placement.Rank = len(p.Levels) - levelIndex
		} else {
			boost += level.BoostMinutes
		}
	}
	if placement.Label == "" {
		placement.Label = "普通通道"
	}
	placement.BoostMinutes = boost
	placement.OrderAt = queuedAt.Add(-time.Duration(boost) * time.Minute)
	return placement
}

// LevelOf 已记录档位的单在当前策略下的定级（改策略后重排用：不再查会员，按入队时记下的档位算）。
func (p QueuePolicy) LevelOf(tierID int64, tierNames map[int64]string, priority string, queuedAt time.Time) QueuePlacement {
	held := []int64{}
	if tierID > 0 {
		held = append(held, tierID)
	}
	return p.Place(held, tierNames, priority, queuedAt)
}

// QueueEstimate 预计还要等多少分钟。served 为最近 window 内出队的单数；样本不足时不给估计（返回 nil）。
// 用的是「处理速度」而不是平均等待：前面还有 n 位、每小时出队 r 张，轮到他大约是 (n+1)/r 小时。
func QueueEstimate(ahead int64, served int64, window time.Duration) *int {
	if served < QueueMinThroughputRows || window <= 0 {
		return nil
	}
	perMinute := float64(served) / window.Minutes()
	if perMinute <= 0 {
		return nil
	}
	minutes := int(math.Ceil(float64(ahead+1) / perMinute))
	if minutes < 1 {
		minutes = 1
	}
	return &minutes
}

// QueueState 用户端看到的排队状态。
const (
	// QueueStateQueued 排队中
	QueueStateQueued = "queued"
	// QueueStateServing 已出队：有人在处理（或已派给处理人）
	QueueStateServing = "serving"
)

// QueueStatus 一张单的排队情况（用户端与管理端共用）。
type QueueStatus struct {
	State string `json:"state"`
	// Position 第几位（1 = 下一个就是你）；策略不显示位置时为 0
	Position int64 `json:"position,omitempty"`
	// Ahead 前面还有几位
	Ahead int64 `json:"ahead"`
	// Length 队列里一共几张
	Length int64 `json:"length"`
	// Level 所在通道名；Priority 是否会员通道
	Level    string `json:"level"`
	Priority bool   `json:"priority"`
	Pinned   bool   `json:"pinned,omitempty"`
	// EstimatedMinutes 预计还要等多久；样本不足或策略不显示时不下发
	EstimatedMinutes *int       `json:"estimatedMinutes,omitempty"`
	QueuedAt         *time.Time `json:"queuedAt,omitempty"`
	LeftAt           *time.Time `json:"leftAt,omitempty"`
	// WaitedMinutes 已经等了（或一共等了）多少分钟
	WaitedMinutes int    `json:"waitedMinutes"`
	Notice        string `json:"notice,omitempty"`
	// Text 一句话状态，客户端不想自己拼时直接显示
	Text string `json:"text"`
}

// QueueStatusText 拼出用户看到的那句话。
func QueueStatusText(status QueueStatus, showPosition bool) string {
	if status.State == QueueStateServing {
		return "已安排专人处理，请留意回复"
	}
	if !showPosition {
		return "正在排队中，请耐心等待"
	}
	if status.Ahead <= 0 {
		return "正在排队中，下一位就是您"
	}
	return fmt.Sprintf("正在排队中，前面还有 %d 位", status.Ahead)
}

// QueueTicket 管理端队列视图的一行。
type QueueTicket struct {
	Ticket
	Position      int64  `json:"position"`
	QueueLevel    string `json:"queueLevel"`
	QueueTierID   *int64 `json:"queueTierId,omitempty"`
	QueueRank     int    `json:"queueRank"`
	QueuePinned   bool   `json:"queuePinned"`
	QueuePriority bool   `json:"queuePriority"`
	// QueuedAt 入队时刻；OrderAt 折算提前量后的排序时刻
	QueuedAt      time.Time `json:"queuedAt"`
	OrderAt       time.Time `json:"orderAt"`
	WaitedMinutes int       `json:"waitedMinutes"`
}

// QueueOverview 管理端一个应用 + 类型的队列概览。
type QueueOverview struct {
	AppID   int64       `json:"appid"`
	Kind    string      `json:"kind"`
	Policy  QueuePolicy `json:"policy"`
	Enabled bool        `json:"enabled"`
	Length  int64       `json:"length"`
	// ByLevel 各通道在排的数量
	ByLevel []QueueLevelCount `json:"byLevel"`
	// OldestWaitMinutes 等得最久的一张已经等了多久
	OldestWaitMinutes int `json:"oldestWaitMinutes"`
	// Served24h 近 24 小时出队数；AvgWaitMinutes24h 它们的平均等待
	Served24h         int64 `json:"served24h"`
	AvgWaitMinutes24h int   `json:"avgWaitMinutes24h"`
	// EstimatedMinutes 现在新提交一张大约要等多久
	EstimatedMinutes *int          `json:"estimatedMinutes,omitempty"`
	Items            []QueueTicket `json:"items"`
	Agents           []QueueAgent  `json:"agents"`
}

// QueueLevelCount 一个通道在排的数量与平均已等时长。
type QueueLevelCount struct {
	Label         string `json:"label"`
	TierID        int64  `json:"tierId"`
	Priority      bool   `json:"priority"`
	Count         int64  `json:"count"`
	AvgWaitMinute int    `json:"avgWaitMinutes"`
}

// QueueAgent 可派单的处理人与手上的负载。
type QueueAgent struct {
	AdminID     int64  `json:"adminId"`
	Account     string `json:"account"`
	DisplayName string `json:"displayName"`
	Active      int64  `json:"active"`
	Capacity    int    `json:"capacity"`
}

// QueueSnapshot 用户端提单页的队列概况：现在提交大约要等多久、自己在哪个通道、有哪些会员通道。
type QueueSnapshot struct {
	Enabled          bool           `json:"enabled"`
	Length           int64          `json:"length"`
	Level            string         `json:"level"`
	Priority         bool           `json:"priority"`
	EstimatedMinutes *int           `json:"estimatedMinutes,omitempty"`
	Full             bool           `json:"full"`
	Notice           string         `json:"notice,omitempty"`
	Channels         []QueueChannel `json:"channels"`
	Mode             string         `json:"mode"`
}

// QueueChannel 一个会员通道（给用户看：哪些档位能优先、提前多少）。
type QueueChannel struct {
	TierID       int64  `json:"tierId"`
	Label        string `json:"label"`
	TierName     string `json:"tierName"`
	BoostMinutes int    `json:"boostMinutes,omitempty"`
	Current      bool   `json:"current"`
}
