package app

import (
	"fmt"
	"math"
	"time"
)

// ReleaseRolloutFull 全量。灰度比例以万分位计（1 = 0.01%），大体量应用的第一批往往不到 1%。
const ReleaseRolloutFull = 10000

// 放量计划的上限。
const (
	ReleaseRolloutMaxStages  = 12
	ReleaseRolloutMaxHoldMin = 30 * 24 * 60
	ReleaseGuardMaxDays      = 14
)

// ReleaseRolloutStage 一个放量阶段：放到多少、停留多久后进入下一阶段。
// HoldMinutes 为 0 表示停在这一阶段等管理员手动推进；最后一个阶段不看它。
type ReleaseRolloutStage struct {
	Bps         int `json:"bps"`
	HoldMinutes int `json:"holdMinutes"`
}

// ReleaseRolloutGuard 失败率熔断：窗口内「安装成功 + 失败」达到最低样本、失败率超过阈值时自动暂停下发。
type ReleaseRolloutGuard struct {
	Enabled       bool    `json:"enabled"`
	MinSamples    int64   `json:"minSamples"`
	MaxFailurePct float64 `json:"maxFailurePct"`
	WindowDays    int     `json:"windowDays"`
	// 恢复下发那天与当天此前的计数，由服务端维护：熔断从恢复那一刻起重新计数
	SinceDay      string `json:"sinceDay,omitempty"`
	BaseInstalled int64  `json:"baseInstalled,omitempty"`
	BaseFailed    int64  `json:"baseFailed,omitempty"`
}

// ReleaseRolloutPlan 放量计划。Enabled 只管分阶段放量，熔断由 Guard.Enabled 单独决定 ——
// 手动放量的版本同样可以带熔断。
type ReleaseRolloutPlan struct {
	Enabled bool                  `json:"enabled"`
	Stages  []ReleaseRolloutStage `json:"stages"`
	Guard   ReleaseRolloutGuard   `json:"guard"`
}

// Validate 校验放量计划，返回给管理员看的原因；空串表示通过。
func (p ReleaseRolloutPlan) Validate() string {
	if p.Enabled {
		if len(p.Stages) == 0 {
			return "放量计划至少要有一个阶段"
		}
		if len(p.Stages) > ReleaseRolloutMaxStages {
			return fmt.Sprintf("放量计划最多 %d 个阶段", ReleaseRolloutMaxStages)
		}
		last := 0
		for i, stage := range p.Stages {
			if stage.Bps <= last || stage.Bps > ReleaseRolloutFull {
				return fmt.Sprintf("第 %d 阶段的比例必须大于前一阶段且不超过 100%%", i+1)
			}
			if stage.HoldMinutes < 0 || stage.HoldMinutes > ReleaseRolloutMaxHoldMin {
				return fmt.Sprintf("第 %d 阶段的停留时间须在 0 到 30 天之间", i+1)
			}
			last = stage.Bps
		}
	}
	if p.Guard.Enabled {
		if p.Guard.MinSamples < 1 || p.Guard.MinSamples > 1_000_000 {
			return "熔断的最低样本数须在 1 到 1000000 之间"
		}
		if math.IsNaN(p.Guard.MaxFailurePct) || p.Guard.MaxFailurePct <= 0 || p.Guard.MaxFailurePct >= 100 {
			return "熔断的失败率须大于 0 且小于 100"
		}
		if p.Guard.WindowDays < 1 || p.Guard.WindowDays > ReleaseGuardMaxDays {
			return fmt.Sprintf("熔断的统计窗口须在 1 到 %d 天之间", ReleaseGuardMaxDays)
		}
	}
	return ""
}

// NextAt 从 stageAt 进入 stage 后，何时自动进入下一阶段；nil 表示不会自动推进。
func (p ReleaseRolloutPlan) NextAt(stage int, stageAt time.Time) *time.Time {
	if !p.Enabled || stage < 0 || stage >= len(p.Stages)-1 || p.Stages[stage].HoldMinutes <= 0 {
		return nil
	}
	next := stageAt.Add(time.Duration(p.Stages[stage].HoldMinutes) * time.Minute)
	return &next
}

// Tripped 失败率是否越线；返回失败率（百分数）供留痕。
func (g ReleaseRolloutGuard) Tripped(installed, failed int64) (bool, float64) {
	total := installed + failed
	if total <= 0 {
		return false, 0
	}
	rate := float64(failed) * 100 / float64(total)
	return g.Enabled && total >= g.MinSamples && rate > g.MaxFailurePct, rate
}

// ReleaseBpsToPct 万分位投影成整数百分比（旧字段）：非零不显示成 0，未满不显示成 100。
func ReleaseBpsToPct(bps int) int {
	switch {
	case bps <= 0:
		return 0
	case bps >= ReleaseRolloutFull:
		return 100
	}
	return min(max((bps+50)/100, 1), 99)
}

// FormatReleaseBps 12.5%、0.05%、100%。
func FormatReleaseBps(bps int) string {
	text := fmt.Sprintf("%.2f", float64(bps)/100)
	for len(text) > 0 && text[len(text)-1] == '0' {
		text = text[:len(text)-1]
	}
	if text[len(text)-1] == '.' {
		text = text[:len(text)-1]
	}
	return text + "%"
}

// ReleaseAssetMeta 安装包里读出来的事实，上传时由控制台解析、外链由服务端读取。用于发布前核对
// （包名、签名、版本码是否与以往一致），不参与下发判定。
type ReleaseAssetMeta struct {
	Kind         string   `json:"kind,omitempty"`
	FileName     string   `json:"fileName,omitempty"`
	AppName      string   `json:"appName,omitempty"`
	PackageName  string   `json:"packageName,omitempty"`
	VersionName  string   `json:"versionName,omitempty"`
	VersionCode  int64    `json:"versionCode,omitempty"`
	MinSdk       int      `json:"minSdk,omitempty"`
	TargetSdk    int      `json:"targetSdk,omitempty"`
	MinOSLabel   string   `json:"minOsLabel,omitempty"`
	NativeAbis   []string `json:"nativeAbis,omitempty"`
	SignerSHA256 string   `json:"signerSha256,omitempty"`
}

// 发布历史的动作。
const (
	ReleaseActionCreated     = "created"
	ReleaseActionUpdated     = "updated"
	ReleaseActionDuplicated  = "duplicated"
	ReleaseActionImported    = "imported"
	ReleaseActionPublished   = "published"
	ReleaseActionScheduled   = "scheduled"
	ReleaseActionPaused      = "paused"
	ReleaseActionResumed     = "resumed"
	ReleaseActionRevoked     = "revoked"
	ReleaseActionRollout     = "rollout"
	ReleaseActionPlan        = "plan"
	ReleaseActionStage       = "stage_advanced"
	ReleaseActionGuardPaused = "guard_paused"
	ReleaseActionDeleted     = "deleted"
)

// ReleaseHistoryEntry 一条操作记录；AdminID 为空表示由放量计划或熔断自动执行。
type ReleaseHistoryEntry struct {
	ID          int64          `json:"id"`
	AppID       int64          `json:"-"`
	ReleaseID   int64          `json:"releaseId"`
	Version     string         `json:"version"`
	VersionCode int64          `json:"versionCode"`
	Platform    string         `json:"platform"`
	Action      string         `json:"action"`
	Detail      map[string]any `json:"detail"`
	AdminID     *int64         `json:"adminId,omitempty"`
	AdminName   string         `json:"adminName,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// ReleaseHistoryPage 按 id 倒序的一页；NextCursor 为 0 表示没有更多。
type ReleaseHistoryPage struct {
	Items      []ReleaseHistoryEntry `json:"items"`
	NextCursor int64                 `json:"nextCursor"`
}

// 发布前检查的结论。
const (
	ReleaseCheckOK      = "ok"
	ReleaseCheckWarning = "warning"
	ReleaseCheckError   = "error"
)

// ReleaseCheckItem 一项发布前检查。
type ReleaseCheckItem struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Level   string `json:"level"`
	Message string `json:"message,omitempty"`
}

// ReleaseChecklist 发布前检查。Blocked 只反映 error 项，Publish 自己的硬性校验不在此列。
type ReleaseChecklist struct {
	Items    []ReleaseCheckItem `json:"items"`
	Errors   int                `json:"errors"`
	Warnings int                `json:"warnings"`
}

// ReleaseBulkResult 批量操作的逐条结果。
type ReleaseBulkResult struct {
	ID      int64  `json:"id"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// ReleaseDuplicateInput 复制成草稿：定向、说明、放量计划照搬，安装包不带过去。
type ReleaseDuplicateInput struct {
	Version     string `json:"version"`
	VersionCode int64  `json:"versionCode"`
	Platform    string `json:"platform"`
}

// ReleaseDimensionStat 某个维度下一个取值的漏斗。
type ReleaseDimensionStat struct {
	Value string `json:"value"`
	ReleaseFunnel
}

// 分维度统计的维度。
const (
	ReleaseDimensionSource = "source"
	ReleaseDimensionOS     = "os"
	ReleaseDimensionBrand  = "brand"
	ReleaseDimensionRegion = "region"
)

// ReleaseClientBucket 活跃客户端按某个取值的数量。
type ReleaseClientBucket struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Count int64  `json:"count"`
}

// ReleaseClientStats 近 N 天做过检测的客户端分布。
type ReleaseClientStats struct {
	Days      int                   `json:"days"`
	Platform  string                `json:"platform,omitempty"`
	Total     int64                 `json:"total"`
	SignedIn  int64                 `json:"signedIn"`
	Platforms []ReleaseClientBucket `json:"platforms"`
	Versions  []ReleaseClientBucket `json:"versions"`
	Systems   []ReleaseClientBucket `json:"systems"`
	Brands    []ReleaseClientBucket `json:"brands"`
	Regions   []ReleaseClientBucket `json:"regions"`
	Locales   []ReleaseClientBucket `json:"locales"`
}

// ReleaseReachReason 没有命中的原因与数量。
type ReleaseReachReason struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// ReleaseReachEstimate 受众预估：拿最近活跃的客户端逐个走一遍真实判定。
type ReleaseReachEstimate struct {
	Days int `json:"days"`
	// Total 近 N 天活跃的客户端总数；Sampled 参与计算的数量（超过上限时取最近活跃的那些）
	Total   int64 `json:"total"`
	Sampled int64 `json:"sampled"`
	// Targeted 符合定向条件（不计灰度）；Reached 再叠加灰度比例之后
	Targeted int64                `json:"targeted"`
	Reached  int64                `json:"reached"`
	Reasons  []ReleaseReachReason `json:"reasons"`
}
