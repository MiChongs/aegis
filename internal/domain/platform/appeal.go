package platform

import (
	"errors"
	"time"
)

// ── 申诉对话 ──

const (
	MessageSideApp      = "app"
	MessageSidePlatform = "platform"
	MessageSideSystem   = "system"
)

const (
	MessageKindMessage     = "message"
	MessageKindRequestInfo = "request_info"
	MessageKindStatus      = "status"
	MessageKindDecision    = "decision"
)

// AppealMessage 申诉对话里的一条。Internal 为真的只在平台侧可见。
type AppealMessage struct {
	ID            int64        `json:"id"`
	AppealID      int64        `json:"appealId"`
	AppID         int64        `json:"appid"`
	Side          string       `json:"side"`
	Kind          string       `json:"kind"`
	AuthorAdminID *int64       `json:"authorAdminId,omitempty"`
	AuthorName    string       `json:"authorName,omitempty"`
	Content       string       `json:"content"`
	Attachments   []Attachment `json:"attachments"`
	Internal      bool         `json:"internal"`
	CreatedAt     time.Time    `json:"createdAt"`
}

// ForApp 应用侧视图：平台一方的作者统一显示为「平台」。
func (m AppealMessage) ForApp() AppealMessage {
	if m.Side != MessageSideApp {
		m.AuthorAdminID = nil
		m.AuthorName = "平台"
	}
	return m
}

// AppealMessageInput 发一条申诉消息。
type AppealMessageInput struct {
	Content     string       `json:"content"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// Internal 平台内部备注（只对平台侧可用）
	Internal bool `json:"internal"`
	// RequestInfo 要求申诉方补充材料：申诉转入待补充、处理时限暂停（只对平台侧可用）
	RequestInfo bool `json:"requestInfo"`
}

// AppealDetail 申诉详情（平台侧）。
type AppealDetail struct {
	Appeal     Appeal          `json:"appeal"`
	Messages   []AppealMessage `json:"messages"`
	Governance Governance      `json:"governance"`
	Parent     *Appeal         `json:"parent,omitempty"`
	// History 该应用的其它申诉（新的在前）
	History []Appeal `json:"history"`
	Case    *Case    `json:"case,omitempty"`
	Credit  Credit   `json:"credit"`
	// CanReview 当前管理员能否裁决这份申诉；不能时 ReviewBlockedReason 写明原因
	CanReview           bool   `json:"canReview"`
	ReviewBlockedReason string `json:"reviewBlockedReason,omitempty"`
}

// AppAppealDetail 申诉详情（应用侧）。
type AppAppealDetail struct {
	Appeal   Appeal          `json:"appeal"`
	Messages []AppealMessage `json:"messages"`
	Parent   *Appeal         `json:"parent,omitempty"`
}

// ── 申诉资格 ──

// 不能申诉的原因。
const (
	AppealBlockNotGoverned = "not_governed"
	AppealBlockOpen        = "open_appeal"
	AppealBlockLimit       = "limit_reached"
	AppealBlockCooldown    = "cooldown"
)

// AppealEligibility 应用此刻能否提交申诉、能否申请复审。
// 应用侧的按钮状态与 SubmitAppeal 的拒绝理由是同一个判据。
type AppealEligibility struct {
	CanSubmit     bool       `json:"canSubmit"`
	BlockedReason string     `json:"blockedReason,omitempty"`
	Message       string     `json:"message,omitempty"`
	Used          int        `json:"used"`
	MaxPerEpisode int        `json:"maxPerEpisode"`
	Remaining     int        `json:"remaining"`
	NextAllowedAt *time.Time `json:"nextAllowedAt,omitempty"`
	OpenAppealID  *int64     `json:"openAppealId,omitempty"`
	MinLength     int        `json:"minLength"`
	MaxLength     int        `json:"maxLength"`
	SLAHours      int        `json:"slaHours"`

	CanEscalate      bool       `json:"canEscalate"`
	EscalateAppealID *int64     `json:"escalateAppealId,omitempty"`
	EscalateDeadline *time.Time `json:"escalateDeadline,omitempty"`
}

// EvaluateAppealEligibility 判定申诉资格。appeals 是该应用的全部申诉（顺序不限）。
//
// 「一段治理」从当前治理状态的 startAt 算起：解除后再次被治理是新的一段，次数重新计。
// 撤回的申诉也计入次数 —— 否则「提交 → 撤回 → 再提交」可以无限刷新审核队列。
func EvaluateAppealEligibility(policy AppealPolicy, gov Governance, appeals []Appeal, now time.Time) AppealEligibility {
	result := AppealEligibility{
		MaxPerEpisode: policy.MaxPerEpisode,
		MinLength:     policy.MinLength,
		MaxLength:     policy.MaxLength,
		SLAHours:      policy.SLAHours,
	}
	if gov.IsActive() {
		result.BlockedReason = AppealBlockNotGoverned
		result.Message = "当前没有生效中的平台治理，无需申诉"
		return result
	}

	inEpisode := func(a Appeal) bool {
		return gov.StartAt == nil || !a.CreatedAt.Before(*gov.StartAt)
	}

	var latestRejected *Appeal
	hasChild := map[int64]bool{}
	for i := range appeals {
		item := appeals[i]
		if item.ParentAppealID != nil {
			hasChild[*item.ParentAppealID] = true
		}
		if AppealOpen(item.Status) {
			id := item.ID
			result.OpenAppealID = &id
		}
		if !inEpisode(item) {
			continue
		}
		if item.Level <= 1 {
			result.Used++
		}
		if item.Status == AppealStatusRejected && item.ReviewedAt != nil {
			if latestRejected == nil || item.ReviewedAt.After(*latestRejected.ReviewedAt) {
				latestRejected = &appeals[i]
			}
		}
	}
	result.Remaining = policy.MaxPerEpisode - result.Used
	if result.Remaining < 0 {
		result.Remaining = 0
	}

	// 复审资格：最近一次被驳回的是初审、在复审窗口内、还没有复审过
	if policy.SecondLevel && result.OpenAppealID == nil && latestRejected != nil &&
		latestRejected.Level <= 1 && !hasChild[latestRejected.ID] {
		deadline := latestRejected.ReviewedAt.Add(time.Duration(policy.SecondLevelWindowDays) * 24 * time.Hour)
		if now.Before(deadline) {
			id := latestRejected.ID
			result.CanEscalate = true
			result.EscalateAppealID = &id
			result.EscalateDeadline = &deadline
		}
	}

	switch {
	case result.OpenAppealID != nil:
		result.BlockedReason = AppealBlockOpen
		result.Message = "已有一份申诉正在办理，请等待处理结果"
	case result.Remaining <= 0:
		result.BlockedReason = AppealBlockLimit
		result.Message = "本次治理的申诉次数已用完"
	case latestRejected != nil && policy.CooldownHours > 0 &&
		now.Before(latestRejected.ReviewedAt.Add(time.Duration(policy.CooldownHours)*time.Hour)):
		next := latestRejected.ReviewedAt.Add(time.Duration(policy.CooldownHours) * time.Hour)
		result.BlockedReason = AppealBlockCooldown
		result.NextAllowedAt = &next
		result.Message = "上一次申诉被驳回不久，请稍后再提交"
	default:
		result.CanSubmit = true
	}
	return result
}

// ── 部分通过 ──

// ErrPartialRelief 减轻措施不成立时的错误（服务层转成 400）。
type ErrPartialRelief struct{ msg string }

func (e ErrPartialRelief) Error() string { return e.msg }

func partialErr(msg string) error { return ErrPartialRelief{msg: msg} }

// ResolvePartialRelief 校验部分通过的减轻措施并解析出目标档位、限制项与到期时刻。
//
// 「部分通过」必须真的更轻：档位更低、限制项更少、或者更早到期，至少占一样；
// 并且哪一样都不能更重 —— 限制项必须是当前的子集，期限不能晚于当前到期时刻。
func ResolvePartialRelief(current Governance, relief PartialRelief, now time.Time) (string, Restrictions, *time.Time, error) {
	if current.IsActive() {
		return "", Restrictions{}, nil, partialErr("该应用当前没有生效中的治理")
	}
	target := relief.State
	switch target {
	case StateRestricted, StateFrozen, StateSuspended:
	default:
		return "", Restrictions{}, nil, partialErr("减轻后的档位只能是部分受限、冻结或停运")
	}
	if StateSeverity(target) > StateSeverity(current.State) {
		return "", Restrictions{}, nil, partialErr("减轻后的档位不能比当前更重")
	}

	restrictions := PresetRestrictions(target)
	if target == StateRestricted {
		if relief.Restrictions == nil {
			restrictions = current.Restrictions
		} else {
			restrictions = *relief.Restrictions
		}
	}
	if !restrictions.Any() {
		return "", Restrictions{}, nil, partialErr("减轻后至少保留一项限制；要全部解除请选择通过")
	}
	if !restrictionsSubset(restrictions, current.Restrictions) {
		return "", Restrictions{}, nil, partialErr("减轻后的限制项只能从当前限制里减少，不能新增")
	}

	var endAt *time.Time
	switch {
	case relief.EndAt != nil:
		value := relief.EndAt.UTC()
		endAt = &value
	case relief.DurationSeconds > 0:
		value := now.Add(time.Duration(relief.DurationSeconds) * time.Second)
		endAt = &value
	}
	if endAt != nil && !endAt.After(now.Add(time.Minute)) {
		return "", Restrictions{}, nil, partialErr("到期时间必须晚于当前时间至少 1 分钟")
	}
	if current.EndAt != nil && (endAt == nil || endAt.After(*current.EndAt)) {
		return "", Restrictions{}, nil, partialErr("减轻措施的期限不能晚于当前到期时间")
	}

	lighterState := StateSeverity(target) < StateSeverity(current.State)
	fewer := len(restrictions.Codes()) < len(current.Restrictions.Codes())
	earlier := endAt != nil && (current.EndAt == nil || endAt.Before(*current.EndAt))
	if !lighterState && !fewer && !earlier {
		return "", Restrictions{}, nil, partialErr("减轻措施与当前治理相同：请降低档位、减少限制项或提前到期")
	}
	return target, restrictions, endAt, nil
}

// IsPartialReliefError 判断是否为减轻措施校验错误。
func IsPartialReliefError(err error) bool {
	var target ErrPartialRelief
	return errors.As(err, &target)
}

func restrictionsSubset(sub, super Restrictions) bool {
	for _, code := range sub.Codes() {
		if !super.Blocks(code) {
			return false
		}
	}
	return true
}
