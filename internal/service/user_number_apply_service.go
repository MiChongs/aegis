package service

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	notificationdomain "aegis/internal/domain/notification"
	"aegis/internal/domain/usernumber"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 短号申请（docs/user-number.md「短号申请」）：用户端的申请页、查号与相关号码、空闲短号、提交与撤回；
// 管理端的审核列表、发放、不发放与批量处理；到期巡检挂在保留策略巡检的同一个循环里。

// UserNumberApplyState 申请页：开关与规则、我待审核的申请、最近的申请、被拒冷却、各位数的空闲数。
type UserNumberApplyState struct {
	Enabled bool  `json:"enabled"`
	Lengths []int `json:"lengths"`
	// HoldDays 提交后锁定几天；RejectCooldownHours 不发放后隔几小时再申请；FreezeDays 发放后旧号冻结几天
	HoldDays            int `json:"holdDays"`
	RejectCooldownHours int `json:"rejectCooldownHours"`
	FreezeDays          int `json:"freezeDays"`
	// ReasonMaxLength 申请理由最多几个字
	ReasonMaxLength int `json:"reasonMaxLength"`
	// Number 我现在的号码
	Number string `json:"number"`
	// Pending 待审核的那条（没有为空）；Recent 最近的申请（新的在前，最多 5 条）
	Pending *usernumber.Application  `json:"pending,omitempty"`
	Recent  []usernumber.Application `json:"recent"`
	// CooldownUntil 上次没发放，在这之前不能再申请（不在冷却中为空）
	CooldownUntil *time.Time `json:"cooldownUntil,omitempty"`
	// Stocks 各开放位数一共多少个、空闲多少个
	Stocks []pgrepo.UserNumberShortStock `json:"stocks"`
}

// UserNumberApplyRelated 一个相关号码。
type UserNumberApplyRelated struct {
	Number string `json:"number"`
	// Kind near 相近 / repeat 叠号 / prefix 同开头 / suffix 同结尾 / contains 包含；KindLabel 中文名
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"`
}

// UserNumberApplyCheck 申请页查一个号码。
type UserNumberApplyCheck struct {
	Number    string `json:"number"`
	Valid     bool   `json:"valid"`
	Available bool   `json:"available"`
	// Reason available / invalid_format / closed / leading_zero / self / taken / reserved / frozen / locked / applied / mine
	Reason   string `json:"reason"`
	Message  string `json:"message"`
	Tier     int    `json:"tier"`
	TierName string `json:"tierName"`
	// Related 号码不能申请时，和它相关的空闲短号（最多 12 个，按位数从短到长）
	Related []UserNumberApplyRelated `json:"related"`
}

var relatedKindLabels = map[string]string{
	usernumber.RelatedNear:     "相近",
	usernumber.RelatedRepeat:   "叠号",
	usernumber.RelatedPrefix:   "同开头",
	usernumber.RelatedSuffix:   "同结尾",
	usernumber.RelatedContains: "包含",
}

const (
	applyRecentLimit  = 5
	applyRelatedCount = 12
)

func (s *UserNumberService) applyZero(st *usernumber.Settings) bool {
	return st.LeadingZero == "" || st.LeadingZero == usernumber.LeadingZeroAllow
}

// applySettings 用户端申请用的设置：按这个人的会员身份换算（不在受众里时 Apply.Enabled 为假）。
// 第二个返回值是申请开放了、但他不在受众里时给他看的说明（「短号只有领航者用户可以申请」），其余情况为空。
func (s *UserNumberService) applySettings(ctx context.Context, appID, userID int64) (usernumber.Settings, string, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return st, "", err
	}
	member, err := s.pg.GetUserNumberMembership(ctx, appID, userID)
	if err != nil {
		return st, "", s.mapErr(err)
	}
	effective := st.ForMember(member)
	return effective, applyAudienceNotice(st, effective, s.audienceNames(ctx, appID)), nil
}

// applyAudienceNotice 申请开放了、但这个人不在受众里时给他看的说明（「短号只有领航者用户可以申请」）；
// 申请没开放或他在受众里时为空。[effective] 是按他的会员身份换算过的设置。
func applyAudienceNotice(st, effective usernumber.Settings, names numberAudienceNames) string {
	policy := st.Short.Apply
	if !policy.Enabled || len(policy.Lengths) == 0 || effective.Short.Apply.Enabled {
		return ""
	}
	return "短号只有" + names.label(policy.Audience, policy.TierID) + "用户可以申请"
}

// ApplyState 申请页。
func (s *UserNumberService) ApplyState(ctx context.Context, appID, userID int64) (*UserNumberApplyState, error) {
	st, _, err := s.applySettings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	rec, err := s.pg.GetUserNumber(ctx, appID, userID)
	if err != nil {
		return nil, s.mapErr(err)
	}
	policy := st.Short.Apply
	now := s.now()
	out := &UserNumberApplyState{Enabled: policy.Enabled && len(policy.Lengths) > 0, Lengths: append([]int{}, policy.Lengths...),
		HoldDays: policy.HoldDays, RejectCooldownHours: policy.RejectCooldownHours, FreezeDays: st.FreezeDays,
		ReasonMaxLength: usernumber.MaxApplyReasonRunes, Number: rec.Number, Stocks: []pgrepo.UserNumberShortStock{}}
	if out.Pending, err = s.pg.GetPendingUserNumberApplication(ctx, appID, userID, now); err != nil {
		return nil, err
	}
	s.decorateApplication(&st, out.Pending)
	if out.Recent, err = s.pg.ListMyUserNumberApplications(ctx, appID, userID, applyRecentLimit); err != nil {
		return nil, err
	}
	for i := range out.Recent {
		s.decorateApplication(&st, &out.Recent[i])
		out.Recent[i].DecidedBy = "" // 用户端不给管理员账号
	}
	if out.Pending == nil {
		last, err := s.pg.LastRejectedUserNumberApplication(ctx, appID, userID)
		if err != nil {
			return nil, err
		}
		out.CooldownUntil = policy.RejectCooldownUntil(last, now)
	}
	if out.Enabled {
		if out.Stocks, err = s.pg.UserNumberShortStocks(ctx, appID, policy.Lengths, s.applyZero(&st)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *UserNumberService) decorateApplication(st *usernumber.Settings, a *usernumber.Application) {
	if a == nil {
		return
	}
	cls := usernumber.Classify(a.Number, st)
	a.Tier, a.TierName = cls.Tier, cls.TierName
}

// ApplyFree 随机取一批空闲短号：length 为 0 时在全部开放位数里取，否则只取这个位数（没开放或不在受众里时为空）。
func (s *UserNumberService) ApplyFree(ctx context.Context, appID, userID int64, length, count int) ([]string, error) {
	st, _, err := s.applySettings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	policy := st.Short.Apply
	if !policy.Enabled {
		return []string{}, nil
	}
	lengths := policy.Lengths
	if length > 0 {
		if !policy.LengthOpen(length) {
			return []string{}, nil
		}
		lengths = []int{length}
	}
	count = min(max(count, 1), 30)
	return s.pg.SampleFreeShortNumbers(ctx, appID, lengths, s.applyZero(&st), count)
}

// ApplyCheck 申请页查号：能不能申请；不能时给一批相关的空闲短号。
func (s *UserNumberService) ApplyCheck(ctx context.Context, appID, userID int64, raw string) (*UserNumberApplyCheck, error) {
	st, closed, err := s.applySettings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	out := &UserNumberApplyCheck{Related: []UserNumberApplyRelated{}}
	if closed != "" {
		out.Reason, out.Message = usernumber.ApplyReasonClosed, closed
		return out, nil
	}
	number, err := usernumber.ParseNumber(raw)
	if err != nil || len(number) > usernumber.ShortMaxLength {
		out.Reason, out.Message = usernumber.ApplyReasonFormat, "短号须为 1–4 位数字"
		return out, nil
	}
	out.Number = number
	cls := usernumber.Classify(number, &st)
	out.Tier, out.TierName = cls.Tier, cls.TierName
	if ok, reason := st.ApplyNumberAllowed(number); !ok {
		out.Reason = reason
		out.Message = "这个位数的短号暂不开放申请"
		if reason == usernumber.ApplyReasonLeadingZero {
			out.Message = "首位为 0 的号码暂不开放申请"
		}
	} else {
		out.Valid = true
		if err := s.applyAvailability(ctx, appID, userID, out); err != nil {
			return nil, err
		}
	}
	if !out.Available && st.Short.Apply.Enabled {
		related, err := s.relatedFree(ctx, appID, number, &st)
		if err != nil {
			return nil, err
		}
		out.Related = related
	}
	return out, nil
}

// applyAvailability 填 Available / Reason / Message（号码本身已确认能申请）。
func (s *UserNumberService) applyAvailability(ctx context.Context, appID, userID int64, out *UserNumberApplyCheck) error {
	avail, err := s.pg.CheckUserNumber(ctx, appID, out.Number)
	if err != nil {
		return err
	}
	if avail.Hold != nil && avail.Hold.Kind == usernumber.HoldApply && avail.Hold.UserID != nil && *avail.Hold.UserID == userID {
		out.Reason, out.Message = usernumber.ApplyReasonMine, "这个号码在你的申请审核中"
		return nil
	}
	switch availErr := avail.Err(userID, false); {
	case availErr == nil:
		out.Available, out.Reason, out.Message = true, usernumber.ApplyReasonAvailable, "这个号码可以申请"
	case errors.Is(availErr, pgrepo.ErrUserNumberSame):
		out.Reason, out.Message = usernumber.ApplyReasonSelf, "这就是你现在的号码"
	case errors.Is(availErr, pgrepo.ErrUserNumberTaken):
		out.Reason, out.Message = usernumber.ApplyReasonTaken, "号码已被使用"
	case errors.Is(availErr, pgrepo.ErrUserNumberReserved):
		out.Reason, out.Message = usernumber.ApplyReasonReserved, "这个号码暂不开放"
	case errors.Is(availErr, pgrepo.ErrUserNumberFrozen):
		out.Reason, out.Message = usernumber.ApplyReasonFrozen, "这个号码冻结中，暂不可用"
	case errors.Is(availErr, pgrepo.ErrUserNumberLocked):
		out.Reason, out.Message = usernumber.ApplyReasonLocked, "这个号码正被别人锁定"
	case errors.Is(availErr, pgrepo.ErrUserNumberApplied):
		out.Reason, out.Message = usernumber.ApplyReasonApplied, "号码已有人申请，审核中"
	}
	return nil
}

// relatedFree 和 q 相关的空闲短号：造候选 → 一次查出空闲的 → 各类轮流挑。
func (s *UserNumberService) relatedFree(ctx context.Context, appID int64, q string, st *usernumber.Settings) ([]UserNumberApplyRelated, error) {
	candidates := usernumber.RelatedNumbers(q, st.Short.Apply.Lengths, s.applyZero(st))
	numbers := make([]string, len(candidates))
	for i, c := range candidates {
		numbers[i] = c.Number
	}
	free, err := s.pg.FreeUserNumbers(ctx, appID, numbers)
	if err != nil {
		return nil, err
	}
	freeSet := make(map[string]bool, len(free))
	for _, n := range free {
		freeSet[n] = true
	}
	available := make([]usernumber.RelatedCandidate, 0, len(free))
	for _, c := range candidates {
		if freeSet[c.Number] {
			available = append(available, c)
		}
	}
	out := []UserNumberApplyRelated{}
	for _, c := range usernumber.PickRelated(available, applyRelatedCount) {
		out = append(out, UserNumberApplyRelated{Number: c.Number, Kind: c.Kind, KindLabel: relatedKindLabels[c.Kind]})
	}
	return out, nil
}

// Apply 提交申请：号码立即锁定给申请人，等管理员审核。
func (s *UserNumberService) Apply(ctx context.Context, appID, userID int64, raw, reason string) (*usernumber.Application, error) {
	st, closed, err := s.applySettings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	if closed != "" {
		return nil, apperrors.New(errCodeUserNumberApplyClosed, http.StatusForbidden, closed)
	}
	number, err := usernumber.ParseNumber(raw)
	if err != nil || len(number) > usernumber.ShortMaxLength {
		return nil, apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest, "短号须为 1–4 位数字")
	}
	if ok, why := st.ApplyNumberAllowed(number); !ok {
		message := "这个位数的短号暂不开放申请"
		if why == usernumber.ApplyReasonLeadingZero {
			message = "首位为 0 的号码暂不开放申请"
		}
		return nil, apperrors.New(errCodeUserNumberApplyClosed, http.StatusForbidden, message)
	}
	text, ok := usernumber.CleanApplyText(reason, usernumber.MaxApplyReasonRunes)
	if !ok {
		return nil, apperrors.New(errCodeUserNumberApplyText, http.StatusBadRequest, "申请理由最多 100 个字")
	}
	app, err := s.pg.CreateUserNumberApplication(ctx, pgrepo.UserNumberApplyRequest{AppID: appID, UserID: userID, Number: number,
		Reason: text, Policy: st.Short.Apply, Quota: st.Short.Quota(len(number))}, s.now())
	if err != nil {
		return nil, s.mapErr(err)
	}
	s.decorateApplication(&st, app)
	return app, nil
}

// WithdrawApply 撤回自己待审核的申请，号码放出（不计被拒冷却）。
func (s *UserNumberService) WithdrawApply(ctx context.Context, appID, userID, id int64) (*usernumber.Application, error) {
	app, err := s.pg.WithdrawUserNumberApplication(ctx, appID, userID, id, s.now())
	if err != nil {
		return nil, s.mapErr(err)
	}
	if st, err := s.settings(ctx, appID); err == nil {
		s.decorateApplication(&st, app)
	}
	return app, nil
}

// ── 管理端 ──

// UserNumberApplicationView 审核列表的一行：申请、申请人资料与历史、会员档位。Avatar 由接口层填出网地址。
type UserNumberApplicationView struct {
	pgrepo.UserNumberApplicationRow
	Avatar string `json:"avatar,omitempty"`
	// CurrentTier / CurrentTierName 申请人当前号码的等级
	CurrentTier     int    `json:"currentTier"`
	CurrentTierName string `json:"currentTierName"`
	// Tiers 申请人名下仍生效的会员档位（带名字）；Lifetime 永久会员
	Tiers    []UserNumberAudience `json:"tiers"`
	Lifetime bool                 `json:"lifetime"`
}

// UserNumberApplicationPage 审核列表的一页与各状态的计数。
type UserNumberApplicationPage struct {
	Items  []UserNumberApplicationView `json:"items"`
	Total  int64                       `json:"total"`
	Page   int                         `json:"page"`
	Limit  int                         `json:"limit"`
	Counts map[string]int64            `json:"counts"`
	// Statuses 状态的顺序与中文名（筛选页签用）
	Statuses []UserNumberOriginView `json:"statuses"`
	// Policy 当前的申请设置（页签顶部的说明与开关提示）
	Policy usernumber.ApplyPolicy `json:"policy"`
}

// AdminApplications 审核列表（status 为空时全部：待审核的排前面、先来先审）。
func (s *UserNumberService) AdminApplications(ctx context.Context, appID int64, status, keyword string, page, size int) (*UserNumberApplicationPage, error) {
	status = strings.TrimSpace(status)
	if status != "" && !usernumber.ValidApplyStatus(status) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "申请状态不合法")
	}
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	limit, offset := numberPage(page, size)
	if page <= 0 {
		page = 1
	}
	rows, total, err := s.pg.ListUserNumberApplications(ctx, pgrepo.UserNumberApplicationQuery{AppID: appID, Status: status,
		Keyword: keyword, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	counts, err := s.pg.UserNumberApplicationCounts(ctx, appID)
	if err != nil {
		return nil, err
	}
	names := s.audienceNames(ctx, appID)
	out := &UserNumberApplicationPage{Items: make([]UserNumberApplicationView, 0, len(rows)), Total: total, Page: page, Limit: limit,
		Counts: counts, Policy: st.Short.Apply}
	for _, key := range usernumber.ApplyStatuses() {
		out.Statuses = append(out.Statuses, UserNumberOriginView{Key: key, Label: usernumber.ApplyStatusLabel(key)})
	}
	for _, row := range rows {
		view := UserNumberApplicationView{UserNumberApplicationRow: row, Tiers: []UserNumberAudience{}}
		s.decorateApplication(&st, &view.Application)
		if row.CurrentNumber != "" {
			cls := usernumber.Classify(row.CurrentNumber, &st)
			view.CurrentTier, view.CurrentTierName = cls.Tier, cls.TierName
		}
		if row.UserID > 0 {
			if member, err := s.pg.GetUserNumberMembership(ctx, appID, row.UserID); err == nil {
				view.Tiers, view.Lifetime = names.held(member), member.Lifetime
			} else if !errors.Is(err, pgrepo.ErrUserNumberUserNotFound) {
				s.log.Warn("load membership for number application failed", zap.Int64("userId", row.UserID), zap.Error(err))
			}
		}
		out.Items = append(out.Items, view)
	}
	return out, nil
}

// ApproveApplication 发放：换上申请的号（来源 apply，不扣权益、不看冷却，旧号冻结给本人），发站内信。
func (s *UserNumberService) ApproveApplication(ctx context.Context, appID, id int64, note, operator string) (*usernumber.Application, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	text, ok := usernumber.CleanApplyText(note, usernumber.MaxApplyDecisionRunes)
	if !ok {
		return nil, apperrors.New(errCodeUserNumberApplyText, http.StatusBadRequest, "备注最多 200 个字")
	}
	// 等级按号码判，在事务外先算（申请的号就是要换上的号）
	app, history, err := s.approveWithTier(ctx, appID, id, text, operator, &st)
	if err != nil {
		return nil, err
	}
	s.afterChange(appID, app.UserID)
	content := "你申请的短号 " + app.Number + " 已发放，现在就可以使用。"
	if history != nil && history.OldNumber != nil && st.FreezeDays > 0 {
		content += "原号码 " + *history.OldNumber + " 为你保留 " + strconv.Itoa(st.FreezeDays) + " 天，期间可在「我的号码」免费换回。"
	}
	if text != "" {
		content += "\n备注：" + text
	}
	s.notifyLevel(ctx, appID, app.UserID, "短号申请已通过", content, notificationdomain.LevelSuccess)
	return app, nil
}

func (s *UserNumberService) approveWithTier(ctx context.Context, appID, id int64, note, operator string, st *usernumber.Settings) (*usernumber.Application, *usernumber.History, error) {
	number, err := s.pg.UserNumberApplicationNumber(ctx, appID, id)
	if err != nil {
		return nil, nil, s.mapErr(err)
	}
	tier := usernumber.Classify(number, st).Tier
	app, history, err := s.pg.ApproveUserNumberApplication(ctx, pgrepo.UserNumberApplyDecision{AppID: appID, ID: id, Operator: operator, Note: note},
		*st, tier, s.now())
	if err != nil {
		return nil, nil, s.mapErr(err)
	}
	s.decorateApplication(st, app)
	return app, history, nil
}

// RejectApplication 不发放：原因必填，写进站内信；号码放出。
func (s *UserNumberService) RejectApplication(ctx context.Context, appID, id int64, reason, operator string) (*usernumber.Application, error) {
	text, ok := usernumber.CleanApplyText(reason, usernumber.MaxApplyDecisionRunes)
	if !ok || text == "" {
		return nil, apperrors.New(errCodeUserNumberApplyText, http.StatusBadRequest, "请填写不发放的原因（最多 200 个字）")
	}
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	app, err := s.pg.RejectUserNumberApplication(ctx, pgrepo.UserNumberApplyDecision{AppID: appID, ID: id, Operator: operator, Note: text}, s.now())
	if err != nil {
		return nil, s.mapErr(err)
	}
	s.decorateApplication(&st, app)
	content := "你申请的短号 " + app.Number + " 未通过审核。\n原因：" + text
	if hours := st.Short.Apply.RejectCooldownHours; hours > 0 {
		content += "\n" + strconv.Itoa(hours) + " 小时后可以重新申请。"
	}
	s.notifyLevel(ctx, appID, app.UserID, "短号申请未通过", content, notificationdomain.LevelWarning)
	return app, nil
}

// UserNumberApplyBatchResult 批量处理的结果。
type UserNumberApplyBatchResult struct {
	Done   []int64                   `json:"done"`
	Failed []UserNumberApplyBatchErr `json:"failed"`
}

// UserNumberApplyBatchErr 一条没处理成功的原因。
type UserNumberApplyBatchErr struct {
	ID      int64  `json:"id"`
	Message string `json:"message"`
}

// 批量处理的动作。
const (
	ApplyActionApprove = "approve"
	ApplyActionReject  = "reject"
)

// BatchDecideApplications 逐条发放或不发放（最多 100 条），每条各自一个事务，失败的写明原因。
func (s *UserNumberService) BatchDecideApplications(ctx context.Context, appID int64, ids []int64, action, text, operator string) (*UserNumberApplyBatchResult, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "一次处理 1–100 条")
	}
	if action != ApplyActionApprove && action != ApplyActionReject {
		return nil, apperrors.New(40000, http.StatusBadRequest, "action 只能是 approve 或 reject")
	}
	if action == ApplyActionReject {
		if cleaned, ok := usernumber.CleanApplyText(text, usernumber.MaxApplyDecisionRunes); !ok || cleaned == "" {
			return nil, apperrors.New(errCodeUserNumberApplyText, http.StatusBadRequest, "请填写不发放的原因（最多 200 个字）")
		}
	}
	out := &UserNumberApplyBatchResult{Done: []int64{}, Failed: []UserNumberApplyBatchErr{}}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		var err error
		if action == ApplyActionApprove {
			_, err = s.ApproveApplication(ctx, appID, id, text, operator)
		} else {
			_, err = s.RejectApplication(ctx, appID, id, text, operator)
		}
		if err != nil {
			out.Failed = append(out.Failed, UserNumberApplyBatchErr{ID: id, Message: applyBatchMessage(err)})
			continue
		}
		out.Done = append(out.Done, id)
	}
	return out, nil
}

// applyBatchMessage 业务错误给中文提示，其余（数据库错误等）给一句通用的，不把内部错误原文交给控制台。
func applyBatchMessage(err error) string {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.Message
	}
	return "处理失败，请稍后重试"
}

// ExpireApplications 把到期还没处理的申请标成已过期、放出号码，并给申请人发站内信（每轮最多 500 条）。
func (s *UserNumberService) ExpireApplications(ctx context.Context) error {
	expired, err := s.pg.ExpireUserNumberApplications(ctx, s.now(), 500)
	if err != nil {
		return err
	}
	for _, a := range expired {
		if a.UserID == 0 {
			continue
		}
		s.notifyLevel(ctx, a.AppID, a.UserID, "短号申请已过期",
			"你申请的短号 "+a.Number+" 在审核期限内没有处理，号码已放出。你可以在「我的号码」重新申请。", notificationdomain.LevelInfo)
	}
	return nil
}
