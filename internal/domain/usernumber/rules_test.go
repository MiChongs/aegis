package usernumber

import (
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func tierPtr(t int) *int { return &t }

const (
	tierVIP   int64 = 11
	tierSVIP  int64 = 12
	tierPilot int64 = 13
)

// rulesFixture 一份典型配置：短号 3–4 位开放；领航者能自选 4 位 AABB 免费；SVIP 能自选尾号 888 花两张传说券；
// 6–7 位号只给会员摇；生日尾号所有人都能自选、提到精品。
func rulesFixture() Settings {
	s := DefaultSettings()
	s.MinLength = 8
	s.Short = ShortPolicy{Enabled: true, Lengths: []int{3, 4}, Quotas: [4]int{0, 0, 10, 100}}
	s.Rules = []Rule{
		{ID: "pilot4", Name: "领航者四位", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchTemplate, Template: "AABB", Anchor: AnchorFull, Lengths: []int{4}},
			Access:    []Access{{Audience: AudienceTier, TierID: tierPilot, Pick: true, Draw: true, DrawWeight: 1, Cost: Cost{Kind: CostFree}}},
			Retention: Retention{Mode: RetentionReclaim, GraceDays: 7}},
		{ID: "svip888", Name: "SVIP 尾号 888", Enabled: true, Exclusive: true, Tier: tierPtr(TierLegend), Match: Matcher{Kind: MatchTail, Values: []string{"888"}},
			Access: []Access{{Audience: AudienceTier, TierID: tierSVIP, Pick: true, Cost: Cost{Kind: CostRight, Right: RightTicket, Level: 3, Amount: 2}}}},
		{ID: "member67", Name: "会员六七位", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchLength, Lengths: []int{6, 7}},
			Access: []Access{{Audience: AudienceMember, Draw: true, DrawWeight: 2}}},
		{ID: "birthday", Name: "生日号", Enabled: true, Tier: tierPtr(TierFine), Match: Matcher{Kind: MatchBirthday, Format: BirthdayMMDD},
			Access: []Access{{Audience: AudienceAll, Pick: true, Cost: Cost{Kind: CostPoints, Amount: 500}}}},
	}
	s.Profiles = []Profile{{Audience: AudienceTier, TierID: tierSVIP, CooldownDays: 1}, {Audience: AudienceMember, CooldownDays: 3}}
	s.Normalize()
	return s
}

func TestJudge(t *testing.T) {
	s := rulesFixture()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	guest := Membership{}
	vip := Membership{Member: true, Tiers: []int64{tierVIP}}
	svip := Membership{Member: true, Tiers: []int64{tierSVIP}}
	pilot := Membership{Member: true, Lifetime: true, Tiers: []int64{tierPilot}}

	cases := []struct {
		name    string
		number  int64
		who     Membership
		blocked string
		rule    string
		pick    bool
		draw    bool
	}{
		{"两位号没开放", 66, pilot, BlockShortClosed, "", false, false},
		{"四位 AABB 给领航者", 3377, pilot, "", "pilot4", true, true},
		{"四位 AABB 别人拿不到", 3377, svip, BlockRule, "", false, false},
		{"四位非 AABB 没有规则明确放开", 3412, pilot, BlockLength, "", false, false},
		{"尾号 888 给 SVIP", 530271888, svip, "", "svip888", true, false},
		{"尾号 888 VIP 拿不到", 530271888, vip, BlockRule, "", false, false},
		{"六位号会员能摇不能选", 473920, vip, "", "member67", false, true},
		{"六位号非会员拿不到", 473920, guest, BlockRule, "", false, false},
		{"五位号低于 minLength", 36521, svip, BlockLength, "", false, false},
		{"生日尾号所有人能选、没开摇号", 530270520, guest, "", "birthday", true, false},
		{"普通号走默认", 530729164, guest, "", "", true, true},
	}
	for _, c := range cases {
		v := s.Judge(c.number, c.who)
		if v.Blocked != c.blocked || v.RuleID() != c.rule || v.CanPick() != c.pick || v.CanDraw() != c.draw {
			t.Errorf("%s：blocked=%q rule=%q pick=%v draw=%v", c.name, v.Blocked, v.RuleID(), v.CanPick(), v.CanDraw())
		}
	}
	if c := s.Judge(530271888, svip).Cost(); c.Kind != CostRight || c.Amount != 2 || c.Level != 3 {
		t.Fatalf("svip cost %+v", c)
	}
	if c := s.Judge(530729164, guest).Cost(); c.Kind != CostDefault {
		t.Fatalf("default cost %+v", c)
	}
	if got := Classify(530271888, &s); got.Tier != TierLegend || got.TierRule != "svip888" {
		t.Fatalf("tier override %+v", got)
	}
	if got := Classify(530270520, &s); got.Tier != TierFine {
		t.Fatalf("birthday tier %+v", got)
	}
}

func TestCooldownProfiles(t *testing.T) {
	s := rulesFixture()
	if got := s.CooldownFor(Membership{}); got != 7 {
		t.Fatalf("guest cooldown %d", got)
	}
	if got := s.CooldownFor(Membership{Member: true}); got != 3 {
		t.Fatalf("member cooldown %d", got)
	}
	if got := s.CooldownFor(Membership{Member: true, Tiers: []int64{tierSVIP}}); got != 1 {
		t.Fatalf("svip cooldown %d", got)
	}
	if got := s.ForMember(Membership{Member: true}).CooldownDays; got != 3 {
		t.Fatalf("ForMember %d", got)
	}
}

func TestTemplateAndBirthday(t *testing.T) {
	cases := []struct {
		template, anchor, number string
		want                     bool
	}{
		{"AABB", AnchorTail, "123447788", true},
		{"AABB", AnchorTail, "123447777", false}, // A 与 B 必须不同
		{"ABCABC", AnchorFull, "123123", true},
		{"xx88", AnchorTail, "5678188", true},
		{"1AA", AnchorHead, "1557", true},
		{"AAA", AnchorAny, "12999345", true},
		{"AAA", AnchorAny, "12993345", false},
	}
	for _, c := range cases {
		if got := templateMatches(c.template, c.anchor, c.number); got != c.want {
			t.Errorf("%s/%s on %s = %v", c.template, c.anchor, c.number, got)
		}
	}
	if !birthdayTail("90010229", BirthdayMMDD) || birthdayTail("90010230", BirthdayMMDD) || birthdayTail("91301", BirthdayMMDD) {
		t.Fatal("mmdd")
	}
	if birthdayTail("51999123", BirthdayYYYYMMDD) || !birthdayTail("5119991231", BirthdayYYYYMMDD) {
		t.Fatal("yyyymmdd")
	}
}

func TestRuleGenerateMatches(t *testing.T) {
	s := rulesFixture()
	r := rand.New(rand.NewPCG(5, 6))
	for i := range s.Rules {
		rule := &s.Rules[i]
		for range 200 {
			n := rule.Generate(s.DefaultLength, r)
			if n == 0 {
				t.Fatalf("%s produced nothing", rule.ID)
			}
			if !rule.Match.Matches(strconv.FormatInt(n, 10)) {
				t.Fatalf("%s produced %d that does not match", rule.ID, n)
			}
		}
	}
}

func TestRegexWhitelist(t *testing.T) {
	ok := []string{`^1[3-9]\d{9}$`, `(?:66|88)$`, `^(\d)\d*$`}
	bad := []string{`(?P<x>1)`, `\w+`, `a+`, `(?i)1`, `(?=1)`}
	for _, re := range ok {
		m := Matcher{Kind: MatchRegex, Regex: re}
		if err := m.validate(); err != nil && !strings.Contains(re, `(\d)`) {
			t.Errorf("%s rejected: %v", re, err)
		}
	}
	for _, re := range bad {
		m := Matcher{Kind: MatchRegex, Regex: re}
		if m.validate() == nil {
			t.Errorf("%s accepted", re)
		}
	}
}

// TestPlainDenyIsSuperset 规则编出来的发号排除条件：凡是这条规则命中的默认位数号码，排除条件一定命中
// （不含反向引用的种类直接用 Go 的正则核对；模板的反向引用在集成测试里用真实的 Postgres 核对）。
func TestPlainDenyIsSuperset(t *testing.T) {
	s := DefaultSettings()
	s.Rules = []Rule{
		{Name: "尾号", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchTail, Values: []string{"77", "1024"}}, Access: []Access{{Audience: AudienceMember, Pick: true}}},
		{Name: "开头", Enabled: true, Tier: tierPtr(TierRare), Match: Matcher{Kind: MatchPrefix, Values: []string{"95"}}},
		{Name: "包含", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchContains, Values: []string{"404"}}},
		{Name: "生日", Enabled: true, Tier: tierPtr(TierFine), Match: Matcher{Kind: MatchBirthday, Format: BirthdayYYYYMMDD}},
		{Name: "正则", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchRegex, Regex: `^1\d*0$`}},
		{Name: "不独占不提级", Enabled: true, Match: Matcher{Kind: MatchTail, Values: []string{"5"}}},
		{Name: "别的位数", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchTail, Values: []string{"3"}, Lengths: []int{6}}},
	}
	s.Normalize()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(s.PlainDeny) != 5 {
		t.Fatalf("deny = %v", s.PlainDeny)
	}
	var res []*regexp.Regexp
	for _, d := range s.PlainDeny {
		res = append(res, regexp.MustCompile(d))
	}
	r := rand.New(rand.NewPCG(9, 9))
	for range 50000 {
		d := randomDigits(s.DefaultLength, r)
		if !plainSQL(d) {
			continue
		}
		denied := false
		for _, re := range res {
			if re.MatchString(d) {
				denied = true
				break
			}
		}
		n, _ := strconv.ParseInt(d, 10, 64)
		if !denied && !s.IsPlainDefault(n) {
			t.Fatalf("%s passes SQL but is not plain under rules", d)
		}
	}
}

func TestInspectFindsProblems(t *testing.T) {
	s := DefaultSettings()
	s.Rules = []Rule{
		{ID: "all9", Name: "全部九位", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchLength, Lengths: []int{9}}},
	}
	s.Normalize()
	if s.Validate() == nil {
		t.Fatal("rule excluding every default-length number must be rejected")
	}

	s = DefaultSettings()
	s.Rules = []Rule{
		{ID: "a", Name: "尾号 88 给会员", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchTail, Values: []string{"88"}}, Access: []Access{{Audience: AudienceMember, Pick: true}}},
		{ID: "b", Name: "尾号 188 给 VIP", Enabled: true, Exclusive: true, Match: Matcher{Kind: MatchTail, Values: []string{"188"}}, Access: []Access{{Audience: AudienceTier, TierID: tierVIP, Pick: true}}},
		{ID: "c", Name: "两位号", Enabled: true, Match: Matcher{Kind: MatchLength, Lengths: []int{2}}, Access: []Access{{Audience: AudienceAll, Pick: true}}},
		{ID: "d", Name: "旧档位", Enabled: true, Match: Matcher{Kind: MatchTail, Values: []string{"77"}}, Access: []Access{{Audience: AudienceTier, TierID: 999, Pick: true}}},
	}
	s.Normalize()
	issues := s.Inspect([]int64{tierVIP})
	want := map[string]string{"b": "不起作用", "c": "短号设置没有开放", "d": "已不存在"}
	for id, text := range want {
		found := false
		for _, i := range issues {
			if i.RuleID == id && strings.Contains(i.Message, text) {
				found = true
			}
		}
		if !found {
			t.Errorf("rule %s: want issue containing %q, got %+v", id, text, issues)
		}
	}
	if FirstError(issues) != nil {
		t.Fatalf("warnings only: %+v", issues)
	}
}

func TestNormalizeKeepsLegacySettings(t *testing.T) {
	var legacy Settings
	legacy.Normalize()
	if err := legacy.Validate(); err != nil {
		t.Fatal(err)
	}
	if legacy.MinLength != RegularMinLength || legacy.Retention.Mode != RetentionKeep || len(legacy.PlainDeny) != 0 {
		t.Fatalf("%+v", legacy)
	}
	// 老设置里没有短号：短号对谁都不开放
	if v := legacy.Judge(88, Membership{Member: true, Lifetime: true}); v.Blocked != BlockShortClosed {
		t.Fatalf("short must be closed by default: %+v", v)
	}
}
