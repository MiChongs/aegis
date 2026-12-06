package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	notificationdomain "aegis/internal/domain/notification"
	"aegis/internal/domain/usernumber"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 号码规则（docs/user-number.md「短号」「号码规则」「保留策略」）：会员档位的名字、判定结论的视图、
// 管理端的预览 / 统计 / 库存 / 改动日志 / 批量保留 / 收回，以及失去资格后的巡检收回。

// ── 受众的名字 ──

// UserNumberAudience 一类人（控制台对照表的一列）。
type UserNumberAudience struct {
	Key      string `json:"key"`
	Audience string `json:"audience"`
	TierID   int64  `json:"tierId,omitempty"`
	Label    string `json:"label"`
}

// numberAudienceNames 会员档位 ID → 名字（按应用读一次）。
type numberAudienceNames map[int64]string

func (s *UserNumberService) audienceNames(ctx context.Context, appID int64) numberAudienceNames {
	out := numberAudienceNames{}
	tiers, err := s.pg.ListVipTiers(ctx, appID)
	if err != nil {
		s.log.Warn("list vip tiers for number rules failed", zap.Int64("appId", appID), zap.Error(err))
		return out
	}
	for _, t := range tiers {
		out[t.ID] = t.Name
	}
	return out
}

func (n numberAudienceNames) label(audience string, tierID int64) string {
	if audience == usernumber.AudienceTier {
		if name, ok := n[tierID]; ok {
			return name
		}
		return "档位 #" + strconv.FormatInt(tierID, 10) + "（已删除）"
	}
	return usernumber.AudienceLabel(audience, "")
}

func (n numberAudienceNames) of(list []usernumber.Access) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, n.label(a.Audience, a.TierID))
	}
	return out
}

func (n numberAudienceNames) held(m usernumber.Membership) []UserNumberAudience {
	out := []UserNumberAudience{}
	for _, id := range m.Tiers {
		out = append(out, UserNumberAudience{Key: usernumber.AudienceKey(usernumber.AudienceTier, id), Audience: usernumber.AudienceTier,
			TierID: id, Label: n.label(usernumber.AudienceTier, id)})
	}
	return out
}

// columns 对照表的列：非会员、任意会员、永久会员，再加每个会员档位。
func (n numberAudienceNames) columns(order []int64) []UserNumberAudience {
	out := []UserNumberAudience{
		{Key: usernumber.AudienceNonMember, Audience: usernumber.AudienceNonMember, Label: "非会员"},
		{Key: usernumber.AudienceMember, Audience: usernumber.AudienceMember, Label: "会员（不分档位）"},
		{Key: usernumber.AudienceLifetime, Audience: usernumber.AudienceLifetime, Label: "永久会员"},
	}
	for _, id := range order {
		out = append(out, UserNumberAudience{Key: usernumber.AudienceKey(usernumber.AudienceTier, id), Audience: usernumber.AudienceTier,
			TierID: id, Label: n.label(usernumber.AudienceTier, id)})
	}
	return out
}

// membershipOf 一列对应的典型会员事实（预览用）。
func membershipOf(col UserNumberAudience) usernumber.Membership {
	switch col.Audience {
	case usernumber.AudienceMember:
		return usernumber.Membership{Member: true}
	case usernumber.AudienceLifetime:
		return usernumber.Membership{Member: true, Lifetime: true}
	case usernumber.AudienceTier:
		return usernumber.Membership{Member: true, Tiers: []int64{col.TierID}}
	}
	return usernumber.Membership{}
}

// ── 视图 ──

// UserNumberRuleBrief 一条规则的简要（号码按它取得时展示）。
type UserNumberRuleBrief struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Match   string `json:"match"`
	Enabled bool   `json:"enabled"`
	// Exists 规则还在不在（删掉的规则只剩 ID）
	Exists bool `json:"exists"`
}

func ruleBrief(st *usernumber.Settings, id string) *UserNumberRuleBrief {
	if id == "" {
		return nil
	}
	rule := st.FindRule(id)
	if rule == nil {
		return &UserNumberRuleBrief{ID: id, Name: "已删除的规则"}
	}
	return &UserNumberRuleBrief{ID: rule.ID, Name: rule.Name, Match: usernumber.DescribeMatcher(rule.Match), Enabled: rule.Enabled, Exists: true}
}

// UserNumberAccessView 一条对这个人生效的号码规则。
type UserNumberAccessView struct {
	Rule      string          `json:"rule"`
	Name      string          `json:"name"`
	Match     string          `json:"match"`
	Tier      *int            `json:"tier,omitempty"`
	Pick      bool            `json:"pick"`
	Draw      bool            `json:"draw"`
	Cost      usernumber.Cost `json:"cost"`
	CostLabel string          `json:"costLabel"`
	// Audience 这条对照的受众（「SVIP」「任意会员」）
	Audience string `json:"audience"`
	// Lengths 这条规则明确列出的位数
	Lengths []int `json:"lengths,omitempty"`
}

func accessViews(st *usernumber.Settings, m usernumber.Membership, names numberAudienceNames) []UserNumberAccessView {
	out := []UserNumberAccessView{}
	for i := range st.Rules {
		rule := &st.Rules[i]
		if !rule.Enabled {
			continue
		}
		for _, a := range rule.Access {
			if !a.Includes(m) {
				continue
			}
			if a.Pick || a.Draw {
				out = append(out, UserNumberAccessView{Rule: rule.ID, Name: rule.Name, Match: usernumber.DescribeMatcher(rule.Match),
					Tier: rule.Tier, Pick: a.Pick, Draw: a.Draw, Cost: a.Cost, CostLabel: usernumber.CostLabel(a.Cost),
					Audience: names.label(a.Audience, a.TierID), Lengths: rule.Match.Lengths})
			}
			break
		}
	}
	return out
}

// verdictErr 判定结论拦下时的业务错误（换号）。
func (s *UserNumberService) verdictErr(ctx context.Context, appID int64, st *usernumber.Settings, v usernumber.Verdict) error {
	switch v.Blocked {
	case "":
		return nil
	case usernumber.BlockShortClosed:
		return apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest, "这个位数的短号暂未开放")
	case usernumber.BlockLength:
		return apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest,
			"号码须为 "+strconv.Itoa(st.MinLength)+"–"+strconv.Itoa(st.MaxLength)+" 位")
	case usernumber.BlockAdminOnly:
		return apperrors.New(errCodeUserNumberHeld, http.StatusConflict, "这个号码暂不开放")
	case usernumber.BlockLeadingZero:
		if st.LeadingZero == usernumber.LeadingZeroAdmin {
			return apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest, "首位为 0 的号码只能由管理员指定")
		}
		return apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest, "这个应用不开放首位为 0 的号码")
	}
	if v.BlockedBy == nil {
		return apperrors.New(errCodeUserNumberHeld, http.StatusConflict, "这个号码暂不开放")
	}
	need := s.audienceNames(ctx, appID).of(v.BlockedBy.Access)
	return apperrors.New(errCodeUserNumberRuleLocked, http.StatusForbidden, "这个号码只开放给："+strings.Join(need, "、"))
}

// ── 目录 ──

// UserNumberRuleCatalog 规则编辑器要用的目录。
type UserNumberRuleCatalog struct {
	MatcherKinds []usernumber.KeyLabel `json:"matcherKinds"`
	Anchors      []usernumber.KeyLabel `json:"anchors"`
	Birthdays    []usernumber.KeyLabel `json:"birthdays"`
	Audiences    []UserNumberAudience  `json:"audiences"`
	CostKinds    []usernumber.KeyLabel `json:"costKinds"`
	Retentions   []usernumber.KeyLabel `json:"retentions"`
	MaxRules     int                   `json:"maxRules"`
}

func (s *UserNumberService) ruleCatalog(ctx context.Context, appID int64) UserNumberRuleCatalog {
	names := s.audienceNames(ctx, appID)
	order := s.tierOrder(ctx, appID)
	audiences := []UserNumberAudience{{Key: usernumber.AudienceAll, Audience: usernumber.AudienceAll, Label: "所有人"}}
	audiences = append(audiences, names.columns(order)...)
	return UserNumberRuleCatalog{
		MatcherKinds: usernumber.MatcherKinds(),
		Anchors: []usernumber.KeyLabel{{Key: usernumber.AnchorTail, Label: "尾部"}, {Key: usernumber.AnchorHead, Label: "开头"},
			{Key: usernumber.AnchorFull, Label: "整号"}, {Key: usernumber.AnchorAny, Label: "任意位置"}},
		Birthdays: []usernumber.KeyLabel{{Key: usernumber.BirthdayMMDD, Label: "月日（MMDD）"}, {Key: usernumber.BirthdayYYMMDD, Label: "年月日（YYMMDD）"},
			{Key: usernumber.BirthdayYYYYMMDD, Label: "完整日期（YYYYMMDD）"}},
		Audiences: audiences,
		CostKinds: []usernumber.KeyLabel{{Key: usernumber.CostDefault, Label: "按等级用改号卡 / 靓号券"}, {Key: usernumber.CostFree, Label: "免费"},
			{Key: usernumber.CostRight, Label: "指定权益 × 数量"}, {Key: usernumber.CostPoints, Label: "积分"}},
		Retentions: []usernumber.KeyLabel{{Key: usernumber.RetentionInherit, Label: "跟随应用默认"}, {Key: usernumber.RetentionKeep, Label: "照常持有"},
			{Key: usernumber.RetentionReclaim, Label: "宽限期后收回"}},
		MaxRules: usernumber.MaxRules,
	}
}

// tierOrder 会员档位按控制台的排序。
func (s *UserNumberService) tierOrder(ctx context.Context, appID int64) []int64 {
	tiers, err := s.pg.ListVipTiers(ctx, appID)
	if err != nil {
		return nil
	}
	out := make([]int64, 0, len(tiers))
	for _, t := range tiers {
		out = append(out, t.ID)
	}
	return out
}

// ── 预览 ──

// UserNumberPreviewRequest 预览：一份（可以是未保存的）设置 + 一个号码 + 可选的用户。
type UserNumberPreviewRequest struct {
	// Settings 草稿；为空时用已保存的
	Settings *usernumber.Settings `json:"settings"`
	Number   string               `json:"number"`
	// UserID 按这个人此刻的会员事实再判一次（管理端主键）
	UserID int64 `json:"userId"`
}

// UserNumberPreviewCell 一类人（或一个人）对这个号码的结论。
type UserNumberPreviewCell struct {
	UserNumberAudience
	Blocked   string           `json:"blocked,omitempty"`
	Message   string           `json:"message"`
	Rule      string           `json:"rule,omitempty"`
	RuleName  string           `json:"ruleName,omitempty"`
	Pick      bool             `json:"pick"`
	Draw      bool             `json:"draw"`
	Cost      *usernumber.Cost `json:"cost,omitempty"`
	CostLabel string           `json:"costLabel,omitempty"`
	// CooldownDays 这类人的换号冷却
	CooldownDays int `json:"cooldownDays"`
	// Retention 按所属规则取得后，失去资格时怎么处理
	Retention *usernumber.Retention `json:"retention,omitempty"`
}

// UserNumberRuleHit 命中这个号码的一条规则。
type UserNumberRuleHit struct {
	Rule      string   `json:"rule"`
	Name      string   `json:"name"`
	Priority  int      `json:"priority"`
	Exclusive bool     `json:"exclusive"`
	Tier      *int     `json:"tier,omitempty"`
	Audiences []string `json:"audiences"`
}

// UserNumberPreviewNumber 一个号码的预览。
type UserNumberPreviewNumber struct {
	Number       string                  `json:"number"`
	Length       int                     `json:"length"`
	Short        bool                    `json:"short"`
	Tier         int                     `json:"tier"`
	TierName     string                  `json:"tierName"`
	TierRule     string                  `json:"tierRule,omitempty"`
	Patterns     []string                `json:"patterns"`
	PatternNames []string                `json:"patternNames"`
	Matched      []UserNumberRuleHit     `json:"matched"`
	Matrix       []UserNumberPreviewCell `json:"matrix"`
	User         *UserNumberPreviewCell  `json:"user,omitempty"`
	// PlainDefault 这个号能不能被当成默认号发给新用户（只对默认位数有意义）
	PlainDefault bool `json:"plainDefault"`
	// Owner / Hold 现在谁在用、有没有占用（按已保存的数据）
	OwnerID      int64            `json:"ownerId,omitempty"`
	OwnerAccount string           `json:"ownerAccount,omitempty"`
	Hold         *usernumber.Hold `json:"hold,omitempty"`
}

// UserNumberPreview 预览结果：整份设置的体检 + 号码的判定。
type UserNumberPreview struct {
	Issues    []usernumber.Issue       `json:"issues"`
	PlainDeny []string                 `json:"plainDeny"`
	Columns   []UserNumberAudience     `json:"columns"`
	Number    *UserNumberPreviewNumber `json:"number,omitempty"`
}

var blockMessages = map[string]string{
	usernumber.BlockShortClosed: "这个位数的短号没有开放",
	usernumber.BlockLength:      "位数不在普通范围，也没有规则明确放开",
	usernumber.BlockRule:        "命中独占规则，不在对照里",
	usernumber.BlockAdminOnly:   "命中独占规则且没有对照：只能由管理员指定",
	usernumber.BlockLeadingZero: "首位为 0 的号码没有对用户开放",
}

// Preview 体检一份设置，并给出一个号码对每一类人（以及一个具体的人）的结论。只算不写。
func (s *UserNumberService) Preview(ctx context.Context, appID int64, req UserNumberPreviewRequest) (*UserNumberPreview, error) {
	var st usernumber.Settings
	if req.Settings != nil {
		st = *req.Settings
	} else {
		saved, err := s.settings(ctx, appID)
		if err != nil {
			return nil, err
		}
		st = saved
	}
	st.Normalize()
	names := s.audienceNames(ctx, appID)
	order := s.tierOrder(ctx, appID)
	known := make([]int64, 0, len(names))
	for id := range names {
		known = append(known, id)
	}
	out := &UserNumberPreview{Issues: st.Inspect(known), PlainDeny: st.PlainDeny, Columns: names.columns(order)}
	if out.PlainDeny == nil {
		out.PlainDeny = []string{}
	}
	if err := st.Validate(); err != nil && usernumber.FirstError(out.Issues) == nil {
		out.Issues = append([]usernumber.Issue{{Level: usernumber.IssueError, Message: err.Error()}}, out.Issues...)
	}
	raw := strings.TrimSpace(req.Number)
	if raw == "" {
		return out, nil
	}
	number, err := usernumber.ParseNumber(raw)
	if err != nil {
		return nil, apperrors.New(errCodeUserNumberInvalid, http.StatusBadRequest, "号码须为 1–12 位纯数字")
	}
	d := number
	cls := usernumber.Classify(number, &st)
	pn := &UserNumberPreviewNumber{Number: number, Length: len(d), Short: len(d) <= usernumber.ShortMaxLength,
		Tier: cls.Tier, TierName: cls.TierName, TierRule: cls.TierRule, Patterns: cls.Patterns, PatternNames: patternNames(cls.Patterns),
		Matched: []UserNumberRuleHit{}, Matrix: []UserNumberPreviewCell{}}
	pn.PlainDefault = len(d) == st.DefaultLength && st.IsPlainDefault(number)
	for i := range st.Rules {
		rule := &st.Rules[i]
		if !rule.Enabled || !rule.Match.Matches(d) {
			continue
		}
		pn.Matched = append(pn.Matched, UserNumberRuleHit{Rule: rule.ID, Name: rule.Name, Priority: i + 1, Exclusive: rule.Exclusive,
			Tier: rule.Tier, Audiences: names.of(rule.Access)})
	}
	cell := func(col UserNumberAudience, m usernumber.Membership) UserNumberPreviewCell {
		v := st.Judge(number, m)
		c := UserNumberPreviewCell{UserNumberAudience: col, Blocked: v.Blocked, CooldownDays: st.CooldownFor(m)}
		if v.Blocked != "" {
			c.Message = blockMessages[v.Blocked]
			if v.BlockedBy != nil {
				c.RuleName = v.BlockedBy.Name
				c.Rule = v.BlockedBy.ID
				if v.Blocked == usernumber.BlockRule {
					c.Message = "只开放给：" + strings.Join(names.of(v.BlockedBy.Access), "、")
				}
			}
			return c
		}
		c.Pick, c.Draw = v.CanPick(), v.CanDraw()
		cost := v.Cost()
		c.Cost, c.CostLabel = &cost, usernumber.CostLabel(cost)
		if cost.Kind == usernumber.CostDefault {
			kind, level := usernumber.Requirement(cls.Tier)
			c.CostLabel = usernumber.RightName(kind, level) + "（或更高的靓号券）"
		}
		if v.Rule != nil {
			c.Rule, c.RuleName = v.Rule.ID, v.Rule.Name
			retention := st.RetentionOf(v.Rule)
			c.Retention = &retention
			c.Message = "按规则「" + v.Rule.Name + "」"
		} else {
			c.Message = "默认规则"
		}
		if !st.SelfPick {
			c.Pick = false
		}
		return c
	}
	for _, col := range out.Columns {
		pn.Matrix = append(pn.Matrix, cell(col, membershipOf(col)))
	}
	if req.UserID > 0 {
		m, err := s.pg.GetUserNumberMembership(ctx, appID, req.UserID)
		if err != nil {
			return nil, s.mapErr(err)
		}
		c := cell(UserNumberAudience{Key: "user", Label: "用户 #" + strconv.FormatInt(req.UserID, 10)}, m)
		pn.User = &c
	}
	if avail, err := s.pg.CheckUserNumber(ctx, appID, number); err == nil {
		pn.Hold = avail.Hold
		if avail.OwnerID > 0 {
			pn.OwnerID = avail.OwnerID
			if user, err := s.pg.GetAdminUserByApp(ctx, appID, avail.OwnerID); err == nil && user != nil {
				pn.OwnerAccount = user.Account
			}
		}
	}
	out.Number = pn
	return out, nil
}

// ── 统计、库存、日志 ──

// UserNumberRuleStat 一条规则的统计。
type UserNumberRuleStat struct {
	pgrepo.UserNumberRuleTally
	Name    string `json:"name"`
	Exists  bool   `json:"exists"`
	Enabled bool   `json:"enabled"`
}

// RuleStats 按规则统计：持有人数、等待收回的人数、近 7 天与累计换上次数（规则列表里每条都有一行）。
func (s *UserNumberService) RuleStats(ctx context.Context, appID int64) ([]UserNumberRuleStat, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	tallies, err := s.pg.UserNumberRuleStats(ctx, appID, s.now())
	if err != nil {
		return nil, err
	}
	byRule := map[string]pgrepo.UserNumberRuleTally{}
	for _, t := range tallies {
		byRule[t.Rule] = t
	}
	out := []UserNumberRuleStat{}
	for _, rule := range st.Rules {
		t := byRule[rule.ID]
		t.Rule = rule.ID
		out = append(out, UserNumberRuleStat{UserNumberRuleTally: t, Name: rule.Name, Exists: true, Enabled: rule.Enabled})
		delete(byRule, rule.ID)
	}
	for _, t := range byRule {
		out = append(out, UserNumberRuleStat{UserNumberRuleTally: t, Name: "已删除的规则"})
	}
	return out, nil
}

// UserNumberInventoryRow 一个位数的库存。
type UserNumberInventoryRow struct {
	pgrepo.UserNumberLengthStock
	// Short 是短号；Open 对用户开放（短号看短号设置，普通号看位数范围）；Quota 短号配额（0 不限）；Remaining 配额还剩多少（不限为 -1）
	Short     bool  `json:"short"`
	Open      bool  `json:"open"`
	Quota     int   `json:"quota"`
	Remaining int64 `json:"remaining"`
}

// Inventory 1–12 位各位数的号码：在用、保留、冻结、候选，短号的开放与配额。
func (s *UserNumberService) Inventory(ctx context.Context, appID int64) ([]UserNumberInventoryRow, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	stock, err := s.pg.UserNumberInventory(ctx, appID, st.LeadingZero != usernumber.LeadingZeroDeny)
	if err != nil {
		return nil, err
	}
	out := make([]UserNumberInventoryRow, 0, len(stock))
	for _, row := range stock {
		item := UserNumberInventoryRow{UserNumberLengthStock: row, Remaining: -1}
		if row.Length <= usernumber.ShortMaxLength {
			item.Short = true
			item.Open = st.Short.LengthOpen(row.Length) || st.Short.Apply.LengthOpen(row.Length)
			item.Quota = st.Short.Quota(row.Length)
			if item.Quota > 0 {
				item.Remaining = max(int64(item.Quota)-row.InUse-row.Candidate-row.Applied, 0)
			}
		} else {
			item.Open = row.Length >= st.MinLength && row.Length <= st.MaxLength
		}
		out = append(out, item)
	}
	return out, nil
}

// SettingsLog 设置改动日志。
func (s *UserNumberService) SettingsLog(ctx context.Context, appID int64, page, size int) ([]pgrepo.UserNumberSettingsLog, int64, error) {
	limit, offset := numberPage(page, size)
	return s.pg.ListUserNumberSettingsLog(ctx, appID, limit, offset)
}

// UserNumberBulkReserveRequest 按位数（可再按规则筛）一次保留一批短号。
type UserNumberBulkReserveRequest struct {
	// Lengths 1–4 位里要保留的位数
	Lengths []int `json:"lengths"`
	// Rule 只保留命中这条规则的号（空为这些位数的全部空闲号）
	Rule      string     `json:"rule"`
	Note      string     `json:"note"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// BulkReserve 按位数保留一批短号（一次最多 1–4 位的全部空闲号，约一万一千个）。首位为 0 的号（含一位的「0」）
// 在应用没设成 deny 时一并保留。
func (s *UserNumberService) BulkReserve(ctx context.Context, appID int64, req UserNumberBulkReserveRequest, operator string) (*UserNumberReserveResult, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	if len(req.Lengths) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "至少选一个位数")
	}
	var rule *usernumber.Rule
	if strings.TrimSpace(req.Rule) != "" {
		if rule = st.FindRule(strings.TrimSpace(req.Rule)); rule == nil {
			return nil, apperrors.New(40400, http.StatusNotFound, "规则不存在")
		}
	}
	var numbers []string
	var tiers []int16
	seen := map[int]bool{}
	zero := st.LeadingZero != usernumber.LeadingZeroDeny
	for _, l := range req.Lengths {
		if l < 1 || l > usernumber.ShortMaxLength {
			return nil, apperrors.New(40000, http.StatusBadRequest, "批量保留只用于 1–4 位短号")
		}
		if seen[l] {
			continue
		}
		seen[l] = true
		space := 1
		for range l {
			space *= 10
		}
		for v := range space {
			n := fmt.Sprintf("%0*d", l, v)
			if (!zero && usernumber.HasLeadingZero(n)) || (rule != nil && !rule.Match.Matches(n)) {
				continue
			}
			numbers = append(numbers, n)
			tiers = append(tiers, int16(usernumber.Classify(n, &st).Tier))
		}
	}
	added, err := s.pg.ReserveUserNumbersBulk(ctx, appID, numbers, tiers, req.Note, req.ExpiresAt, operator)
	if err != nil {
		return nil, err
	}
	out := &UserNumberReserveResult{Reserved: added, Skipped: []string{}}
	if out.Reserved == nil {
		out.Reserved = []string{}
	}
	// 跳过的是有人在用的号；一万个号逐个列出来没有意义，只给数量
	if skipped := len(numbers) - len(added); skipped > 0 {
		out.Skipped = append(out.Skipped, strconv.Itoa(skipped)+" 个正在使用")
	}
	return out, nil
}

// ── 管理员对单个用户 ──

// Reclaim 管理员收回一个人的号码：换成默认位数的普通号，旧号冻结给本人。
func (s *UserNumberService) Reclaim(ctx context.Context, appID, userID int64, note, operator string) (*usernumber.History, error) {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(note) == "" {
		note = "管理员收回"
	}
	h, err := s.pg.ReclaimUserNumber(ctx, appID, userID, "", operator, note, st, s.now())
	if err != nil {
		return nil, s.mapErr(err)
	}
	s.afterChange(appID, userID)
	return h, nil
}

// ResetCooldown 结束一个人当前的换号冷却。
func (s *UserNumberService) ResetCooldown(ctx context.Context, appID, userID int64) error {
	return s.mapErr(s.pg.ResetUserNumberCooldown(ctx, appID, userID))
}

// ExemptRetention 让一个人的当前号码脱离规则（不再受保留策略约束）。
func (s *UserNumberService) ExemptRetention(ctx context.Context, appID, userID int64) error {
	if err := s.pg.ExemptUserNumberRetention(ctx, appID, userID); err != nil {
		return s.mapErr(err)
	}
	s.afterChange(appID, userID)
	return nil
}

// ── 保留策略巡检 ──

// numberRetentionInterval 巡检间隔。宽限期以天计，十分钟一轮足够。
const numberRetentionInterval = 10 * time.Minute

// SetNotifier 收回提醒与收回结果经站内信发出。
func (s *UserNumberService) SetNotifier(notifier notificationDeliverer) { s.notifier = notifier }

// Start 启动保留策略巡检的后台循环（API 进程）。多实例同时跑不会重复收回：收回在事务里锁用户行、核对号码没变。
func (s *UserNumberService) Start(ctx context.Context) {
	s.stopOnce = &sync.Once{}
	s.stop = make(chan struct{})
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("user number retention loop panic", zap.Any("panic", r))
			}
		}()
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stop:
				return
			case <-timer.C:
				if _, err := s.SweepRetention(ctx, 0); err != nil {
					s.log.Warn("user number retention sweep failed", zap.Error(err))
				}
				if err := s.ExpireApplications(ctx); err != nil {
					s.log.Warn("user number application expiry sweep failed", zap.Error(err))
				}
				timer.Reset(numberRetentionInterval)
			}
		}
	}()
}

// Stop 停止巡检循环。
func (s *UserNumberService) Stop() {
	if s.stopOnce != nil {
		s.stopOnce.Do(func() { close(s.stop) })
	}
}

// UserNumberSweepResult 一轮巡检的结果。
type UserNumberSweepResult struct {
	Checked   int `json:"checked"`
	Lapsing   int `json:"lapsing"`
	Restored  int `json:"restored"`
	Reclaimed int `json:"reclaimed"`
}

// SweepRetention 巡检一轮（appID 为 0 时全部应用）：按规则取得号码的人逐个判还在不在对照里——
// 在：清掉收回时间；不在且策略是收回：记下收回时间（现在 + 宽限期，并发站内信），到点了就收回。
// 规则删了、停了或策略是照常持有的，一律清掉收回时间、不动号码。
func (s *UserNumberService) SweepRetention(ctx context.Context, appID int64) (*UserNumberSweepResult, error) {
	apps := []int64{appID}
	if appID == 0 {
		var err error
		if apps, err = s.pg.ListUserNumberRuleApps(ctx); err != nil {
			return nil, err
		}
	}
	out := &UserNumberSweepResult{}
	for _, app := range apps {
		if err := s.sweepApp(ctx, app, out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *UserNumberService) sweepApp(ctx context.Context, appID int64, out *UserNumberSweepResult) error {
	st, err := s.settings(ctx, appID)
	if err != nil {
		return err
	}
	var after int64
	for {
		holders, err := s.pg.ListUserNumberRuleHolders(ctx, appID, after, 500)
		if err != nil {
			return err
		}
		if len(holders) == 0 {
			return nil
		}
		for _, h := range holders {
			after = h.UserID
			out.Checked++
			if err := s.sweepHolder(ctx, appID, &st, h, out); err != nil {
				s.log.Warn("user number retention check failed", zap.Int64("appId", appID), zap.Int64("userId", h.UserID), zap.Error(err))
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func (s *UserNumberService) sweepHolder(ctx context.Context, appID int64, st *usernumber.Settings, h pgrepo.UserNumberRuleHolder, out *UserNumberSweepResult) error {
	now := s.now()
	rule := st.FindRule(h.Rule)
	retention := st.RetentionOf(rule)
	keep := rule == nil || !rule.Enabled || retention.Mode != usernumber.RetentionReclaim
	if !keep {
		m, err := s.pg.GetUserNumberMembership(ctx, appID, h.UserID)
		if err != nil {
			if errors.Is(err, pgrepo.ErrUserNumberUserNotFound) {
				return nil
			}
			return err
		}
		keep = rule.Qualifies(m)
	}
	if keep {
		if h.LapseAt != nil {
			out.Restored++
			return s.pg.SetUserNumberLapse(ctx, appID, h.UserID, h.Number, h.Rule, nil)
		}
		return nil
	}
	if h.LapseAt == nil {
		lapse := now.Add(time.Duration(retention.GraceDays) * 24 * time.Hour)
		if err := s.pg.SetUserNumberLapse(ctx, appID, h.UserID, h.Number, h.Rule, &lapse); err != nil {
			return err
		}
		out.Lapsing++
		if retention.GraceDays > 0 {
			s.notify(ctx, appID, h.UserID, "号码即将收回",
				"你的号码 "+h.Number+" 来自「"+rule.Name+"」，你已不满足这条规则的会员条件。"+
					lapse.In(lotteryDayStart(now).Location()).Format("2006-01-02 15:04")+" 前恢复会员资格可继续使用，否则将换成一个普通号码。")
			return nil
		}
		h.LapseAt = &lapse
	}
	if now.Before(*h.LapseAt) {
		return nil
	}
	history, err := s.pg.ReclaimUserNumber(ctx, appID, h.UserID, h.Number, "system", "失去「"+rule.Name+"」资格后收回", *st, now)
	if err != nil || history == nil {
		return err
	}
	out.Reclaimed++
	s.afterChange(appID, h.UserID)
	s.notify(ctx, appID, h.UserID, "号码已收回",
		"你的号码 "+h.Number+" 已换成 "+history.NewNumber+
			"。原号码会为你保留一段时间，恢复会员资格后可免费换回。")
	return nil
}

func (s *UserNumberService) notify(ctx context.Context, appID, userID int64, title, content string) {
	s.notifyLevel(ctx, appID, userID, title, content, notificationdomain.LevelWarning)
}

// notifyLevel 发一条号码站内信（类型 user_number，分类「会员与订单」）。
func (s *UserNumberService) notifyLevel(ctx context.Context, appID, userID int64, title, content, level string) {
	if s.notifier == nil {
		return
	}
	if _, err := s.notifier.Deliver(ctx, notificationdomain.DeliverInput{AppID: appID, UserID: userID, Type: "user_number",
		Title: title, Content: content, Level: level}); err != nil {
		s.log.Warn("deliver user number notification failed", zap.Int64("userId", userID), zap.Error(err))
	}
}
