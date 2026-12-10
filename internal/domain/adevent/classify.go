package adevent

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	eventIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	keyPattern     = regexp.MustCompile(`^[A-Za-z0-9_.:-]{0,64}$`)
)

// Formats 支持的广告形式。
func Formats() []string { return []string{FormatSplash, FormatRewarded} }

// Outcomes 全部结局，按漏斗顺序（控制台按这个顺序展示）。
func Outcomes() []string {
	return []string{OutcomeCompleted, OutcomeSkipped, OutcomeClicked, OutcomeShowFailed,
		OutcomeLoadFailed, OutcomeTimeout, OutcomeCancelled, OutcomeUnavailable}
}

// ValidFormat 是否是支持的广告形式。
func ValidFormat(format string) bool { return format == FormatSplash || format == FormatRewarded }

// ValidOutcome 是否是已知的结局。
func ValidOutcome(outcome string) bool {
	for _, item := range Outcomes() {
		if item == outcome {
			return true
		}
	}
	return false
}

// ValidEventID 8–64 位字母数字 _ -。
func ValidEventID(eventID string) bool { return eventIDPattern.MatchString(eventID) }

// SplashCompleteMs 开屏正常播完的阈值；0 或越界取默认值。
func SplashCompleteMs(configured int) int {
	if configured < MinSplashCompleteMs || configured > MaxSplashCompleteMs {
		return DefaultSplashCompleteMs
	}
	return configured
}

// Facts 判定结局要用的事实。
type Facts struct {
	Format    string
	Result    string
	Stage     string
	Loaded    bool
	Shown     bool
	Clicked   bool
	Completed bool
	Rewarded  bool
	ShowMs    int
}

// Verdict 判定结论。
type Verdict struct {
	Outcome   string
	FailStage string
	Loaded    bool
	Shown     bool
	Completed bool
	Skipped   bool
}

// Classify 一次尝试的结局。只有这一处判定，新老客户端、开屏与激励视频都走它。
//
//   - 不可用、取消、超时、失败按客户端报的结束方式与阶段归类；展示过之后的失败是展示失败（播放出错）。
//   - 激励视频：播到结尾是正常播完，否则是跳过（关闭得早；奖励可能已经拿到，Rewarded 照记）。
//   - 开屏：点击离开单列；SDK 的跳过与倒计时结束走同一个关闭回调，按展示时长不短于 completeMs 算播完。
//
// 事实之间互相矛盾时以更靠后的事实为准：展示过一定加载过。
func Classify(f Facts, completeMs int) Verdict {
	v := Verdict{Loaded: f.Loaded || f.Shown, Shown: f.Shown}
	switch f.Result {
	case ResultUnavailable:
		v.Outcome, v.FailStage = OutcomeUnavailable, StageInit
		v.Loaded, v.Shown = false, false
		return v
	case ResultCancelled:
		if !f.Shown {
			v.Outcome, v.FailStage = OutcomeCancelled, stageOr(f.Stage, StageLoad)
			return v
		}
		// 展示中页面没了：与提前关闭对用户是一回事
	case ResultTimeout:
		if !f.Shown {
			v.Outcome, v.FailStage = OutcomeTimeout, StageLoad
			v.Loaded = false
			return v
		}
	case ResultFailed:
		switch {
		case f.Shown && f.Format == FormatRewarded && (f.Completed || f.Rewarded):
			// 播放出错前已经播完或拿到了奖励：结局按播放算，错误照记
		case f.Shown || f.Stage == StageShow:
			v.Outcome, v.FailStage = OutcomeShowFailed, StageShow
			v.Loaded = true
			return v
		default:
			v.Outcome, v.FailStage = OutcomeLoadFailed, stageOr(f.Stage, StageLoad)
			if v.FailStage == StageShow {
				v.FailStage = StageLoad
			}
			v.Loaded = false
			return v
		}
	}
	if !v.Shown {
		// 报的是 ok 却没有展示：加载到了算展示失败，没加载到算加载失败
		if v.Loaded {
			v.Outcome, v.FailStage = OutcomeShowFailed, StageShow
		} else {
			v.Outcome, v.FailStage = OutcomeLoadFailed, StageLoad
		}
		return v
	}
	switch f.Format {
	case FormatSplash:
		switch {
		case f.Clicked:
			v.Outcome = OutcomeClicked
		case f.Completed || f.ShowMs >= SplashCompleteMs(completeMs):
			v.Outcome, v.Completed = OutcomeCompleted, true
		default:
			v.Outcome, v.Skipped = OutcomeSkipped, true
		}
	default:
		if f.Completed {
			v.Outcome, v.Completed = OutcomeCompleted, true
		} else {
			v.Outcome, v.Skipped = OutcomeSkipped, true
		}
	}
	return v
}

func stageOr(stage, fallback string) string {
	switch stage {
	case StageInit, StageLoad, StageShow:
		return stage
	}
	return fallback
}

// Normalize 清洗一条上报，返回落库的样子；不合法（eventId、形式不对）时 ok 为 false，整条丢弃。
// 账号不在这里定：由服务层按记录自带的广告用户标识与上报令牌认出来后填 UserID / BindSource。
func Normalize(in Input, client Client, now time.Time, splashCompleteMs int) (Event, bool) {
	eventID := strings.TrimSpace(in.EventID)
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if !ValidEventID(eventID) || !ValidFormat(format) {
		return Event{}, false
	}
	result := strings.ToLower(strings.TrimSpace(in.Result))
	switch result {
	case ResultOK, ResultFailed, ResultTimeout, ResultCancelled, ResultUnavailable:
	default:
		result = ResultOK
		if strings.TrimSpace(in.ErrorCode) != "" && !in.Shown {
			result = ResultFailed
		}
	}
	scene := Truncate(in.Scene, 64)
	if format == FormatSplash && scene == "" {
		scene = SceneLaunch
	}
	showMs := ClampMillis(in.ShowMs)
	verdict := Classify(Facts{
		Format:    format,
		Result:    result,
		Stage:     strings.ToLower(strings.TrimSpace(in.Stage)),
		Loaded:    in.Loaded,
		Shown:     in.Shown,
		Clicked:   in.Clicked,
		Completed: in.Completed,
		Rewarded:  in.Rewarded,
		ShowMs:    showMs,
	}, splashCompleteMs)
	event := Event{
		EventID:            eventID,
		Format:             format,
		Scene:              scene,
		PlacementID:        Truncate(in.PlacementID, 64),
		Outcome:            verdict.Outcome,
		FailStage:          verdict.FailStage,
		Loaded:             verdict.Loaded,
		Cached:             in.Cached && verdict.Loaded,
		Shown:              verdict.Shown,
		Clicked:            in.Clicked && verdict.Shown,
		Completed:          verdict.Completed,
		Skipped:            verdict.Skipped,
		Rewarded:           in.Rewarded && verdict.Shown && format == FormatRewarded,
		TransID:            Truncate(in.TransID, 128),
		ErrorCode:          Truncate(in.ErrorCode, 64),
		ErrorMessage:       Truncate(in.ErrorMsg, 256),
		LoadMs:             ClampMillis(in.LoadMs),
		ShowMs:             showMs,
		NetworkID:          Truncate(in.NetworkID, 32),
		NetworkName:        Truncate(in.NetworkName, 64),
		NetworkPlacementID: Truncate(in.NetworkPID, 128),
		ECPM:               ParseECPM(in.ECPM),
		Currency:           strings.ToUpper(Truncate(in.Currency, 8)),
		AppVersion:         Truncate(firstNonEmpty(in.AppVersion, client.AppVersion), 64),
		Platform:           strings.ToLower(Truncate(client.Platform, 16)),
		OSVersion:          Truncate(client.OSVersion, 64),
		DeviceBrand:        Truncate(client.Brand, 64),
		DeviceID:           Truncate(client.DeviceID, 128),
		ClientIP:           Truncate(client.ClientIP, 64),
		OccurredAt:         ClampOccurredAt(in.OccurredAt, now),
	}
	if event.Rewarded {
		event.RewardVerified = in.Verified
	}
	if !event.Shown {
		event.ShowMs = 0
		event.ECPM = 0
	}
	return event, true
}

// FromSplashStatus 老客户端的开屏记录（status：shown / clicked / failed / timeout）换成事实。
// 老客户端的 failed 不区分加载与展示，按它自己用的展示阶段错误码区分（与迁移 000194 搬旧数据的规则一致）。
func FromSplashStatus(status, errorCode string) (result, stage string, loaded, shown, clicked bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "shown":
		return ResultOK, "", true, true, false, true
	case "clicked":
		return ResultOK, "", true, true, true, true
	case "timeout":
		return ResultTimeout, StageLoad, false, false, false, true
	case "failed":
		switch strings.TrimSpace(errorCode) {
		case "no_show", "9903":
			return ResultFailed, StageShow, true, false, false, true
		case "not_ready":
			return ResultFailed, StageShow, false, false, false, true
		}
		return ResultFailed, StageLoad, false, false, false, true
	}
	return "", "", false, false, false, false
}

// LegacySplashStatus 开屏记录在老接口里的 status（管理端开屏记录、用户详情沿用）。
func LegacySplashStatus(outcome string) string {
	switch outcome {
	case OutcomeClicked:
		return "clicked"
	case OutcomeCompleted, OutcomeSkipped:
		return "shown"
	case OutcomeTimeout:
		return "timeout"
	}
	return "failed"
}

// ParseECPM 平台给的 eCPM 字符串；解析不了、负数或离谱的值按 0。
func ParseECPM(raw string) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1e7 {
		return 0
	}
	return math.Round(value*10000) / 10000
}

// ValidKey 筛选参数里的标识（场景、广告位、版本）是否安全可用。
func ValidKey(value string) bool { return keyPattern.MatchString(value) }

// ClampOccurredAt 客户端报来的发生时间：缺失、太早或在未来的都按收到的时间算。
func ClampOccurredAt(occurred *time.Time, now time.Time) time.Time {
	if occurred == nil || occurred.IsZero() {
		return now
	}
	if occurred.Before(now.Add(-MaxAge)) || occurred.After(now.Add(5*time.Minute)) {
		return now
	}
	return occurred.UTC()
}

// ClampMillis 负数归零，超过上限的按上限记。
func ClampMillis(value int) int {
	switch {
	case value < 0:
		return 0
	case value > MaxMillis:
		return MaxMillis
	}
	return value
}

// Truncate 去掉首尾空白并截断到给定字符数。
func Truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
