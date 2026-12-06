package usernumber

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func relatedNumbersOf(list []RelatedCandidate, kind string) []string {
	var out []string
	for _, c := range list {
		if kind == "" || c.Kind == kind {
			out = append(out, c.Number)
		}
	}
	return out
}

func TestRelatedNumbersForSingleDigit(t *testing.T) {
	list := RelatedNumbers("1", []int{1, 2, 3, 4}, true)
	if slices.Contains(relatedNumbersOf(list, ""), "1") {
		t.Fatal("相关号码不应包含输入本身")
	}
	if got := relatedNumbersOf(list, RelatedNear); !slices.Equal(got[:3], []string{"2", "0", "3"}) {
		t.Fatalf("相近号码应为 2、0、3 开头，得到 %v", got)
	}
	if got := relatedNumbersOf(list, RelatedRepeat); !slices.Equal(got, []string{"11", "111", "1111"}) {
		t.Fatalf("叠号应为 11、111、1111，得到 %v", got)
	}
	prefix := relatedNumbersOf(list, RelatedPrefix)
	if prefix[0] != "10" || slices.Contains(prefix, "11") {
		t.Fatalf("同开头从 10 起、不重复已归入叠号的 11，得到 %v", prefix[:5])
	}
	suffix := relatedNumbersOf(list, RelatedSuffix)
	if suffix[0] != "01" || slices.Contains(suffix, "11") {
		t.Fatalf("同结尾从 01 起，得到 %v", suffix[:5])
	}
	if contains := relatedNumbersOf(list, RelatedContains); contains[0] != "010" {
		t.Fatalf("包含从 010 起，得到 %v", contains[:3])
	}
	seen := map[string]bool{}
	for _, c := range list {
		if seen[c.Number] {
			t.Fatalf("号码 %s 出现了两次", c.Number)
		}
		seen[c.Number] = true
	}
}

func TestRelatedNumbersRespectLengthsAndLeadingZero(t *testing.T) {
	list := RelatedNumbers("52", []int{2, 3}, false)
	for _, c := range list {
		if len(c.Number) < 2 || len(c.Number) > 3 {
			t.Fatalf("只应在开放的 2、3 位里造号，得到 %s", c.Number)
		}
		if HasLeadingZero(c.Number) {
			t.Fatalf("不开放首位为 0 时不应造出 %s", c.Number)
		}
	}
	if got := relatedNumbersOf(list, RelatedNear); got[0] != "53" || got[1] != "51" {
		t.Fatalf("相近号码应为 53、51 开头，得到 %v", got)
	}
	if RelatedNumbers("12345", []int{1, 2, 3, 4}, true) != nil {
		t.Fatal("超过 4 位的输入不造相关号码")
	}
	if got := relatedNumbersOf(RelatedNumbers("07", []int{2}, true), RelatedNear); got[0] != "08" || got[1] != "06" {
		t.Fatalf("首位为 0 的输入按原样补零，得到 %v", got)
	}
}

func TestPickRelatedInterleavesKindsAndSortsByLength(t *testing.T) {
	free := []RelatedCandidate{
		{"2", RelatedNear}, {"0", RelatedNear}, {"3", RelatedNear},
		{"11", RelatedRepeat}, {"111", RelatedRepeat},
		{"10", RelatedPrefix}, {"12", RelatedPrefix},
		{"01", RelatedSuffix},
		{"010", RelatedContains},
	}
	got := relatedNumbersOf(PickRelated(free, 6), "")
	// 第一轮每类各取一个（2、11、10、01、010），第二轮从相近补一个（0），再按位数排
	want := []string{"2", "0", "11", "10", "01", "010"}
	if !slices.Equal(got, want) {
		t.Fatalf("轮流取后按位数排应为 %v，得到 %v", want, got)
	}
	if len(PickRelated(free, 100)) != len(free) {
		t.Fatal("候选不够时全部给出")
	}
}

func TestApplyPolicyDefaultsSurviveStoredSettings(t *testing.T) {
	// 库里的老设置没有 apply：解到默认设置上，申请的默认值保留
	settings := DefaultSettings()
	if err := json.Unmarshal([]byte(`{"enabled":true,"short":{"enabled":false,"grant":false,"quotas":[0,0,0,0]}}`), &settings); err != nil {
		t.Fatal(err)
	}
	settings.Normalize()
	apply := settings.Short.Apply
	if apply.Enabled || apply.HoldDays != 7 || apply.RejectCooldownHours != 24 || !slices.Equal(apply.Lengths, []int{1, 2, 3, 4}) {
		t.Fatalf("老设置升级后申请应为默认值，得到 %+v", apply)
	}
	if err := settings.Validate(); err != nil {
		t.Fatalf("默认设置应通过校验：%v", err)
	}
}

func TestApplyPolicyValidate(t *testing.T) {
	settings := DefaultSettings()
	settings.Short.Apply = ApplyPolicy{Enabled: true, Lengths: []int{}, HoldDays: 7}
	settings.Normalize()
	if settings.Validate() == nil {
		t.Fatal("开放申请却没有位数应报错")
	}
	settings.Short.Apply = ApplyPolicy{Enabled: true, Lengths: []int{4, 4, 9, 2}, HoldDays: 31}
	settings.Normalize()
	if !slices.Equal(settings.Short.Apply.Lengths, []int{2, 4}) {
		t.Fatalf("位数应去重、去掉 1–4 以外的，得到 %v", settings.Short.Apply.Lengths)
	}
	if settings.Validate() == nil {
		t.Fatal("锁定 31 天应报错")
	}
}

func TestApplyNumberAllowed(t *testing.T) {
	settings := DefaultSettings()
	settings.Short.Apply = ApplyPolicy{Enabled: true, Lengths: []int{1, 3}, HoldDays: 7}
	settings.Normalize()
	if ok, _ := settings.ApplyNumberAllowed("7"); !ok {
		t.Fatal("1 位号开放申请")
	}
	if ok, reason := settings.ApplyNumberAllowed("77"); ok || reason != ApplyReasonClosed {
		t.Fatalf("2 位号没开放，得到 %v %s", ok, reason)
	}
	settings.LeadingZero = LeadingZeroAdmin
	if ok, reason := settings.ApplyNumberAllowed("007"); ok || reason != ApplyReasonLeadingZero {
		t.Fatalf("首位为 0 只给管理员时不能申请，得到 %v %s", ok, reason)
	}
	settings.Short.Apply.Enabled = false
	if ok, _ := settings.ApplyNumberAllowed("7"); ok {
		t.Fatal("申请关闭时都不能申请")
	}
}

func TestApplyRejectCooldown(t *testing.T) {
	policy := DefaultApplyPolicy()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	decided := now.Add(-23 * time.Hour)
	if until := policy.RejectCooldownUntil(&decided, now); until == nil || !until.Equal(decided.Add(24*time.Hour)) {
		t.Fatalf("23 小时前被拒仍在冷却，得到 %v", until)
	}
	decided = now.Add(-25 * time.Hour)
	if policy.RejectCooldownUntil(&decided, now) != nil {
		t.Fatal("25 小时前被拒已过冷却")
	}
	policy.RejectCooldownHours = 0
	decided = now
	if policy.RejectCooldownUntil(&decided, now) != nil {
		t.Fatal("冷却为 0 时不受限")
	}
}

func TestShortSpace(t *testing.T) {
	if ShortSpace(1, true) != 10 || ShortSpace(1, false) != 9 || ShortSpace(4, true) != 10000 || ShortSpace(4, false) != 9000 {
		t.Fatal("短号空间算错")
	}
}

func TestCleanApplyText(t *testing.T) {
	text, ok := CleanApplyText("  生日 0531  ", MaxApplyReasonRunes)
	if text != "生日 0531" || !ok {
		t.Fatalf("应去掉首尾空白，得到 %q", text)
	}
	long := ""
	for range MaxApplyReasonRunes + 1 {
		long += "号"
	}
	if _, ok := CleanApplyText(long, MaxApplyReasonRunes); ok {
		t.Fatal("超过字数应报超长")
	}
}
