package usernumber

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestClassifyExamples(t *testing.T) {
	s := DefaultSettings()
	cases := []struct {
		number string
		tier   int
	}{
		{"36521", TierSupreme},     // 五位号
		{"888888888", TierSupreme}, // 全同
		{"473920", TierLegend},     // 六位
		{"318888802", TierLegend},  // 五连
		{"527777103", TierRare},    // 四连
		{"601234957", TierRare},    // 顺子
		{"538202026", TierRare},    // 年份尾号
		{"123454321", TierRare},    // 对称
		{"530271888", TierFine},    // 尾号三连
		{"590335571", TierFine},    // AABB
		{"507373219", TierFine},    // ABAB
		{"730261314", TierFine},    // 吉利尾号
		{"530729164", TierCommon},
	}
	for _, c := range cases {
		got := Classify(c.number, &s)
		if got.Tier != c.tier {
			t.Errorf("Classify(%s) = %d %v, want %d", c.number, got.Tier, got.Patterns, c.tier)
		}
	}
}

func TestPatternExamplesMatchTheirTier(t *testing.T) {
	s := DefaultSettings()
	for _, p := range Patterns(&s) {
		if !IsNumberText(p.Example) {
			t.Fatalf("%s example %q", p.Key, p.Example)
		}
		if got := Classify(p.Example, &s); got.Tier < p.DefaultTier {
			t.Errorf("%s example %s tier %d < %d", p.Key, p.Example, got.Tier, p.DefaultTier)
		}
	}
}

func TestPatternOverride(t *testing.T) {
	s := DefaultSettings()
	s.PatternTiers = map[string]int{PatternLuckyTail: TierRare, PatternAABB: PatternDisabled}
	if got := Classify("730261314", &s).Tier; got != TierRare {
		t.Fatalf("override lucky tail: %d", got)
	}
	if got := Classify("590335571", &s).Tier; got != TierCommon {
		t.Fatalf("disabled aabb: %d", got)
	}
}

func TestNumberOfTierHitsExactTier(t *testing.T) {
	s := DefaultSettings()
	r := rand.New(rand.NewPCG(1, 2))
	for tier := TierCommon; tier < TierCount; tier++ {
		for range 300 {
			n := NumberOfTier(tier, &s, r)
			if n == "" {
				t.Fatalf("tier %d produced nothing", tier)
			}
			if err := s.ValidNumber(n); err != nil {
				t.Fatalf("tier %d produced invalid %s: %v", tier, n, err)
			}
			if got := Classify(n, &s).Tier; got != tier {
				t.Fatalf("tier %d produced %s classified %d", tier, n, got)
			}
		}
	}
}

// plainSQL 与迁移 000187 的 aegis_user_number_plain 同一套判据（Go 的 regexp 没有反向引用，逐条手写）。
func plainSQL(d string) bool {
	if d == "" || d[0] == '0' {
		return false
	}
	for i := 0; i+2 < len(d); i++ {
		if d[i] == d[i+1] && d[i+1] == d[i+2] { // (\d)\1\1
			return false
		}
	}
	for i := 0; i+3 < len(d); i++ {
		if d[i] == d[i+1] && d[i+2] == d[i+3] { // (\d)\1(\d)\2
			return false
		}
		if d[i] == d[i+2] && d[i+1] == d[i+3] { // (\d)(\d)\1\2
			return false
		}
	}
	for _, s := range []string{"0123", "1234", "2345", "3456", "4567", "5678", "6789", "9876", "8765", "7654", "6543", "5432", "4321", "3210"} {
		if strings.Contains(d, s) {
			return false
		}
	}
	for _, tail := range []string{"520", "1314", "168", "518"} {
		if strings.HasSuffix(d, tail) {
			return false
		}
	}
	if y, _ := strconv.Atoi(d[len(d)-4:]); y >= 1950 && y <= 2039 {
		return false
	}
	rev := []byte(d)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return string(rev) != d
}

// TestPlainFilterIsSuperset 数据库放行的默认位数号码，这里一定判普通（默认等级下）。
func TestPlainFilterIsSuperset(t *testing.T) {
	s := DefaultSettings()
	r := rand.New(rand.NewPCG(7, 9))
	for length := MinDefaultLength; length <= HardMaxLength; length++ {
		passed := 0
		for range 20000 {
			d := anyDigits(length, r)
			if !plainSQL(d) {
				continue
			}
			passed++
			if got := Classify(d, &s); got.Tier != TierCommon {
				t.Fatalf("SQL plain %s classified %d %v", d, got.Tier, got.Patterns)
			}
		}
		if passed == 0 {
			t.Fatalf("length %d: filter rejects everything", length)
		}
	}
}

func TestPickRight(t *testing.T) {
	rights := Rights{Change: 0, Tickets: []Right{{Kind: RightTicket, Level: 1, Balance: 0}, {Kind: RightTicket, Level: 2, Balance: 1}, {Kind: RightTicket, Level: 4, Balance: 1}}}
	if k, l, ok := PickRight(rights, TierCommon); !ok || k != RightTicket || l != 2 {
		t.Fatalf("common falls back to lowest ticket: %s %d %v", k, l, ok)
	}
	if k, l, ok := PickRight(rights, TierLegend); !ok || l != 4 || k != RightTicket {
		t.Fatalf("legend needs level 4: %s %d %v", k, l, ok)
	}
	rights.Change = 1
	if k, _, _ := PickRight(rights, TierCommon); k != RightChange {
		t.Fatalf("common prefers change card: %s", k)
	}
	if _, _, ok := PickRight(Rights{}, TierFine); ok {
		t.Fatal("no rights")
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.DefaultLength = 7
	if s.Validate() == nil {
		t.Fatal("default length 7 must be rejected")
	}
	var empty Settings
	empty.Normalize()
	if err := empty.Validate(); err != nil {
		t.Fatalf("normalized zero settings: %v", err)
	}
}

func TestTierOddsLuck(t *testing.T) {
	s := DefaultSettings()
	base := s.TierOdds(1)
	lucky := s.TierOdds(2)
	if lucky[TierSupreme] <= base[TierSupreme] || lucky[TierCommon] >= base[TierCommon] {
		t.Fatalf("luck should shift odds: %v vs %v", base, lucky)
	}
}

func TestContainingNumbers(t *testing.T) {
	s := DefaultSettings()
	r := rand.New(rand.NewPCG(3, 4))
	got := ContainingNumbers("520", 8, &s, r)
	if len(got) == 0 {
		t.Fatal("no suggestions")
	}
	for _, n := range got {
		// 输入本身（3 位）原样排第一，能不能拿由服务层按短号设置与规则判
		if n == "520" {
			continue
		}
		if !strings.Contains(n, "520") || s.ValidNumber(n) != nil {
			t.Fatalf("bad suggestion %s", n)
		}
	}
}

func TestLeadingZeroNumbers(t *testing.T) {
	s := DefaultSettings()
	s.Short = ShortPolicy{Enabled: true, Lengths: []int{1, 3}}
	s.Rules = []Rule{{ID: "short", Name: "短号", Enabled: true,
		Match:  Matcher{Kind: MatchLength, Lengths: []int{1, 3}},
		Access: []Access{{Audience: AudienceAll, Pick: true}}}}
	s.Normalize()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"0", "007", "0123456789", "000000000000"} {
		got, err := ParseNumber(raw)
		if err != nil || got != raw {
			t.Fatalf("ParseNumber(%q) = %q, %v", raw, got, err)
		}
	}
	if _, err := ParseNumber("0000000000000"); err == nil {
		t.Fatal("13 digits must be rejected")
	}
	// 「007」与「7」是两个号；零字头默认精品，一位的「0」是至尊
	if got := Classify("007", &s); got.Tier != TierSupreme || !slices.Contains(got.Patterns, PatternLeadingZero) {
		t.Fatalf("007: %+v", got)
	}
	if got := Classify("0", &s); got.Tier != TierSupreme {
		t.Fatalf("0: %+v", got)
	}
	if got := Classify("038172946", &s); got.Tier != TierFine || got.Patterns[0] != PatternLeadingZero {
		t.Fatalf("leading zero 9 digits: %+v", got)
	}
	who := Membership{}
	if v := s.Judge("0", who); v.Blocked != "" || v.RuleID() != "short" {
		t.Fatalf("0 should be open: %+v", v)
	}
	if v := s.Judge("038172946", who); v.Blocked != "" {
		t.Fatalf("leading zero should be open: %+v", v)
	}
	// admin：用户拿不到、管理员能指定；deny：谁都不行
	s.LeadingZero = LeadingZeroAdmin
	if v := s.Judge("038172946", who); v.Blocked != BlockLeadingZero {
		t.Fatalf("admin mode must block users: %+v", v)
	}
	if s.AdminAllows("038172946") != nil || s.ValidNumber("038172946") == nil {
		t.Fatal("admin mode: admin yes, users no")
	}
	s.LeadingZero = LeadingZeroDeny
	if s.AdminAllows("038172946") == nil {
		t.Fatal("deny mode must reject admin too")
	}
	// 关掉之后造号不再出零字头号
	r := rand.New(rand.NewPCG(11, 12))
	for tier := TierCommon; tier < TierCount; tier++ {
		for range 200 {
			if n := NumberOfTier(tier, &s, r); HasLeadingZero(n) {
				t.Fatalf("deny mode produced %s", n)
			}
		}
	}
	// 默认号永远不是零字头
	if s.IsPlainDefault("038172946") {
		t.Fatal("default numbers never start with 0")
	}
}

func TestLeadingZeroGenerated(t *testing.T) {
	s := DefaultSettings()
	r := rand.New(rand.NewPCG(13, 14))
	seen := false
	for range 2000 {
		n := NumberOfTier(TierFine, &s, r)
		if HasLeadingZero(n) {
			seen = true
			if len(n) != s.DefaultLength {
				t.Fatalf("length %s", n)
			}
		}
	}
	if !seen {
		t.Fatal("fine tier should sometimes be a leading-zero number")
	}
	// 停用零字头规律后，首位为 0 的号就是普通号，普通级也会造出来
	s.PatternTiers = map[string]int{PatternLeadingZero: PatternDisabled}
	seen = false
	for range 2000 {
		if HasLeadingZero(NumberOfTier(TierCommon, &s, r)) {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatal("disabled leading-zero pattern: plain numbers may start with 0")
	}
	// 前缀规则可以写 0 开头
	rule := Rule{ID: "z", Name: "零开头", Enabled: true, Match: Matcher{Kind: MatchPrefix, Values: []string{"00"}, Lengths: []int{6}}}
	rule.normalize()
	if err := rule.validate(); err != nil {
		t.Fatal(err)
	}
	if n := rule.Generate(9, true, r); !strings.HasPrefix(n, "00") || len(n) != 6 {
		t.Fatalf("prefix 00: %q", n)
	}
	if n := rule.Generate(9, false, r); n != "" {
		t.Fatalf("zero not allowed: %q", n)
	}
}
