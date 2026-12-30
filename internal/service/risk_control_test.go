package service

import (
	"context"
	"testing"

	firewalldomain "aegis/internal/domain/firewall"
	riskcontrol "aegis/services/risk/control"
	riskevents "aegis/services/risk/events"

	miniredis "github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// riskWithControl 应用 7 总开关关闭，应用 8 只关地理访问，应用 9 没有改过
func riskWithControl(t *testing.T, platformOn bool) *RiskService {
	t.Helper()
	off, geoOff, platform := riskcontrol.Default(), riskcontrol.Default(), riskcontrol.Default()
	off.Enabled = false
	geoOff.Modules[riskcontrol.ModuleGeo] = false
	platform.Enabled = platformOn
	control := &RiskControlService{log: zap.NewNop()}
	control.cur.Store(&riskcontrol.Snapshot{Platform: platform, Apps: map[int64]riskcontrol.Settings{7: off, 8: geoOff}})
	mr := miniredis.RunT(t)
	risk := &RiskService{log: zap.NewNop(), redis: redislib.NewClient(&redislib.Options{Addr: mr.Addr()}), prefix: "t:"}
	risk.SetControl(control)
	return risk
}

func TestRiskAllowedFollowsBothScopes(t *testing.T) {
	risk := riskWithControl(t, true)
	for _, m := range riskcontrol.ModuleKeys() {
		if risk.Allowed(7, m) {
			t.Errorf("应用总开关关闭后 %s 仍生效", m)
		}
		if !risk.Allowed(9, m) || !risk.Allowed(0, m) {
			t.Errorf("别的应用与无应用请求的 %s 不该受影响", m)
		}
		if riskWithControl(t, false).Allowed(9, m) {
			t.Errorf("平台总开关关闭后 %s 仍生效", m)
		}
	}
	var none *RiskService
	if !none.Allowed(1, riskcontrol.ModuleGeo) {
		t.Error("没接开关时应全部生效")
	}
}

func TestRiskCommandsRespectSwitch(t *testing.T) {
	ctx := context.Background()
	risk := riskWithControl(t, true)
	// 应用关了风控：自动处置直接记为完成，不执行也不重投
	auto := riskevents.Command{ID: "auto", Kind: "account_ban", AppID: 7}
	if err := risk.execute(ctx, auto); err != nil {
		t.Fatal(err)
	}
	if n, _ := risk.redis.Exists(ctx, risk.doneKey("auto")).Result(); n != 1 {
		t.Error("被开关挡下的命令应记为已处理")
	}
	for _, cmd := range []riskevents.Command{
		{Kind: "account_ban", Operator: "林晓"},
		{Kind: "account_unban"},
		{Kind: "firewall_unban"},
	} {
		if riskCommandAutomatic(cmd) {
			t.Errorf("%+v 不该受自动处置开关约束", cmd)
		}
	}
	if riskCommandModule(riskevents.CmdGeoAnomalyNotify) != riskcontrol.ModuleBehavior || riskCommandModule("account_ban") != riskcontrol.ModuleDisposal {
		t.Error("命令归属的模块不对")
	}
}

func TestGeoAccessExemptsOnlyWhenEveryAppIsOff(t *testing.T) {
	g := &GeoAccess{log: zap.NewNop(), risk: riskWithControl(t, true)}
	for name, tc := range map[string]struct {
		apps []int64
		want bool
	}{
		"应用关闭":         {[]int64{7}, true},
		"只关地理访问":       {[]int64{8}, true},
		"夹带没关的应用，规则照常": {[]int64{7, 9}, false},
		"没有改过的应用":      {[]int64{9}, false},
		"认不出应用时不豁免":    {nil, false},
	} {
		ctx := firewalldomain.WithApps(context.Background(), func() []int64 { return tc.apps })
		if got := g.appsExempt(ctx); got != tc.want {
			t.Errorf("%s：%v", name, got)
		}
	}
	if g.appsExempt(context.Background()) {
		t.Error("上下文里没有应用时不该豁免")
	}
}
