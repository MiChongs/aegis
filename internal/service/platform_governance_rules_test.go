package service

import (
	"testing"
	"time"

	platformdomain "aegis/internal/domain/platform"
)

// 立即执行、计划预约、整改逾期升级共用 planGovernanceAction：判据一处，三条路径一致。
func TestPlanGovernanceActionDangerAndReason(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	active := platformdomain.Governance{AppID: 1, State: platformdomain.StateActive}

	if _, err := planGovernanceAction(active, platformdomain.ActionBan, platformdomain.ActionInput{Reason: "严重违规行为"}, platformdomain.Actor{}, now); !hasGovCode(err, errCodeGovNeedDangerPerm) {
		t.Fatalf("没有危险操作权限不能封禁，得到 %v", err)
	}
	if _, err := planGovernanceAction(active, platformdomain.ActionFreeze, platformdomain.ActionInput{Reason: "短"}, platformdomain.Actor{}, now); !hasGovCode(err, errCodeGovReasonRequired) {
		t.Fatalf("理由少于 4 个字应拒绝，得到 %v", err)
	}
	plan, err := planGovernanceAction(active, platformdomain.ActionFreeze, platformdomain.ActionInput{Reason: "批量注册异常", DurationSeconds: 3600}, platformdomain.Actor{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if plan.targetState != platformdomain.StateFrozen || plan.startAt == nil || !plan.startAt.Equal(now) || plan.endAt == nil || !plan.endAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("冻结一小时：起止时刻按 now 计算，得到 %+v", plan)
	}

	banned := platformdomain.Governance{AppID: 1, State: platformdomain.StateBanned, Restrictions: platformdomain.PresetRestrictions(platformdomain.StateBanned)}
	if _, err := planGovernanceAction(banned, platformdomain.ActionFreeze, platformdomain.ActionInput{Reason: "部分通过降级"}, platformdomain.Actor{}, now); !hasGovCode(err, errCodeGovNeedDangerPerm) {
		t.Fatalf("从封禁降级也要危险操作权限，得到 %v", err)
	}
	if _, err := planGovernanceAction(active, platformdomain.ActionUpdate, platformdomain.ActionInput{Reason: "调整一下"}, platformdomain.Actor{}, now); !hasGovCode(err, errCodeGovIllegalTransition) {
		t.Fatalf("没有治理时不能调整，得到 %v", err)
	}
}

func TestValidateNoticeEscalation(t *testing.T) {
	if esc, err := validateNoticeEscalation(nil, "x"); err != nil || esc != nil {
		t.Fatal("不填升级动作表示逾期只标记")
	}
	if _, err := validateNoticeEscalation(&platformdomain.NoticeEscalation{Action: platformdomain.ActionBan}, "x"); err == nil {
		t.Error("逾期升级不能是封禁：永久处置必须由人决定")
	}
	if _, err := validateNoticeEscalation(&platformdomain.NoticeEscalation{Action: platformdomain.ActionRestrict}, "x"); err == nil {
		t.Error("升级为部分受限必须勾选限制项")
	}
	esc, err := validateNoticeEscalation(&platformdomain.NoticeEscalation{Action: "Freeze", Restrictions: &platformdomain.Restrictions{BlockLogin: true}}, "清理违规内容")
	if err != nil || esc.Action != platformdomain.ActionFreeze || esc.Restrictions != nil || esc.Reason == "" {
		t.Fatalf("冻结按预设限制，理由缺省时自动生成，得到 %+v %v", esc, err)
	}
}

func TestNormalizeGovernanceTags(t *testing.T) {
	tags, err := normalizeGovernanceTags([]string{"  高风险 ", "支付", "高风险", "", "VIP", "vip"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("去空白、去重（不分大小写），得到 %v", tags)
	}
	many := make([]string, 13)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	if _, err := normalizeGovernanceTags(many); err == nil {
		t.Error("标签不能超过 12 个")
	}
}

// 客户端只能提交平台存储引用：不能拿任意外链冒充上传过的材料。
func TestNormalizeGovernanceAttachments(t *testing.T) {
	if _, err := normalizeGovernanceAttachments([]platformdomain.Attachment{{Ref: "https://evil.example/a.png"}}); err == nil {
		t.Error("外链不是有效的附件")
	}
	items, err := normalizeGovernanceAttachments([]platformdomain.Attachment{{Ref: "storage://3/governance/app/202612/ab.png", Name: "截图.png", URL: "https://client-supplied"}})
	if err != nil || len(items) != 1 || items[0].URL != "" {
		t.Fatalf("客户端带来的 URL 不落库，得到 %+v %v", items, err)
	}
}

func hasGovCode(err error, code int) bool { return errCode(err) == code }
