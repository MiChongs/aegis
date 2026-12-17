// Package catalog 内置场景、起步特征与规则模板。
//
// 内置场景对应主服务的接入点（Guard 调用处），首次迁移时写入；之后完全由控制台编辑，迁移不覆盖。
// 特征同理。规则模板不自动装：控制台上按场景一键安装，装完就是普通规则。
package catalog

import (
	"context"
	"errors"

	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/internal/store"
)

func vel(key, name, entity string, window int) store.Feature {
	return store.Feature{Feature: bundle.Feature{Key: key, Name: name, Kind: bundle.FeatureVelocity, Entity: entity,
		Velocity: &bundle.VelocityDef{WindowSeconds: window, Agg: bundle.AggCount}}}
}

func distinct(key, name, entity, of string, window int, all bool) store.Feature {
	return store.Feature{Feature: bundle.Feature{Key: key, Name: name, Kind: bundle.FeatureVelocity, Entity: entity,
		Velocity: &bundle.VelocityDef{WindowSeconds: window, Agg: bundle.AggDistinct, DistinctOf: of, AllScenes: all}}}
}

// accounts 「出现的账号数」的说明：只数确认存在的账号，按账号 ID 去重（engine.RecordsVelocity / DistinctMember）
func accounts(f store.Feature) store.Feature {
	f.Description = "登录前（登录名对应已有账号）、登录成功、登录失败与已登录请求里出现的不同账号，按账号 ID 去重；不存在的登录名不计"
	return f
}

func stream(key, name, entity string, events []string, agg, field string, window int, conds ...bundle.Condition) store.Feature {
	return store.Feature{Feature: bundle.Feature{Key: key, Name: name, Kind: bundle.FeatureStream, Entity: entity,
		Stream: &bundle.StreamDef{Events: events, Agg: agg, Field: field, WindowSeconds: window, Conditions: conds}}}
}

func graphF(key, name, entity, tpl string, days int) store.Feature {
	return store.Feature{Feature: bundle.Feature{Key: key, Name: name, Kind: bundle.FeatureGraph, Entity: entity,
		Graph: &bundle.GraphDef{Template: tpl, WithinDays: days, CacheTTL: 120}}}
}

func derived(key, name, expr string) store.Feature {
	return store.Feature{Feature: bundle.Feature{Key: key, Name: name, Kind: bundle.FeatureDerived, Expr: expr}}
}

// ipCountingNote 以 IP、网段为主体的计数特征的口径说明（engine.CounterValue、stream.entityExpr）
const ipCountingNote = "国内运营商的 IPv4 共享出口（运营商级 NAT，多人共用一个地址）上，以 IP 为主体的按「地址 + 设备」计，没带设备码时按地址；以网段为主体的不计这类地址"

// Features 起步特征
func Features() []store.Feature {
	out := features()
	for i := range out {
		f := &out[i]
		if (f.Kind == bundle.FeatureVelocity || f.Kind == bundle.FeatureStream) && (f.Entity == bundle.EntityIP || f.Entity == bundle.EntityIPSubnet) {
			if f.Description == "" {
				f.Description = ipCountingNote
			} else {
				f.Description += "。" + ipCountingNote
			}
		}
	}
	return out
}

func features() []store.Feature {
	blocked := bundle.Condition{Field: "action", Op: "in", Value: []any{"block", "ban"}}
	return []store.Feature{
		vel("ip_scene_1m", "IP 1 分钟请求数", bundle.EntityIP, 60),
		vel("ip_scene_10m", "IP 10 分钟请求数", bundle.EntityIP, 600),
		vel("ip_scene_1h", "IP 1 小时请求数", bundle.EntityIP, 3600),
		vel("account_scene_10m", "账号 10 分钟请求数", bundle.EntityAccount, 600),
		vel("account_scene_1h", "账号 1 小时请求数", bundle.EntityAccount, 3600),
		vel("device_scene_10m", "设备 10 分钟请求数", bundle.EntityDevice, 600),
		vel("device_scene_1h", "设备 1 小时请求数", bundle.EntityDevice, 3600),
		vel("user_scene_1h", "用户 1 小时请求数", bundle.EntityUser, 3600),
		vel("user_scene_1d", "用户 1 天请求数", bundle.EntityUser, 86400),
		vel("phone_scene_1h", "手机号 1 小时请求数", bundle.EntityPhone, 3600),
		accounts(distinct("ip_accounts_1h", "IP 1 小时出现的账号数", bundle.EntityIP, bundle.EntityAccount, 3600, true)),
		distinct("device_accounts_1h", "设备 1 小时出现的账号数", bundle.EntityDevice, bundle.EntityAccount, 3600, true),
		distinct("device_accounts_1d", "设备 1 天出现的账号数", bundle.EntityDevice, bundle.EntityAccount, 86400, true),
		distinct("account_devices_1d", "账号 1 天用过的设备数", bundle.EntityAccount, bundle.EntityDevice, 86400, true),
		distinct("account_ips_1d", "账号 1 天用过的 IP 数", bundle.EntityAccount, bundle.EntityIP, 86400, true),
		accounts(distinct("subnet_accounts_1h", "网段 1 小时出现的账号数", bundle.EntityIPSubnet, bundle.EntityAccount, 3600, true)),

		stream("account_login_fail_1h", "账号 1 小时登录失败次数", bundle.EntityAccount, []string{"login.fail"}, bundle.AggCount, "", 3600),
		stream("ip_login_fail_1h", "IP 1 小时登录失败次数", bundle.EntityIP, []string{"login.fail"}, bundle.AggCount, "", 3600),
		stream("ip_register_1d", "IP 1 天注册数", bundle.EntityIP, []string{"register.success"}, bundle.AggCount, "", 86400),
		stream("subnet_register_1d", "网段 1 天注册数", bundle.EntityIPSubnet, []string{"register.success"}, bundle.AggCount, "", 86400),
		stream("device_register_7d", "设备 7 天注册数", bundle.EntityDevice, []string{"register.success"}, bundle.AggCount, "", 7*86400),
		stream("user_paid_1d", "用户 1 天支付金额", bundle.EntityUser, []string{"payment.paid"}, bundle.AggSum, "amount", 86400),
		stream("user_refund_30d", "用户 30 天退款次数", bundle.EntityUser, []string{"payment.refund"}, bundle.AggCount, "", 30*86400),
		stream("user_blocked_7d", "用户 7 天被拦截次数", bundle.EntityUser, []string{"decision"}, bundle.AggCount, "", 7*86400, blocked),
		stream("device_blocked_7d", "设备 7 天被拦截次数", bundle.EntityDevice, []string{"decision"}, bundle.AggCount, "", 7*86400, blocked),
		stream("ip_blocked_1d", "IP 1 天被拦截次数", bundle.EntityIP, []string{"decision"}, bundle.AggCount, "", 86400, blocked),
		stream("user_scenes_1d", "用户 1 天触达的场景数", bundle.EntityUser, []string{"decision"}, bundle.AggDistinct, "scene", 86400),

		graphF("g_device_accounts", "关系图：同设备其他账号数", bundle.EntityUser, bundle.GraphDeviceAccounts, 30),
		graphF("g_ip_accounts", "关系图：同 IP 其他账号数", bundle.EntityUser, bundle.GraphIPAccounts, 7),
		graphF("g_phone_accounts", "关系图：同手机号其他账号数", bundle.EntityUser, bundle.GraphPhoneAccounts, 0),
		graphF("g_banned_neighbors", "关系图：两跳内被封账号数", bundle.EntityUser, bundle.GraphBannedNeighbors, 30),
		graphF("g_invite_children", "关系图：直接邀请人数", bundle.EntityUser, bundle.GraphInviteChildren, 0),
		graphF("g_invite_tree", "关系图：三层邀请树规模", bundle.EntityUser, bundle.GraphInviteTree, 0),
		graphF("g_device_users", "关系图：设备上的账号数", bundle.EntityDevice, bundle.GraphDeviceUsers, 30),
		graphF("g_ip_users", "关系图：IP 上的账号数", bundle.EntityIP, bundle.GraphIPUsers, 1),

		{Feature: bundle.Feature{Key: "v_similar_devices", Name: "向量：设备码几乎相同的设备数", Kind: bundle.FeatureVector,
			Vector: &bundle.VectorDef{Collection: "device", TopK: 20, MinScore: 0.97, Output: "similar_count"}}},
		{Feature: bundle.Feature{Key: "v_similar_banned", Name: "向量：设备码几乎相同的被封设备数", Kind: bundle.FeatureVector,
			Vector: &bundle.VectorDef{Collection: "device", TopK: 20, MinScore: 0.95, Output: "similar_banned"}}},

		derived("risky_network", "高危网络（代理 / VPN / Tor / 机房）", "net.proxy || net.vpn || net.tor || net.datacenter"),
		// 国内网络的三类出口风险不同（见 netclass）：境内机房基本是脚本与云手机，境外机房多是国内用户翻墙用的代理节点
		derived("net_idc_cn", "境内机房（云主机、IDC）", "net.datacenter && net.mainland"),
		derived("net_proxy", "境外机房、代理或 VPN", "(net.datacenter && !net.mainland) || net.proxy || net.vpn"),
		derived("net_tor", "Tor 出口", "net.tor"),
		derived("suspicious_client", "可疑客户端（爬虫 / 无头 / 空 UA）", "client.bot || client.headless || client.empty"),
		derived("device_tampered", "设备被篡改（模拟器 / Root）", "device.emulator || device.rooted"),
	}
}

func scene(key, name, desc string, captcha bool, targets []string, autoBan bool) store.Scene {
	return store.Scene{
		Scene: bundle.Scene{Key: key, Name: name, Description: desc, TimeoutMS: 200, FailMode: "open", CaptchaSupported: captcha,
			Enforcement: bundle.Enforcement{Targets: targets, DurationSeconds: 86400, AutoBanAllowed: autoBan}},
		Bands: bundle.DefaultBands(), Builtin: true, Enabled: true,
	}
}

// Scenes 内置场景（与主服务 Guard 的接入点一一对应）
func Scenes() []store.Scene {
	acct := []string{"device", "ip"}
	out := []store.Scene{
		scene("login", "登录", "密码登录、卡密登录、OAuth2 登录页", true, acct, false),
		scene("admin_login", "管理员登录", "控制台登录", true, []string{"ip"}, false),
		scene("register", "注册", "密码注册与快速登录建号", true, acct, false),
		scene("password_reset", "找回密码", "发起密码找回", true, acct, false),
		scene("verify_code", "发送验证码", "短信 / 邮箱验证码发送", true, []string{"ip"}, false),
		scene("payment", "支付下单", "创建支付订单（extra.amount 为金额）", false, []string{"device"}, false),
		scene("invite", "邀请绑定", "填写邀请码", false, []string{"device"}, true),
		scene("lottery", "抽奖", "抽奖活动", false, []string{"device"}, true),
		scene("signin", "签到", "每日签到", false, []string{"device"}, true),
		scene("cardkey", "卡密兑换", "兑换卡与授权卡", false, []string{"device", "ip"}, false),
		scene("points_redeem", "积分兑换", "积分商城兑换", false, []string{"device"}, true),
		scene("points_gift", "积分赠送", "积分商城赠好友：付积分把权益送给另一个账号", false, []string{"device", "ip"}, true),
		scene("ad_reward", "激励广告发奖", "看完激励视频后发奖", false, []string{"device"}, true),
		scene("oauth_login", "第三方登录", "QQ、Google 等第三方账号登录，含首次登录建号", false, acct, false),
		scene("oauth_bind", "绑定第三方账号", "已登录用户绑定 QQ、Google 等第三方账号", false, acct, false),
		scene("oauth2_authorize", "授权第三方应用", "用户在授权页把账号授权给接入 Aegis 的第三方应用", false, acct, false),
		scene("passkey_login", "通行密钥登录", "用通行密钥（指纹、面容、安全密钥）登录", false, acct, false),
		scene("qr_login", "扫码登录", "手机端确认网页或电脑端的扫码登录", false, acct, false),
		scene("password_change", "修改密码", "登录状态下修改密码", false, acct, false),
		scene("contact_change", "换绑手机号或邮箱", "修改绑定的手机号、邮箱（发送验证码前评估）", false, acct, false),
		scene("account_delete", "注销账号", "提交注销申请", false, acct, false),
		scene("vip_trial", "领取会员试用", "领取免费会员试用", false, []string{"device"}, true),
	}
	for i := range out {
		switch out[i].Key {
		case "payment":
			out[i].Fields = []bundle.Field{{Key: "amount", Label: "金额", Type: bundle.FieldNumber}, {Key: "method", Label: "支付方式", Type: bundle.FieldString}}
		case "lottery":
			out[i].Fields = []bundle.Field{{Key: "activityId", Label: "活动 ID", Type: bundle.FieldNumber}, {Key: "times", Label: "抽数", Type: bundle.FieldNumber}}
		case "invite":
			out[i].Fields = []bundle.Field{{Key: "code", Label: "邀请码", Type: bundle.FieldString}}
		case "oauth_login":
			out[i].Fields = []bundle.Field{{Key: "provider", Label: "第三方平台", Type: bundle.FieldString}, {Key: "newUser", Label: "首次登录建号", Type: bundle.FieldBool}}
		case "oauth_bind":
			out[i].Fields = []bundle.Field{{Key: "provider", Label: "第三方平台", Type: bundle.FieldString}}
		case "oauth2_authorize":
			out[i].Fields = []bundle.Field{{Key: "clientId", Label: "应用 ID", Type: bundle.FieldString}, {Key: "clientName", Label: "应用名称", Type: bundle.FieldString}, {Key: "scopes", Label: "授权范围数", Type: bundle.FieldNumber}}
		case "contact_change":
			out[i].Fields = []bundle.Field{{Key: "field", Label: "修改项（phone / email）", Type: bundle.FieldString}}
		case "account_delete":
			out[i].Fields = []bundle.Field{{Key: "channel", Label: "验证方式", Type: bundle.FieldString}}
		}
	}
	return out
}

// Template 规则模板
type Template struct {
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Scenes      []string     `json:"scenes"` // 适用场景（* = 全部）
	Rules       []store.Rule `json:"rules"`
}

func rule(key, name, dim, expr string, score int, decision, reason string) store.Rule {
	return store.Rule{Rule: bundle.Rule{Key: key, Name: name, Dimension: dim, Expr: expr, Score: score, Mode: bundle.ModeEnforce, Decision: decision, Reason: reason}, Enabled: true}
}

// Templates 规则模板
func Templates() []Template {
	return []Template{
		{Key: "baseline", Name: "基础防护", Description: "境内机房、境外代理、Tor、可疑客户端、设备篡改、观察名单、关系与相似设备", Scenes: []string{"*"}, Rules: []store.Rule{
			rule("idc_network", "境内机房", bundle.DimNetwork, "F.net_idc_cn == 1", 40, "", "来自境内机房（{{net.isp}}），正常用户不会从这里上网"),
			rule("proxy_network", "境外代理", bundle.DimNetwork, "F.net_proxy == 1", 10, "", "经境外机房或代理上网（{{net.as_name}}），国内用户翻墙常见，只作参考"),
			rule("tor_network", "Tor 出口", bundle.DimNetwork, "F.net_tor == 1", 60, "", "来自 Tor 出口"),
			rule("suspicious_client", "可疑客户端", bundle.DimClient, "F.suspicious_client == 1", 30, "", "爬虫、无头浏览器或空 UA"),
			rule("device_tampered", "设备被篡改", bundle.DimDevice, "F.device_tampered == 1", 20, "", "模拟器或已 Root"),
			rule("watch_list", "观察名单", bundle.DimList, "list.watch", 30, "", "命中观察名单"),
			rule("banned_neighbors", "关联被封账号", bundle.DimGraph, "F.g_banned_neighbors >= 2", 40, "", "两跳内有 {{F.g_banned_neighbors}} 个被封账号"),
			rule("similar_banned_devices", "设备码与被封设备几乎相同", bundle.DimDevice, "F.v_similar_banned >= 1", 45, "", "设备码与 {{F.v_similar_banned}} 台被封设备只差一两个字符"),
			rule("device_farm", "设备农场", bundle.DimDevice, "F.v_similar_devices >= 10", 50, "", "有 {{F.v_similar_devices}} 台设备的设备码与它只差一两个字符，像是批量生成"),
		}},
		{Key: "account_security", Name: "账号安全", Description: "撞库、爆破、一号多机", Scenes: []string{"login", "password_reset", "admin_login", "oauth_login", "passkey_login", "qr_login", "password_change", "contact_change", "account_delete", "oauth_bind", "oauth2_authorize"}, Rules: []store.Rule{
			// IP 类计数在共享出口上已按「地址 + 设备」、IPv6 按 /64 计（netclass.Key）；境内机房上一个地址就是一个操作者，阈值收紧
			rule("ip_burst", "IP 请求突增", bundle.DimBehavior, "F.ip_scene_10m > (F.net_idc_cn == 1 ? 10 : 30)", 40, "", "IP 10 分钟请求 {{F.ip_scene_10m}} 次"),
			rule("ip_many_accounts", "一 IP 多账号", bundle.DimBehavior, "F.ip_accounts_1h > (F.net_idc_cn == 1 ? 1 : 10)", 50, "", "IP 1 小时出现 {{F.ip_accounts_1h}} 个账号"),
			rule("account_bruteforce", "账号被爆破", bundle.DimAccount, "F.account_login_fail_1h >= 5", 60, "", "账号 1 小时登录失败 {{F.account_login_fail_1h}} 次"),
			rule("ip_bruteforce", "IP 撞库", bundle.DimBehavior, "F.ip_login_fail_1h >= (F.net_idc_cn == 1 ? 5 : 20)", 80, "", "IP 1 小时登录失败 {{F.ip_login_fail_1h}} 次"),
			rule("account_many_devices", "一号多机", bundle.DimAccount, "F.account_devices_1d >= 5", 30, "", "账号 1 天用了 {{F.account_devices_1d}} 台设备"),
		}},
		{Key: "registration", Name: "注册反作弊", Description: "批量注册、网段集中、设备复用", Scenes: []string{"register"}, Rules: []store.Rule{
			rule("ip_register_burst", "IP 批量注册", bundle.DimBehavior, "F.ip_register_1d >= (F.net_idc_cn == 1 ? 2 : 5)", 50, "", "IP 1 天注册 {{F.ip_register_1d}} 个"),
			// 网段只统计机房与境外地址（大陆家宽、手机没有网段，见 netclass.Subnet）
			rule("subnet_register_burst", "机房网段集中注册", bundle.DimNetwork, "F.subnet_register_1d >= 5", 40, "", "机房网段 1 天注册 {{F.subnet_register_1d}} 个"),
			rule("device_reuse", "设备重复注册", bundle.DimDevice, "F.device_register_7d >= 3", 60, "", "设备 7 天注册 {{F.device_register_7d}} 个"),
			rule("device_many_users", "设备挂多号", bundle.DimGraph, "F.g_device_users >= 8", 80, "block", "设备上已有 {{F.g_device_users}} 个账号"),
		}},
		{Key: "marketing", Name: "营销反作弊", Description: "羊毛党、设备农场、邀请裂变", Scenes: []string{"invite", "lottery", "signin", "points_redeem", "points_gift", "ad_reward", "cardkey", "vip_trial"}, Rules: []store.Rule{
			rule("device_accounts", "一机多号", bundle.DimDevice, "F.device_accounts_1d >= 3", 50, "", "设备 1 天出现 {{F.device_accounts_1d}} 个账号"),
			rule("graph_device_accounts", "同设备账号团", bundle.DimGraph, "F.g_device_accounts >= 5", 60, "", "与 {{F.g_device_accounts}} 个账号共用设备"),
			rule("invite_burst", "邀请裂变异常", bundle.DimGraph, "scene == 'invite' && F.g_invite_tree >= 200", 60, "", "三层邀请树 {{F.g_invite_tree}} 人"),
			rule("farm_ban", "设备农场封禁", bundle.DimDevice, "F.v_similar_banned >= 3 && F.device_tampered == 1", 0, "ban", "改机设备的设备码与多台被封设备几乎相同"),
			rule("user_blocked_recently", "近期多次被拦", bundle.DimAccount, "F.user_blocked_7d >= 5", 40, "", "7 天被拦截 {{F.user_blocked_7d}} 次"),
		}},
		{Key: "payment", Name: "支付风控", Description: "大额、频繁退款、新设备大额", Scenes: []string{"payment"}, Rules: []store.Rule{
			rule("big_amount", "单笔大额", bundle.DimBehavior, "amount >= 2000", 30, "", "单笔 {{amount}}"),
			rule("daily_amount", "当日累计大额", bundle.DimBehavior, "F.user_paid_1d + amount >= 10000", 50, "", "当日累计 {{F.user_paid_1d + amount}}"),
			rule("refund_abuse", "频繁退款", bundle.DimAccount, "F.user_refund_30d >= 3", 60, "", "30 天退款 {{F.user_refund_30d}} 次"),
			rule("pay_risky_network", "机房或 Tor 支付", bundle.DimNetwork, "(F.net_idc_cn == 1 || F.net_tor == 1) && amount >= 500", 40, "", "境内机房或 Tor 下单 {{amount}}"),
		}},
		// 地理异常：信号由账号的登录地理画像算出（geo.*，见 geopolicy），判定阈值在地理风控的「异地判定」里设置
		{Key: "geo", Name: "地理异常", Description: "不可能旅行、新国家、新省份、远离常住地", Scenes: []string{"login", "oauth_login", "passkey_login", "qr_login", "password_change", "contact_change", "account_delete", "payment", "points_gift"}, Rules: []store.Rule{
			rule("geo_impossible_travel", "不可能旅行", bundle.DimGeo, "geo.impossible_travel", 60, "", "{{int(geo.gap_minutes)}} 分钟内移动约 {{int(geo.travel_km)}} 公里"),
			rule("geo_new_country", "首次出现的国家", bundle.DimGeo, "geo.new_country", 25, "", "首次从 {{net.country}} 登录"),
			rule("geo_new_province", "首次出现的省份", bundle.DimGeo, "geo.new_province", 10, "", "首次从 {{net.province}} 登录"),
			rule("geo_far_from_home", "远离常住地", bundle.DimGeo, "geo.far_from_home", 15, "", "距常住地约 {{int(geo.home_km)}} 公里"),
		}},
		{Key: "verify_code", Name: "短信轰炸", Description: "验证码接口刷量", Scenes: []string{"verify_code"}, Rules: []store.Rule{
			rule("ip_sms_burst", "IP 刷验证码", bundle.DimBehavior, "F.ip_scene_1m >= 5 || F.ip_scene_1h >= 30", 80, "", "IP 请求验证码过于频繁"),
			rule("phone_sms_burst", "号码被轰炸", bundle.DimAccount, "F.phone_scene_1h >= 8", 80, "block", "号码 1 小时请求 {{F.phone_scene_1h}} 次"),
		}},
	}
}

// Seed 写入缺的内置场景与起步特征（已存在的不动）
func Seed(ctx context.Context, s *store.Store) error {
	for _, f := range Features() {
		if _, err := s.GetFeature(ctx, f.Key); errors.Is(err, store.ErrNotFound) {
			if err := s.UpsertFeature(ctx, &f, "system"); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	for _, sc := range Scenes() {
		if _, err := s.GetScene(ctx, sc.Key); errors.Is(err, store.ErrNotFound) {
			if err := s.UpsertScene(ctx, &sc, "system"); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// Apply 把模板装到场景上：已存在的同键规则跳过；observe 为真时以观察模式装
func Apply(ctx context.Context, s *store.Store, tplKey, sceneKey string, observe bool, by string) (installed, skipped int, err error) {
	var tpl *Template
	for _, t := range Templates() {
		if t.Key == tplKey {
			t := t
			tpl = &t
		}
	}
	if tpl == nil {
		return 0, 0, errors.New("模板不存在")
	}
	existing, err := s.ListRules(ctx, sceneKey)
	if err != nil {
		return 0, 0, err
	}
	have := map[string]bool{}
	for _, r := range existing {
		if r.Scene == sceneKey {
			have[r.Key] = true
		}
	}
	for _, r := range tpl.Rules {
		if have[r.Key] {
			skipped++
			continue
		}
		r.Scene = sceneKey
		r.TemplateKey = tpl.Key
		if observe {
			r.Mode = bundle.ModeObserve
		}
		if err := s.SaveRule(ctx, &r, by); err != nil {
			return installed, skipped, err
		}
		installed++
	}
	return installed, skipped, nil
}
