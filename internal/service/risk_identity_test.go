package service

import (
	"testing"

	authdomain "aegis/internal/domain/auth"
	plugindomain "aegis/internal/domain/plugin"
	userdomain "aegis/internal/domain/user"
	riskevents "aegis/services/risk/events"
)

// 第三方首次登录的评估：昵称不当登录名，带第三方身份的摘要
func TestOAuthLoginRiskExtra(t *testing.T) {
	extra := oauthLoginRiskExtra(authdomain.ProviderProfile{Provider: "QQ", ProviderUserID: "openid-1", UnionID: "union-1", Nickname: "1"}, true)
	if extra[riskevents.PropIdentityProvider] != "qq" || extra[riskevents.PropIdentityKey] != riskevents.Digest("union-1") {
		t.Fatalf("缺第三方身份摘要：%v", extra)
	}
	if extra["newUser"] != true || extra[riskevents.PropIdentityNickname] != "1" {
		t.Fatalf("新用户标记或昵称不对：%v", extra)
	}
	if _, ok := extra["account"]; ok {
		t.Fatalf("昵称不能放进 account（风控会把它当登录名读）：%v", extra)
	}
}

// 密码登录核对之前：只认出一个账号时按它的用户名评估
func TestLoginRiskAccount(t *testing.T) {
	user := &userdomain.User{ID: 596, Account: "Axl_Q"}
	cases := []struct {
		name, input string
		candidates  []*userdomain.User
		want        string
		identifier  string
	}{
		{"用号码登录", "1", []*userdomain.User{user}, "Axl_Q", "1"},
		{"用邮箱登录", "sg_797@163.com", []*userdomain.User{user}, "Axl_Q", "sg_797@163.com"},
		{"用用户名登录（大小写不同）", "axl_q", []*userdomain.User{user}, "axl_q", ""},
		{"共享邮箱认出两个账号", "a@b.com", []*userdomain.User{user, {ID: 7, Account: "other"}}, "a@b.com", ""},
		{"没有这个账号", "nobody", nil, "nobody", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, extra := loginRiskAccount(c.input, c.candidates)
			if got != c.want {
				t.Fatalf("登录名 %q，期望 %q", got, c.want)
			}
			if id, _ := extra["identifier"].(string); id != c.identifier {
				t.Fatalf("identifier %q，期望 %q", id, c.identifier)
			}
		})
	}
}

// 登录失败钩子：按账号的用户名记，输入的标识进属性
func TestHookEventLoginFailedUsesAccountName(t *testing.T) {
	app, uid := int64(10000), int64(596)
	e, ok := hookEvent(HookAuthLoginFailed,
		map[string]any{"account": "1", "accountName": "Axl_Q", "appId": app, "ip": "111.55.152.146", "userId": uid, "deviceId": "8f19f804bde88fda43cd9ff3c3327e0c"},
		plugindomain.HookMetadata{IP: "111.55.152.146", AppID: &app, UserID: &uid})
	if !ok || e.Type != riskevents.TypeLoginFail {
		t.Fatalf("应生成登录失败事件：%+v", e)
	}
	if e.Account != "Axl_Q" || e.Props["identifier"] != "1" || e.DeviceID == "" || e.UserID != uid {
		t.Fatalf("事件字段不对：%+v", e)
	}
	// 旧调用方没带 accountName：照旧用输入的标识
	e, _ = hookEvent(HookAuthLoginFailed, map[string]any{"account": "alice", "appId": app}, plugindomain.HookMetadata{AppID: &app})
	if e.Account != "alice" || e.Props != nil {
		t.Fatalf("没有 accountName 时应保持原样：%+v", e)
	}
}
