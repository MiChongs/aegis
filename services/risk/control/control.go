// Package control 风控开关：平台一份、每个应用一份，主服务与风控各服务按同一段代码判定。
//
// 生效 = 平台总开关 && 平台模块 && 应用总开关 && 应用模块（场景决策另看应用有没有单独关掉这个场景）。
// 应用关掉就是关掉，平台没有「强制开启」；平台关掉时应用开着也不生效。没有应用的请求（管理员登录等）只看平台。
//
// 开关由主服务维护（平台存 platform_settings，应用存 apps.settings.riskControl），汇总成一份快照写进 etcd，
// risk-decision 与 risk-ingest watch 同一个键（见 watch.go）。快照缺失时按全部开启处理。
package control

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// SettingsKey 应用开关在 apps.settings 里的键
const SettingsKey = "riskControl"

// PlatformSettingKey 平台开关在 platform_settings 里的键
const PlatformSettingKey = "risk.control"

// 模块。每一个都有执行点，见 Modules 的 Desc
const (
	ModuleDecision  = "decision"
	ModuleDisposal  = "disposal"
	ModuleRegister  = "register"
	ModuleGeo       = "geo"
	ModuleMarketing = "marketing"
	ModuleBehavior  = "behavior"
)

// ModuleSpec 模块自述（控制台按它渲染开关）
type ModuleSpec struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Desc string `json:"desc"`
}

var modules = []ModuleSpec{
	{ModuleDecision, "场景决策", "登录、注册、支付等业务场景的拦截与加验"},
	{ModuleDisposal, "自动处置", "自动封号、踢下线、拉黑与封禁 IP"},
	{ModuleRegister, "注册准入", "同设备、同地址的注册配额与名单"},
	{ModuleGeo, "地理访问", "按地区、运营商与区域限制访问"},
	{ModuleMarketing, "营销风控", "抽奖与赠好友的防刷规则"},
	{ModuleBehavior, "行为分析", "业务事件采集、行为模式与关系图"},
}

// Modules 全部模块，顺序即展示顺序
func Modules() []ModuleSpec { return slices.Clone(modules) }

// ModuleKeys 全部模块键
func ModuleKeys() []string {
	out := make([]string, len(modules))
	for i, m := range modules {
		out[i] = m.Key
	}
	return out
}

// Settings 一个作用域的开关。零值不可用，用 Default 或 Parse 得到
type Settings struct {
	Enabled bool            `json:"enabled"`
	Modules map[string]bool `json:"modules"`
	// ScenesOff 应用单独关掉的业务场景；平台的场景用发布与下线控制，不在这里
	ScenesOff []string   `json:"scenesOff"`
	Reason    string     `json:"reason,omitempty"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// Default 全部开启
func Default() Settings {
	s := Settings{Enabled: true, Modules: make(map[string]bool, len(modules)), ScenesOff: []string{}}
	for _, m := range modules {
		s.Modules[m.Key] = true
	}
	return s
}

// Parse 读一份已保存的开关：缺的字段按开启补齐（以后新增的模块默认开启），不认识的模块丢掉
func Parse(raw []byte) (Settings, error) {
	out := Default()
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	var in struct {
		Enabled   *bool           `json:"enabled"`
		Modules   map[string]bool `json:"modules"`
		ScenesOff []string        `json:"scenesOff"`
		Reason    string          `json:"reason"`
		UpdatedBy string          `json:"updatedBy"`
		UpdatedAt *time.Time      `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return out, fmt.Errorf("风控开关：%w", err)
	}
	if in.Enabled != nil {
		out.Enabled = *in.Enabled
	}
	for k := range out.Modules {
		if v, ok := in.Modules[k]; ok {
			out.Modules[k] = v
		}
	}
	out.ScenesOff = cleanScenes(in.ScenesOff)
	out.Reason, out.UpdatedBy, out.UpdatedAt = in.Reason, in.UpdatedBy, in.UpdatedAt
	return out, nil
}

func cleanScenes(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// Patch 一次修改；没给的字段不动
type Patch struct {
	Enabled   *bool           `json:"enabled"`
	Modules   map[string]bool `json:"modules"`
	ScenesOff *[]string       `json:"scenesOff"`
	Reason    string          `json:"reason"`
}

// 上限
const (
	MaxScenesOff = 64
	MaxReason    = 200
)

// Apply 把修改套到当前开关上，返回新的一份（不改原值）
func (s Settings) Apply(p Patch) (Settings, error) {
	out := s
	out.Modules = make(map[string]bool, len(modules))
	for _, m := range modules {
		out.Modules[m.Key] = s.module(m.Key)
	}
	if p.Enabled != nil {
		out.Enabled = *p.Enabled
	}
	for k, v := range p.Modules {
		if _, ok := out.Modules[k]; !ok {
			return s, fmt.Errorf("没有「%s」这个风控模块", k)
		}
		out.Modules[k] = v
	}
	if p.ScenesOff != nil {
		out.ScenesOff = cleanScenes(*p.ScenesOff)
		if len(out.ScenesOff) > MaxScenesOff {
			return s, fmt.Errorf("最多单独关闭 %d 个场景", MaxScenesOff)
		}
		for _, k := range out.ScenesOff {
			if len(k) > 64 {
				return s, fmt.Errorf("场景标识过长")
			}
		}
	}
	out.Reason = strings.TrimSpace(p.Reason)
	if len([]rune(out.Reason)) > MaxReason {
		return s, fmt.Errorf("原因最多 %d 个字", MaxReason)
	}
	return out, nil
}

func (s Settings) module(key string) bool {
	v, ok := s.Modules[key]
	return !ok || v
}

// IsDefault 全部开启
func (s Settings) IsDefault() bool {
	if !s.Enabled || len(s.ScenesOff) > 0 {
		return false
	}
	for _, m := range modules {
		if !s.module(m.Key) {
			return false
		}
	}
	return true
}

// 关闭来自哪一层
const (
	ByPlatform       = "platform"
	ByPlatformModule = "platform_module"
	ByApp            = "app"
	ByAppModule      = "app_module"
	ByScene          = "scene"
)

// Verdict 判定结果；On 为 false 时 By 说明是哪一层关的
type Verdict struct {
	On bool   `json:"on"`
	By string `json:"by,omitempty"`
}

// Resolve 判定一个模块（app 为空表示没有应用的请求）；scene 只对场景决策有意义
func Resolve(platform Settings, app *Settings, module, scene string) Verdict {
	switch {
	case !platform.Enabled:
		return Verdict{By: ByPlatform}
	case !platform.module(module):
		return Verdict{By: ByPlatformModule}
	case app == nil:
		return Verdict{On: true}
	case !app.Enabled:
		return Verdict{By: ByApp}
	case !app.module(module):
		return Verdict{By: ByAppModule}
	case module == ModuleDecision && scene != "" && slices.Contains(app.ScenesOff, scene):
		return Verdict{By: ByScene}
	}
	return Verdict{On: true}
}

// Effective 全部模块的判定（控制台展示）
func Effective(platform Settings, app *Settings) map[string]Verdict {
	out := make(map[string]Verdict, len(modules))
	for _, m := range modules {
		out[m.Key] = Resolve(platform, app, m.Key, "")
	}
	return out
}

// Snapshot 全站开关；Apps 只放改过的应用，不在里面的按全部开启
type Snapshot struct {
	Platform Settings           `json:"platform"`
	Apps     map[int64]Settings `json:"apps"`
}

// Resolve 按快照判定；nil 快照全部开启
func (s *Snapshot) Resolve(appID int64, module, scene string) Verdict {
	if s == nil {
		return Verdict{On: true}
	}
	var app *Settings
	if v, ok := s.Apps[appID]; ok && appID > 0 {
		app = &v
	}
	return Resolve(s.Platform, app, module, scene)
}

// Allow 这个应用的这个模块是否生效
func (s *Snapshot) Allow(appID int64, module string) bool { return s.Resolve(appID, module, "").On }

// AllowScene 这个应用的这个业务场景是否评估
func (s *Snapshot) AllowScene(appID int64, scene string) bool {
	return s.Resolve(appID, ModuleDecision, scene).On
}

// AnyAppOff 有没有应用关了这个模块（热路径上先问这一句，没有时不必认请求属于哪个应用）
func (s *Snapshot) AnyAppOff(module string) bool {
	if s == nil {
		return false
	}
	for _, app := range s.Apps {
		if !app.Enabled || !app.module(module) {
			return true
		}
	}
	return false
}

// ParseSnapshot 读 etcd 里的快照
func ParseSnapshot(raw []byte) (*Snapshot, error) {
	var in struct {
		Platform json.RawMessage           `json:"platform"`
		Apps     map[int64]json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("风控开关快照：%w", err)
	}
	platform, err := Parse(in.Platform)
	if err != nil {
		return nil, err
	}
	out := &Snapshot{Platform: platform, Apps: make(map[int64]Settings, len(in.Apps))}
	for id, v := range in.Apps {
		app, err := Parse(v)
		if err != nil {
			return nil, err
		}
		out.Apps[id] = app
	}
	return out, nil
}
