package platform

import (
	"encoding/json"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func ptrTime(t time.Time) *time.Time { return &t }
func ptrInt64(v int64) *int64        { return &v }

func frozenSince(start time.Time) Governance {
	return Governance{AppID: 1, State: StateFrozen, Restrictions: PresetRestrictions(StateFrozen), StartAt: &start}
}

// ── 申诉资格 ──

func TestAppealEligibilityRequiresGovernance(t *testing.T) {
	got := EvaluateAppealEligibility(DefaultPolicy().Appeal, Governance{State: StateActive}, nil, testNow)
	if got.CanSubmit || got.BlockedReason != AppealBlockNotGoverned {
		t.Fatalf("没有治理时不能申诉，得到 %+v", got)
	}
}

func TestAppealEligibilityBlocksWhileOpen(t *testing.T) {
	gov := frozenSince(testNow.Add(-48 * time.Hour))
	appeals := []Appeal{{ID: 3, Level: 1, Status: AppealStatusNeedInfo, CreatedAt: testNow.Add(-time.Hour)}}
	got := EvaluateAppealEligibility(DefaultPolicy().Appeal, gov, appeals, testNow)
	if got.CanSubmit || got.BlockedReason != AppealBlockOpen || got.OpenAppealID == nil || *got.OpenAppealID != 3 {
		t.Fatalf("待补充材料的申诉也算进行中，得到 %+v", got)
	}
}

// 撤回的申诉也计次：否则「提交 → 撤回」可以无限刷新审核队列。
func TestAppealEligibilityCountsWithdrawnInEpisode(t *testing.T) {
	policy := DefaultPolicy().Appeal
	policy.MaxPerEpisode = 2
	policy.CooldownHours = 0
	gov := frozenSince(testNow.Add(-72 * time.Hour))
	appeals := []Appeal{
		{ID: 1, Level: 1, Status: AppealStatusWithdrawn, CreatedAt: testNow.Add(-60 * time.Hour)},
		{ID: 2, Level: 1, Status: AppealStatusWithdrawn, CreatedAt: testNow.Add(-30 * time.Hour)},
		// 上一段治理里的申诉不计入本段
		{ID: 0, Level: 1, Status: AppealStatusRejected, CreatedAt: testNow.Add(-200 * time.Hour), ReviewedAt: ptrTime(testNow.Add(-190 * time.Hour))},
	}
	got := EvaluateAppealEligibility(policy, gov, appeals, testNow)
	if got.CanSubmit || got.BlockedReason != AppealBlockLimit || got.Used != 2 || got.Remaining != 0 {
		t.Fatalf("本段已用满 2 次，得到 %+v", got)
	}
}

func TestAppealEligibilityCooldownAfterRejection(t *testing.T) {
	policy := DefaultPolicy().Appeal
	policy.CooldownHours = 24
	gov := frozenSince(testNow.Add(-72 * time.Hour))
	reviewed := testNow.Add(-2 * time.Hour)
	appeals := []Appeal{{ID: 5, Level: 1, Status: AppealStatusRejected, CreatedAt: testNow.Add(-10 * time.Hour), ReviewedAt: &reviewed}}
	got := EvaluateAppealEligibility(policy, gov, appeals, testNow)
	if got.CanSubmit || got.BlockedReason != AppealBlockCooldown {
		t.Fatalf("驳回后冷却期内不能再提交，得到 %+v", got)
	}
	if got.NextAllowedAt == nil || !got.NextAllowedAt.Equal(reviewed.Add(24*time.Hour)) {
		t.Errorf("冷却结束时刻应是驳回后 24 小时，得到 %v", got.NextAllowedAt)
	}
	// 冷却期内仍可申请复审：复审不受冷却约束
	if !got.CanEscalate || got.EscalateAppealID == nil || *got.EscalateAppealID != 5 {
		t.Errorf("初审驳回后应能申请复审，得到 %+v", got)
	}
	later := EvaluateAppealEligibility(policy, gov, appeals, testNow.Add(23*time.Hour))
	if !later.CanSubmit {
		t.Errorf("冷却结束后应能再提交，得到 %+v", later)
	}
}

func TestAppealEligibilitySecondLevelOnlyOnce(t *testing.T) {
	policy := DefaultPolicy().Appeal
	gov := frozenSince(testNow.Add(-72 * time.Hour))
	reviewed := testNow.Add(-time.Hour)
	parent := Appeal{ID: 7, Level: 1, Status: AppealStatusRejected, CreatedAt: testNow.Add(-5 * time.Hour), ReviewedAt: &reviewed}
	child := Appeal{ID: 8, Level: 2, ParentAppealID: ptrInt64(7), Status: AppealStatusRejected, CreatedAt: testNow.Add(-30 * time.Minute), ReviewedAt: ptrTime(testNow.Add(-10 * time.Minute))}
	got := EvaluateAppealEligibility(policy, gov, []Appeal{parent, child}, testNow)
	if got.CanEscalate {
		t.Fatalf("复审被驳回后不能再申请复审，得到 %+v", got)
	}
	// 复审窗口过了也不能申请
	expired := EvaluateAppealEligibility(policy, gov, []Appeal{parent}, testNow.Add(time.Duration(policy.SecondLevelWindowDays+1)*24*time.Hour))
	if expired.CanEscalate {
		t.Errorf("复审期限过后不能申请，得到 %+v", expired)
	}
	policy.SecondLevel = false
	off := EvaluateAppealEligibility(policy, gov, []Appeal{parent}, testNow)
	if off.CanEscalate {
		t.Errorf("策略关闭复审时不能申请，得到 %+v", off)
	}
}

// ── 部分通过 ──

func TestPartialReliefMustBeLighter(t *testing.T) {
	end := testNow.Add(7 * 24 * time.Hour)
	current := Governance{State: StateSuspended, Restrictions: PresetRestrictions(StateSuspended), EndAt: &end}

	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateSuspended, EndAt: &end}, testNow); err == nil {
		t.Error("同档位、同限制、同期限不算减轻")
	}
	later := end.Add(time.Hour)
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateFrozen, EndAt: &later}, testNow); err == nil {
		t.Error("减轻后的期限不能晚于当前到期")
	}
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateFrozen}, testNow); err == nil {
		t.Error("当前有到期时间时，减轻措施不能变成无限期")
	}
	state, restrictions, endAt, err := ResolvePartialRelief(current, PartialRelief{State: StateFrozen, EndAt: &end}, testNow)
	if err != nil || state != StateFrozen || restrictions.BlockAdminWrite || endAt == nil {
		t.Fatalf("停运降为冻结应成立，得到 %s %+v %v %v", state, restrictions, endAt, err)
	}
	shorter := testNow.Add(24 * time.Hour)
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateSuspended, EndAt: &shorter}, testNow); err != nil {
		t.Errorf("同档位提前到期应成立：%v", err)
	}
}

func TestPartialReliefRestrictionsSubset(t *testing.T) {
	current := Governance{State: StateRestricted, Restrictions: Restrictions{BlockRegister: true, BlockPayment: true}}
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateRestricted, Restrictions: &Restrictions{BlockRegister: true, BlockLogin: true}}, testNow); err == nil {
		t.Error("减轻时不能新增限制项")
	}
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateFrozen}, testNow); err == nil {
		t.Error("部分受限不能被「减轻」成冻结")
	}
	if _, _, _, err := ResolvePartialRelief(current, PartialRelief{State: StateRestricted, Restrictions: &Restrictions{}}, testNow); err == nil {
		t.Error("减轻后不保留任何限制应改用通过")
	}
	_, restrictions, _, err := ResolvePartialRelief(current, PartialRelief{State: StateRestricted, Restrictions: &Restrictions{BlockPayment: true}}, testNow)
	if err != nil || restrictions.BlockRegister || !restrictions.BlockPayment {
		t.Fatalf("去掉一项限制应成立，得到 %+v %v", restrictions, err)
	}
}

// ── 信用分 ──

func TestComputeCredit(t *testing.T) {
	thresholds := DefaultPolicy().Strike.Thresholds
	revoked := testNow.Add(-time.Hour)
	strikes := []Strike{
		{Points: 10, ExpiresAt: testNow.Add(10 * 24 * time.Hour)},
		{Points: 20, ExpiresAt: testNow.Add(30 * 24 * time.Hour)},
		{Points: 40, ExpiresAt: testNow.Add(-time.Hour)},                     // 已到期
		{Points: 40, ExpiresAt: testNow.Add(time.Hour), RevokedAt: &revoked}, // 已撤销
	}
	credit := ComputeCredit(strikes, thresholds, testNow)
	if credit.Score != 70 || credit.ActivePoints != 30 || credit.ActiveStrikes != 2 {
		t.Fatalf("只计未到期未撤销的记分，得到 %+v", credit)
	}
	if credit.Recommendation != StateRestricted || credit.Level != CreditWatch {
		t.Errorf("70 分应建议部分受限，得到 %+v", credit)
	}
	if credit.NextExpiryAt == nil || !credit.NextExpiryAt.Equal(testNow.Add(10*24*time.Hour)) {
		t.Errorf("最近到期应是 10 天后，得到 %v", credit.NextExpiryAt)
	}
	if CreditScore(150) != 0 {
		t.Error("信用分最低 0")
	}
	if Recommend(90, thresholds) != "" || Recommend(20, thresholds) != StateBanned || Recommend(50, thresholds) != StateFrozen {
		t.Error("建议档位与阈值不符")
	}
}

// ── 整改通知状态 ──

func TestNoticeStatusTransitions(t *testing.T) {
	items := []NoticeItem{{Status: NoticeItemSubmitted}, {Status: NoticeItemPending}}
	if NoticeStatusAfterResponse(items) != NoticeStatusOpen {
		t.Error("还有未答复的条目时仍是待整改")
	}
	items[1].Status = NoticeItemSubmitted
	if NoticeStatusAfterResponse(items) != NoticeStatusSubmitted {
		t.Error("全部答复后进入待验收")
	}
	items[0].Status = NoticeItemAccepted
	if NoticeStatusAfterReview(items) != NoticeStatusSubmitted {
		t.Error("部分验收、其余待验收时维持待验收")
	}
	items[1].Status = NoticeItemRejected
	if NoticeStatusAfterReview(items) != NoticeStatusOpen {
		t.Error("有退回的条目时回到待整改")
	}
	items[1].Status = NoticeItemAccepted
	if NoticeStatusAfterReview(items) != NoticeStatusAccepted {
		t.Error("全部通过即整改完成")
	}
}

// ── 异常信号 ──

func TestEvaluateSignals(t *testing.T) {
	policy := DefaultPolicy().Signals
	quiet := AppMetrics{TotalUsers: 3, NewUsersToday: 3, LoginFailureToday: 3, BannedUsers: 2}
	if got := EvaluateSignals(quiet, policy); len(got) != 0 {
		t.Fatalf("小应用的小数字不该报警，得到 %+v", got)
	}
	surge := AppMetrics{NewUsersToday: 600, NewUsersPrev7: 70, TotalUsers: 5000}
	got := EvaluateSignals(surge, policy)
	if len(got) != 1 || got[0].Kind != SignalRegisterSurge || got[0].Level != SignalLevelCritical {
		t.Fatalf("注册是日均 10 倍应报严重的注册突增，得到 %+v", got)
	}
	refunds := AppMetrics{PaidOrders30d: 20, RefundedOrders30d: 7}
	got = EvaluateSignals(refunds, policy)
	if len(got) != 1 || got[0].Kind != SignalRefundRatio || got[0].Level != SignalLevelWarning {
		t.Fatalf("退款率 35%% 应报警告，得到 %+v", got)
	}
}

// ── 策略 ──

func TestPolicyNormalize(t *testing.T) {
	// 必须为正的数值缺省时补默认值；0 有意义的项（冷却、提醒、复审开关）保留 0
	p := Policy{}.Normalize()
	def := DefaultPolicy()
	if p.Appeal.MinLength != def.Appeal.MinLength || p.Appeal.SLAHours != def.Appeal.SLAHours ||
		p.Strike.Points != def.Strike.Points || p.Strike.Thresholds != def.Strike.Thresholds ||
		p.Signals != def.Signals || p.Notice.DefaultDays != def.Notice.DefaultDays {
		t.Fatalf("零值策略的正数项应补成默认值，得到 %+v", p)
	}
	if p.Appeal.CooldownHours != 0 || p.Notice.RemindBeforeHours != 0 || p.Appeal.SecondLevel {
		t.Fatalf("显式的 0 与关闭要保留，得到 %+v", p)
	}
	if withoutMeta(def.Normalize()) != withoutMeta(def) {
		t.Fatal("默认策略经过 Normalize 应保持不变")
	}
	broken := DefaultPolicy()
	broken.Strike.Thresholds = CreditThresholds{Restrict: 20, Freeze: 60, Suspend: 40, Ban: 10}
	broken.Appeal.MaxLength = 5
	broken.Appeal.CooldownHours = -3
	normalized := broken.Normalize()
	if normalized.Strike.Thresholds != DefaultPolicy().Strike.Thresholds {
		t.Error("阈值不递减时应回到默认")
	}
	if normalized.Appeal.MaxLength < normalized.Appeal.MinLength {
		t.Error("最大字数不能小于最小字数")
	}
	if normalized.Appeal.CooldownHours != 0 {
		t.Error("负的冷却时长归 0")
	}
}

func withoutMeta(p Policy) Policy {
	p.Meta = nil
	return p
}

// 第一期申诉的附件只存了地址字符串，新结构必须读得出来。
func TestAttachmentReadsLegacyString(t *testing.T) {
	var items []Attachment
	if err := json.Unmarshal([]byte(`["https://example.com/a.png", {"ref":"storage://1/x","name":"b.pdf"}]`), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Ref != "https://example.com/a.png" || items[1].Name != "b.pdf" {
		t.Fatalf("附件解析不对：%+v", items)
	}
}
