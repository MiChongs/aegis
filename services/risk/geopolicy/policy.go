package geopolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 访问规则的对象
const (
	TargetRegion = "region" // 国家、省份、城市
	TargetASN    = "asn"
	TargetISP    = "isp" // 运营商名或 ASN 机构名包含关键词
	TargetZone   = "zone"
)

// 访问规则的动作
const (
	ActionBlock   = "block"   // 拦截
	ActionAllow   = "allow"   // 放行；只要有一条启用的放行规则，没命中任何放行规则的地址一律拦截（仅允许名单）
	ActionMonitor = "monitor" // 只记录命中
)

// AccessRule 访问规则：主服务防火墙对每个请求判定
type AccessRule struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Target  string   `json:"target"`
	Regions []Region `json:"regions,omitempty"`
	ASNs    []int64  `json:"asns,omitempty"`
	ISPs    []string `json:"isps,omitempty"`
	Zones   []string `json:"zones,omitempty"`
	Action  string   `json:"action"`
	// Mode 拦截时的响应方式（防火墙的封禁响应模式，空 = 平台默认）
	Mode      string     `json:"mode,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	Priority  int        `json:"priority"`
	Enabled   bool       `json:"enabled"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// Active 启用且没过期
func (r AccessRule) Active(now time.Time) bool {
	return r.Enabled && (r.ExpiresAt == nil || r.ExpiresAt.After(now))
}

// Policy 一次发布的完整地理策略
type Policy struct {
	Version     string       `json:"version"`
	Checksum    string       `json:"checksum,omitempty"`
	Zones       []Zone       `json:"zones"`
	Rules       []AccessRule `json:"rules"`
	Anomaly     Anomaly      `json:"anomaly"`
	PublishedAt time.Time    `json:"publishedAt"`
	PublishedBy string       `json:"publishedBy,omitempty"`
	Note        string       `json:"note,omitempty"`
}

// ComputeChecksum 内容摘要（不含摘要自身、版本与发布信息）
func (p Policy) ComputeChecksum() string {
	c := p
	c.Checksum, c.Version, c.PublishedAt, c.PublishedBy, c.Note = "", "", time.Time{}, "", ""
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Issue 编译问题（控制台逐条展示）
type Issue struct {
	Kind    string `json:"kind"` // zone / rule / anomaly
	Key     string `json:"key"`
	Message string `json:"message"`
}

// CompileError 编译不通过
type CompileError struct{ Issues []Issue }

func (e *CompileError) Error() string {
	msgs := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		msgs[i] = is.Message
	}
	return "地理策略有 " + strconv.Itoa(len(e.Issues)) + " 个问题：" + strings.Join(msgs, "；")
}

// Program 编译后的地理策略，并发只读
type Program struct {
	Policy Policy
	zones  []*compiledZone
	byKey  map[string]*compiledZone
	rules  []compiledRule // 按优先级从高到低
}

type compiledRule struct {
	AccessRule
	regions []Region
	asns    map[int64]bool
	isps    []string
	zones   []*compiledZone
}

// Compile 校验并编译；有问题时返回 *CompileError（全部问题一起给出）
func Compile(p Policy) (*Program, error) {
	prog := &Program{Policy: p, byKey: map[string]*compiledZone{}}
	var issues []Issue
	for _, z := range p.Zones {
		c, err := compileZone(z)
		if err != nil {
			issues = append(issues, Issue{Kind: "zone", Key: z.Key, Message: err.Error()})
			continue
		}
		if _, dup := prog.byKey[c.Key]; dup {
			issues = append(issues, Issue{Kind: "zone", Key: c.Key, Message: "区域键 " + c.Key + " 重复"})
			continue
		}
		prog.byKey[c.Key] = c
		prog.zones = append(prog.zones, c)
	}
	seen := map[string]bool{}
	for _, r := range p.Rules {
		cr, err := prog.compileRule(r)
		if err == nil && seen[r.ID] {
			err = fmt.Errorf("规则 ID %s 重复", r.ID)
		}
		if err != nil {
			issues = append(issues, Issue{Kind: "rule", Key: r.ID, Message: err.Error()})
			continue
		}
		seen[r.ID] = true
		prog.rules = append(prog.rules, cr)
	}
	if err := p.Anomaly.Validate(); err != nil {
		issues = append(issues, Issue{Kind: "anomaly", Message: err.Error()})
	}
	if len(issues) > 0 {
		return nil, &CompileError{Issues: issues}
	}
	slices.SortStableFunc(prog.rules, func(a, b compiledRule) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		return strings.Compare(a.ID, b.ID)
	})
	prog.Policy.Anomaly = p.Anomaly.WithDefaults()
	return prog, nil
}

func (prog *Program) compileRule(r AccessRule) (compiledRule, error) {
	c := compiledRule{AccessRule: r}
	if strings.TrimSpace(r.ID) == "" {
		return c, fmt.Errorf("规则缺少 ID")
	}
	label := r.Name
	if label == "" {
		label = r.ID
	}
	switch r.Action {
	case ActionBlock, ActionAllow, ActionMonitor:
	default:
		return c, fmt.Errorf("规则「%s」的动作 %q 无效", label, r.Action)
	}
	switch r.Target {
	case TargetRegion:
		if len(r.Regions) == 0 {
			return c, fmt.Errorf("规则「%s」没有选择地区", label)
		}
		for _, reg := range r.Regions {
			if len(reg.Country) != 2 || (reg.City != "" && reg.Province == "") {
				return c, fmt.Errorf("规则「%s」的地区 %s 无效", label, reg.Label())
			}
			reg.Country = strings.ToUpper(reg.Country)
			c.regions = append(c.regions, reg)
		}
	case TargetASN:
		if len(r.ASNs) == 0 {
			return c, fmt.Errorf("规则「%s」没有填 ASN", label)
		}
		c.asns = map[int64]bool{}
		for _, a := range r.ASNs {
			if a <= 0 || a > 4294967295 {
				return c, fmt.Errorf("规则「%s」的 ASN %d 无效", label, a)
			}
			c.asns[a] = true
		}
	case TargetISP:
		for _, k := range r.ISPs {
			if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
				c.isps = append(c.isps, k)
			}
		}
		if len(c.isps) == 0 {
			return c, fmt.Errorf("规则「%s」没有填运营商关键词", label)
		}
	case TargetZone:
		if len(r.Zones) == 0 {
			return c, fmt.Errorf("规则「%s」没有选择区域", label)
		}
		for _, k := range r.Zones {
			z, ok := prog.byKey[k]
			if !ok {
				return c, fmt.Errorf("规则「%s」引用的区域 %s 不存在", label, k)
			}
			c.zones = append(c.zones, z)
		}
	default:
		return c, fmt.Errorf("规则「%s」的对象 %q 无效", label, r.Target)
	}
	return c, nil
}

func (c *compiledRule) matches(p Place) bool {
	switch c.Target {
	case TargetRegion:
		for _, r := range c.regions {
			if r.Contains(p) {
				return true
			}
		}
	case TargetASN:
		return p.ASN > 0 && c.asns[p.ASN]
	case TargetISP:
		isp, as := strings.ToLower(p.ISP), strings.ToLower(p.ASName)
		for _, k := range c.isps {
			if (isp != "" && strings.Contains(isp, k)) || (as != "" && strings.Contains(as, k)) {
				return true
			}
		}
	case TargetZone:
		for _, z := range c.zones {
			if z.contains(p) {
				return true
			}
		}
	}
	return false
}

// ZonesOf 地点位于哪些区域里（键，按发布里的顺序）
func (prog *Program) ZonesOf(p Place) []string {
	if prog == nil || !p.Known() {
		return nil
	}
	var out []string
	for _, z := range prog.zones {
		if z.contains(p) {
			out = append(out, z.Key)
		}
	}
	return out
}

// RuleRef 命中的规则
type RuleRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

// Verdict 访问判定
type Verdict struct {
	Blocked bool   `json:"blocked"`
	Mode    string `json:"mode,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Rule 定下结论的规则；没命中放行规则而被拦（仅允许名单）时为空、Outside 为真
	Rule     *RuleRef  `json:"rule,omitempty"`
	Outside  bool      `json:"outside,omitempty"`
	Monitors []RuleRef `json:"monitors,omitempty"`
	Place    Place     `json:"place"`
}

// Decided 有结论（拦截，或命中了放行规则）
func (v Verdict) Decided() bool { return v.Rule != nil || v.Outside }

// ReasonOutside 仅允许名单之外的默认原因
const ReasonOutside = "geo_outside_allowed"

// Access 对一个地点做访问判定：按优先级从高到低，第一条命中的拦截或放行规则定结论，观察规则命中都记下；
// 都没定下结论时，只要有启用的放行规则就拦截（不在允许的地区）。认不出国家的地址（内网、数据缺失）一律放行
func (prog *Program) Access(p Place, now time.Time) Verdict {
	v := Verdict{Place: p}
	if prog == nil || !p.Known() {
		return v
	}
	hasAllow := false
	for i := range prog.rules {
		r := &prog.rules[i]
		if !r.Active(now) {
			continue
		}
		if r.Action == ActionAllow {
			hasAllow = true
		}
		if v.Decided() || !r.matches(p) {
			continue
		}
		ref := RuleRef{ID: r.ID, Name: r.Name, Action: r.Action}
		switch r.Action {
		case ActionMonitor:
			v.Monitors = append(v.Monitors, ref)
		case ActionAllow:
			v.Rule = &ref
		case ActionBlock:
			v.Rule, v.Blocked, v.Mode = &ref, true, r.Mode
			v.Reason = r.Reason
			if v.Reason == "" {
				v.Reason = "geo_blocked:" + r.ID
			}
		}
	}
	if !v.Decided() && hasAllow {
		v.Blocked, v.Outside, v.Reason = true, true, ReasonOutside
	}
	return v
}

// HasRules 有没有启用的访问规则（防火墙据此跳过整段判定）
func (prog *Program) HasRules(now time.Time) bool {
	if prog == nil {
		return false
	}
	for i := range prog.rules {
		if prog.rules[i].Active(now) {
			return true
		}
	}
	return false
}

// Zone 按键取区域定义
func (prog *Program) Zone(key string) (Zone, bool) {
	if prog == nil {
		return Zone{}, false
	}
	z, ok := prog.byKey[key]
	if !ok {
		return Zone{}, false
	}
	return z.Zone, true
}

// ZoneContains 单个区域对一个地点的判定（回测与控制台查询用）
func ZoneContains(z Zone, p Place) (bool, error) {
	c, err := compileZone(z)
	if err != nil {
		return false, err
	}
	return c.contains(p), nil
}
