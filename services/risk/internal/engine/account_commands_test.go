package engine

import (
	"encoding/json"
	"testing"

	"aegis/services/risk/internal/bundle"
)

func commandTargets(cmds []Command) map[string]string {
	out := map[string]string{}
	for _, c := range cmds {
		out[c.Kind+":"+c.Target] = c.Value
	}
	return out
}

// 没登录（核对密码、建号之前）时不处置登录名与用户：登录名是对方输入的，可能是别人的号码、邮箱
func TestCommandsSkipAccountBeforeLogin(t *testing.T) {
	p := &Program{Bundle: testBundle()} // 处置对象：设备、账号
	policy := []any{
		map[string]any{"kind": CmdListAdd, "target": "account", "duration_seconds": json.Number("60")},
		map[string]any{"kind": CmdListAdd, "target": "user", "value": "596"},
	}

	got := commandTargets(p.commands("d1", &Env{AppID: 10000, Account: "1", AccountUserID: 596, DeviceID: "dev-1"}, bundle.ActionBan, policy))
	if got[CmdListAdd+":device"] != "dev-1" {
		t.Fatalf("设备照常拉黑：%v", got)
	}
	for _, k := range []string{CmdListAdd + ":account", CmdListAdd + ":user", CmdAccountBan + ":user"} {
		if _, ok := got[k]; ok {
			t.Fatalf("没登录时不该有 %s：%v", k, got)
		}
	}

	got = commandTargets(p.commands("d2", &Env{AppID: 10000, UserID: 596, Account: "Axl_Q", DeviceID: "dev-1"}, bundle.ActionBan, policy))
	if got[CmdAccountBan+":user"] != "596" || got[CmdListAdd+":account"] != "axl_q" || got[CmdListAdd+":user"] != "596" {
		t.Fatalf("已登录时照常处置账号：%v", got)
	}
}
