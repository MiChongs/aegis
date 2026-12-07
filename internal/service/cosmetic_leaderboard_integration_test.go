package service

import (
	"testing"

	"go.uber.org/zap"

	"aegis/internal/domain/cosmetic"
	pgrepo "aegis/internal/repository/postgres"
)

// 排行榜身份展示的端到端集成测试（真实 Postgres）：
// 领航者没戴任何东西也自动换上本档专属里稀有度最高的号码铭牌与会员铭牌，自己戴了低一级的也照样换成最高级；
// 不在专属档位里的会员显示自己戴的会员铭牌；普通用户只有号码；装扮关闭时只带号码。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55461/postgres go test ./internal/service -run TestCosmeticLeaderboardIntegration
func TestCosmeticLeaderboardIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	svc := NewCosmeticService(zap.NewNop(), pg, nil)
	const appID = int64(40631)
	mustExec(t, ctx, pool, `INSERT INTO apps (id, name) VALUES ($1, 'cosmetic-leaderboard') ON CONFLICT DO NOTHING`, appID)
	settings := cosmetic.Settings{AppID: appID, Enabled: true, BadgeSlots: 3, UpdatedBy: "admin"}
	if _, err := svc.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}

	var navigator, svip int64
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, '领航者') RETURNING id`, appID).Scan(&navigator); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, 'SVIP') RETURNING id`, appID).Scan(&svip); err != nil {
		t.Fatal(err)
	}

	live := func(slot, code, template, rarity string, unlock cosmetic.Unlock) *cosmetic.Item {
		t.Helper()
		item, err := svc.CreateItem(ctx, cosmetic.ItemInput{AppID: appID, Slot: slot, Code: code, Name: code, Rarity: rarity, Unlock: unlock}, template)
		if err != nil {
			t.Fatalf("建 %s 失败：%v", code, err)
		}
		if _, err := svc.Publish(ctx, appID, item.ID, "首发", "admin"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SetStatus(ctx, appID, item.ID, cosmetic.StatusActive); err != nil {
			t.Fatal(err)
		}
		return item
	}
	navOnly := cosmetic.Unlock{Mode: cosmetic.UnlockVIP, TierIDs: []int64{navigator}}
	goldVip := live(cosmetic.SlotVIPPlate, "gold_vip", "plate_vip_black_gold", cosmetic.RarityLegendary, navOnly)
	silverVip := live(cosmetic.SlotVIPPlate, "silver_vip", "plate_vip_black_gold", cosmetic.RarityEpic, navOnly)
	goldID := live(cosmetic.SlotIDPlate, "gold_id", "plate_id_black_gold", cosmetic.RarityLegendary, navOnly)
	freeVip := live(cosmetic.SlotVIPPlate, "free_vip", "", cosmetic.RarityRare, cosmetic.Unlock{Mode: cosmetic.UnlockFree})

	nav := insertTestUser(t, ctx, pool, appID, "lb-nav", "0")
	member := insertTestUser(t, ctx, pool, appID, "lb-svip", "0")
	plain := insertTestUser(t, ctx, pool, appID, "lb-plain", "0")
	mustExec(t, ctx, pool, `INSERT INTO vip_transactions (transaction_no, user_id, appid, plan_name, duration_days, pay_channel, tier_id, lifetime)
VALUES ('LB-VT-1', $1, $2, '领航者', 0, 'admin', $3, TRUE)`, nav, appID, navigator)
	mustExec(t, ctx, pool, `UPDATE users SET vip_lifetime_at = NOW() WHERE id = $1`, nav)
	mustExec(t, ctx, pool, `INSERT INTO vip_transactions (transaction_no, user_id, appid, plan_name, duration_days, pay_channel, expire_after, tier_id)
VALUES ('LB-VT-2', $1, $2, 'SVIP', 30, 'admin', NOW() + INTERVAL '30 days', $3)`, member, appID, svip)
	mustExec(t, ctx, pool, `UPDATE users SET vip_expire_at = NOW() + INTERVAL '30 days' WHERE id = $1`, member)
	if _, err := svc.Equip(ctx, EquipInput{AppID: appID, UserID: member, Slot: cosmetic.SlotVIPPlate, CosmeticID: freeVip.ID}); err != nil {
		t.Fatal(err)
	}

	numberOf := func(userID int64) string {
		var number string
		if err := pool.QueryRow(ctx, `SELECT number FROM users WHERE id = $1`, userID).Scan(&number); err != nil {
			t.Fatal(err)
		}
		return number
	}
	users := []int64{nav, member, plain}
	lookup := func() map[int64]LeaderboardIdentity {
		t.Helper()
		out := svc.LookupLeaderboard(ctx, appID, users, "")
		for _, uid := range users {
			if got, ok := out[uid]; !ok || got.Number == "" || got.Number != numberOf(uid) {
				t.Fatalf("用户 %d 的号码不对：%+v", uid, got)
			}
		}
		return out
	}
	checkNavigator := func(name string, got LeaderboardIdentity) {
		t.Helper()
		if got.Loadout == nil || got.Loadout.VIPPlate == nil || got.Loadout.VIPPlate.ID != goldVip.ID ||
			got.Loadout.IDPlate == nil || got.Loadout.IDPlate.ID != goldID.ID {
			t.Fatalf("%s：领航者应自动戴上最高级的两枚铭牌：%+v", name, got.Loadout)
		}
		if got.Membership == nil || !got.Membership.Lifetime || got.Membership.PlanName == "" {
			t.Fatalf("%s：领航者应带出永久会员事实：%+v", name, got.Membership)
		}
	}

	out := lookup()
	checkNavigator("没戴任何东西", out[nav])
	if got := out[member]; got.Loadout == nil || got.Loadout.VIPPlate == nil || got.Loadout.VIPPlate.ID != freeVip.ID ||
		got.Loadout.IDPlate != nil || got.Membership == nil || got.Membership.Lifetime || got.Membership.ExpireAt == nil {
		t.Fatalf("不在专属档位里的会员应显示自己戴的会员铭牌：%+v %+v", got.Loadout, got.Membership)
	}
	if got := out[plain]; got.Loadout != nil || got.Membership != nil {
		t.Fatalf("普通用户只应有号码：%+v %+v", got.Loadout, got.Membership)
	}

	// 领航者自己戴了低一级的，排行榜上仍是最高级
	if _, err := svc.Equip(ctx, EquipInput{AppID: appID, UserID: nav, Slot: cosmetic.SlotVIPPlate, CosmeticID: silverVip.ID}); err != nil {
		t.Fatal(err)
	}
	checkNavigator("戴了低一级的", lookup()[nav])
	// 普通的按主键查（「我的」页、邀请列表）仍是自己戴的那件
	if mine := svc.LookupByUserIDs(ctx, appID, []int64{nav}, ""); mine[nav].VIPPlate == nil || mine[nav].VIPPlate.ID != silverVip.ID || mine[nav].IDPlate != nil {
		t.Fatalf("排行榜以外仍按佩戴显示：%+v", mine[nav])
	}

	// 装扮关闭时只带号码
	settings.Enabled = false
	if _, err := svc.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	for uid, got := range lookup() {
		if got.Loadout != nil || got.Membership != nil {
			t.Fatalf("装扮关闭时用户 %d 不应带装扮与会员事实：%+v", uid, got)
		}
	}
}
