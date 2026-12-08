package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"go.uber.org/zap"

	"aegis/internal/domain/usernumber"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 短号申请的端到端集成测试：真实 Postgres。
// 未开放时拒收；提交即锁号（别人查号看到「审核中」、管理员不带 force 也指定不了）；每人只有一条待审核；
// 相关号码只给空闲的；发放后换上号、旧号冻结、来源记 apply；不发放放出号码并开始冷却；撤回不计冷却；
// 到期巡检标已过期并放出号码；号码被管理员保留后不能再发放；批量处理；同设备的待审核申请计数。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55433/postgres?sslmode=disable go test ./internal/service -run TestUserNumberApplyIntegration -p 1
func TestUserNumberApplyIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	numbers := NewUserNumberService(zap.NewNop(), pg, nil)
	clock := time.Now()
	numbers.now = func() time.Time { return clock }
	code := func(err error) int {
		t.Helper()
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return appErr.Code
		}
		t.Fatalf("not an app error: %v", err)
		return 0
	}

	const appID = int64(33300)
	mustExec(t, ctx, pool, `INSERT INTO apps (id, name) VALUES ($1, 'user-number-apply') ON CONFLICT DO NOTHING`, appID)
	alice := insertTestUser(t, ctx, pool, appID, "una-alice", "0")
	bob := insertTestUser(t, ctx, pool, appID, "una-bob", "0")
	carol := insertTestUser(t, ctx, pool, appID, "una-carol", "0")
	dave := insertTestUser(t, ctx, pool, appID, "una-dave", "0")
	mustExec(t, ctx, pool, `INSERT INTO user_profiles (user_id, nickname) VALUES ($1, '小爱') ON CONFLICT (user_id) DO UPDATE SET nickname = EXCLUDED.nickname`, alice)
	aliceOld, _ := pg.GetUserNumber(ctx, appID, alice)

	// 未开放：拒收，/numbers/me 不显示入口
	if _, err := numbers.Apply(ctx, appID, alice, "1", ""); code(err) != errCodeUserNumberApplyClosed {
		t.Fatalf("closed apply: %v", err)
	}
	me, err := numbers.Me(ctx, appID, alice)
	if err != nil || me.Rules.ApplyEnabled {
		t.Fatalf("apply entry hidden while closed: %+v %v", me.Rules, err)
	}

	st := usernumber.DefaultSettings()
	st.Short.Apply = usernumber.ApplyPolicy{Enabled: true, Lengths: []int{1, 2, 3, 4}, HoldDays: 7, RejectCooldownHours: 24}
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	if me, _ = numbers.Me(ctx, appID, alice); !me.Rules.ApplyEnabled || !slices.Equal(me.Rules.ApplyLengths, []int{1, 2, 3, 4}) {
		t.Fatalf("apply entry shown: %+v", me.Rules)
	}

	// 查号与提交：理由超长被拒；提交后号码锁定给 alice
	check, err := numbers.ApplyCheck(ctx, appID, alice, "1")
	if err != nil || !check.Available || check.Reason != usernumber.ApplyReasonAvailable || len(check.Related) != 0 {
		t.Fatalf("check 1: %+v %v", check, err)
	}
	long := ""
	for range usernumber.MaxApplyReasonRunes + 1 {
		long += "号"
	}
	if _, err := numbers.Apply(ctx, appID, alice, "1", long); code(err) != errCodeUserNumberApplyText {
		t.Fatalf("long reason: %v", err)
	}
	if _, err := numbers.Apply(ctx, appID, alice, "12345", ""); code(err) != errCodeUserNumberInvalid {
		t.Fatalf("5 digits: %v", err)
	}
	app1, err := numbers.Apply(ctx, appID, alice, "1", "  我的幸运数字  ")
	if err != nil || app1.Status != usernumber.ApplyPending || app1.Reason != "我的幸运数字" || app1.FromNumber != aliceOld.Number ||
		app1.Tier != usernumber.TierSupreme {
		t.Fatalf("apply 1: %+v %v", app1, err)
	}
	avail, _ := pg.CheckUserNumber(ctx, appID, "1")
	if avail.Hold == nil || avail.Hold.Kind != usernumber.HoldApply || avail.Hold.UserID == nil || *avail.Hold.UserID != alice {
		t.Fatalf("hold for 1: %+v", avail.Hold)
	}
	// 自己再查：申请中；再申请别的：已有待审核
	if check, _ = numbers.ApplyCheck(ctx, appID, alice, "1"); check.Reason != usernumber.ApplyReasonMine {
		t.Fatalf("own pending check: %+v", check)
	}
	if _, err := numbers.Apply(ctx, appID, alice, "2", ""); code(err) != errCodeUserNumberApplyPending {
		t.Fatalf("second pending: %v", err)
	}

	// 别人查「1」：审核中，并给出相关的空闲短号（不含 1 本身、全部空闲、各类都有）
	check, err = numbers.ApplyCheck(ctx, appID, bob, "1")
	if err != nil || check.Available || check.Reason != usernumber.ApplyReasonApplied || len(check.Related) != applyRelatedCount {
		t.Fatalf("bob check 1: %+v %v", check, err)
	}
	kinds := map[string]bool{}
	for _, r := range check.Related {
		if r.Number == "1" || r.KindLabel == "" {
			t.Fatalf("related item %+v", r)
		}
		kinds[r.Kind] = true
	}
	if !kinds[usernumber.RelatedNear] || !kinds[usernumber.RelatedRepeat] || !kinds[usernumber.RelatedPrefix] {
		t.Fatalf("related kinds %v", kinds)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "1", ""); code(err) != errCodeUserNumberApplied {
		t.Fatalf("bob apply 1: %v", err)
	}
	// 管理员不带 force 也指定不了申请中的号
	if _, err := numbers.Assign(ctx, appID, carol, "1", false, "", "admin"); code(err) != errCodeUserNumberApplied {
		t.Fatalf("assign applied number: %v", err)
	}
	// 9 位号不是短号
	if check, _ = numbers.ApplyCheck(ctx, appID, bob, aliceOld.Number); check.Reason != usernumber.ApplyReasonFormat {
		t.Fatalf("9 digits is not a short number: %+v", check)
	}

	// 申请页：待审核那条、1 位号 10 个里空闲 9 个
	state, err := numbers.ApplyState(ctx, appID, alice)
	if err != nil || state.Pending == nil || state.Pending.ID != app1.ID || len(state.Recent) != 1 || len(state.Stocks) != 4 {
		t.Fatalf("apply state: %+v %v", state, err)
	}
	if s := state.Stocks[0]; s.Length != 1 || s.Total != 10 || s.Free != 9 {
		t.Fatalf("1-digit stock: %+v", s)
	}
	free, err := numbers.ApplyFree(ctx, appID, alice, 1, 30)
	if err != nil || len(free) != 9 || slices.Contains(free, "1") {
		t.Fatalf("free 1-digit: %v %v", free, err)
	}
	if free, _ = numbers.ApplyFree(ctx, appID, alice, 5, 10); len(free) != 0 {
		t.Fatalf("5 digits is not open: %v", free)
	}

	// 审核列表：待审核在前，带昵称、当前号码、申请次数
	page, err := numbers.AdminApplications(ctx, appID, "", "", 1, 20)
	if err != nil || page.Total != 1 || page.Counts[usernumber.ApplyPending] != 1 || len(page.Statuses) != 5 {
		t.Fatalf("admin list: %+v %v", page, err)
	}
	row := page.Items[0]
	if row.Nickname != "小爱" || row.CurrentNumber != aliceOld.Number || row.Applied != 1 || row.Number != "1" || row.Account != "una-alice" {
		t.Fatalf("admin row: %+v", row)
	}
	if page, _ = numbers.AdminApplications(ctx, appID, "", "小爱", 1, 20); page.Total != 1 {
		t.Fatalf("search by nickname: %d", page.Total)
	}
	if page, _ = numbers.AdminApplications(ctx, appID, "", aliceOld.Number, 1, 20); page.Total != 1 {
		t.Fatalf("search by current number: %d", page.Total)
	}

	// 发放：换上「1」，旧号冻结给 alice，来源 apply，占用删掉
	approved, err := numbers.ApproveApplication(ctx, appID, app1.ID, "", "admin")
	if err != nil || approved.Status != usernumber.ApplyApproved || approved.DecidedBy != "admin" {
		t.Fatalf("approve: %+v %v", approved, err)
	}
	rec, _ := pg.GetUserNumber(ctx, appID, alice)
	if rec.Number != "1" || rec.ChangedAt != nil {
		t.Fatalf("alice after approve (admin assign does not start cooldown): %+v", rec)
	}
	history, _, _ := pg.ListUserNumberHistory(ctx, appID, alice, 1, 0)
	if len(history) != 1 || history[0].Source != usernumber.SourceApply || history[0].OldNumber == nil || *history[0].OldNumber != aliceOld.Number {
		t.Fatalf("history: %+v", history)
	}
	if avail, _ = pg.CheckUserNumber(ctx, appID, aliceOld.Number); avail.Hold == nil || avail.Hold.Kind != usernumber.HoldFrozen {
		t.Fatalf("old number frozen: %+v", avail.Hold)
	}
	if _, err := numbers.ApproveApplication(ctx, appID, app1.ID, "", "admin"); code(err) != errCodeUserNumberApplyNotFound {
		t.Fatalf("approve twice: %v", err)
	}
	// 发放之后别人查「1」：已被使用，相关号码照给
	if check, _ = numbers.ApplyCheck(ctx, appID, bob, "1"); check.Reason != usernumber.ApplyReasonTaken || check.Message != "号码已被使用" || len(check.Related) == 0 {
		t.Fatalf("taken check: %+v", check)
	}

	// 不发放：原因必填；放出号码、开始冷却
	app2, err := numbers.Apply(ctx, appID, bob, "22", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := numbers.RejectApplication(ctx, appID, app2.ID, "  ", "admin"); code(err) != errCodeUserNumberApplyText {
		t.Fatalf("reject without reason: %v", err)
	}
	rejected, err := numbers.RejectApplication(ctx, appID, app2.ID, "号码保留自用", "admin")
	if err != nil || rejected.Status != usernumber.ApplyRejected || rejected.DecisionNote != "号码保留自用" {
		t.Fatalf("reject: %+v %v", rejected, err)
	}
	if avail, _ = pg.CheckUserNumber(ctx, appID, "22"); avail.Hold != nil {
		t.Fatalf("22 released: %+v", avail.Hold)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "23", ""); code(err) != errCodeUserNumberApplyCooldown {
		t.Fatalf("reject cooldown: %v", err)
	}
	if state, _ = numbers.ApplyState(ctx, appID, bob); state.CooldownUntil == nil {
		t.Fatal("cooldown shown on the apply page")
	}
	clock = clock.Add(25 * time.Hour)

	// 撤回：放出号码、不计冷却
	app3, err := numbers.Apply(ctx, appID, bob, "23", "")
	if err != nil {
		t.Fatalf("apply after cooldown: %v", err)
	}
	if _, err := numbers.WithdrawApply(ctx, appID, alice, app3.ID); code(err) != errCodeUserNumberApplyNotFound {
		t.Fatalf("withdraw someone else's: %v", err)
	}
	if withdrawn, err := numbers.WithdrawApply(ctx, appID, bob, app3.ID); err != nil || withdrawn.Status != usernumber.ApplyWithdrawn {
		t.Fatalf("withdraw: %+v %v", withdrawn, err)
	}
	if avail, _ = pg.CheckUserNumber(ctx, appID, "23"); avail.Hold != nil {
		t.Fatalf("23 released after withdraw: %+v", avail.Hold)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "23", ""); err != nil {
		t.Fatalf("apply right after withdraw: %v", err)
	}

	// 到期：标已过期、放出号码
	app4, err := numbers.Apply(ctx, appID, carol, "333", "")
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(8 * 24 * time.Hour)
	if state, _ = numbers.ApplyState(ctx, appID, carol); state.Pending != nil {
		t.Fatalf("expired application is no longer pending: %+v", state.Pending)
	}
	if err := numbers.ExpireApplications(ctx); err != nil {
		t.Fatal(err)
	}
	page, _ = numbers.AdminApplications(ctx, appID, usernumber.ApplyExpired, "", 1, 20)
	if page.Total != 2 || page.Counts[usernumber.ApplyExpired] != 2 {
		t.Fatalf("expired: bob's 23 and carol's 333, got %+v", page.Counts)
	}
	if avail, _ = pg.CheckUserNumber(ctx, appID, "333"); avail.Hold != nil {
		t.Fatalf("333 released after expiry: %+v", avail.Hold)
	}
	if _, err := numbers.ApproveApplication(ctx, appID, app4.ID, "", "admin"); code(err) != errCodeUserNumberApplyNotFound {
		t.Fatalf("approve expired: %v", err)
	}

	// 号码被管理员保留后不能再发放
	app5, err := numbers.Apply(ctx, appID, dave, "66", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := numbers.Reserve(ctx, appID, []string{"66"}, "自用", nil, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := numbers.ApproveApplication(ctx, appID, app5.ID, "", "admin"); code(err) != errCodeUserNumberApplied {
		t.Fatalf("approve lost hold: %v", err)
	}
	if _, err := numbers.RejectApplication(ctx, appID, app5.ID, "号码已保留", "admin"); err != nil {
		t.Fatal(err)
	}
	if avail, _ = pg.CheckUserNumber(ctx, appID, "66"); avail.Hold == nil || avail.Hold.Kind != usernumber.HoldReserved {
		t.Fatalf("reject keeps the admin reservation: %+v", avail.Hold)
	}

	// 同设备：carol 与 dave 用过同一台设备，两人都有待审核的申请
	clock = clock.Add(25 * time.Hour)
	app6, err := numbers.Apply(ctx, appID, carol, "4444", "")
	if err != nil {
		t.Fatal(err)
	}
	app7, err := numbers.Apply(ctx, appID, dave, "5555", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{carol, dave} {
		mustExec(t, ctx, pool, `INSERT INTO user_login_devices (appid, user_id, device_key) VALUES ($1, $2, 'device-shared')`, appID, id)
	}
	page, _ = numbers.AdminApplications(ctx, appID, usernumber.ApplyPending, "", 1, 20)
	if page.Total != 2 || page.Items[0].ID != app6.ID || page.Items[0].SameDevicePending != 1 || page.Items[1].SameDevicePending != 1 {
		t.Fatalf("pending list (first come first): %+v", page.Items)
	}
	// 批量：不发放要原因；一条处理过的写明失败
	if _, err := numbers.BatchDecideApplications(ctx, appID, []int64{app6.ID}, ApplyActionReject, "", "admin"); code(err) != errCodeUserNumberApplyText {
		t.Fatalf("batch reject without reason: %v", err)
	}
	batch, err := numbers.BatchDecideApplications(ctx, appID, []int64{app6.ID, app7.ID, app1.ID}, ApplyActionApprove, "", "admin")
	if err != nil || len(batch.Done) != 2 || len(batch.Failed) != 1 || batch.Failed[0].ID != app1.ID {
		t.Fatalf("batch approve: %+v %v", batch, err)
	}
	if rec, _ = pg.GetUserNumber(ctx, appID, dave); rec.Number != "5555" {
		t.Fatalf("dave after batch: %+v", rec)
	}

	// 配额：4 位只给 1 个，已经发了 4444、5555 两个，再申请 4 位报配额已满
	st.Short.Quotas = [usernumber.ShortMaxLength]int{0, 0, 0, 1}
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "7777", ""); code(err) != errCodeUserNumberQuota {
		t.Fatalf("quota: %v", err)
	}
	inv, err := numbers.Inventory(ctx, appID)
	if err != nil || !inv[3].Open || inv[3].Remaining != 0 {
		t.Fatalf("inventory 4 digits: %+v %v", inv[3], err)
	}

	// 受众：只对领航者档位开放。不在档位里的人看不到入口、查号与提交都说明只对领航者开放、拿不到空闲短号
	var navigator int64
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, '领航者') RETURNING id`, appID).Scan(&navigator); err != nil {
		t.Fatal(err)
	}
	st.Short.Quotas = [usernumber.ShortMaxLength]int{}
	st.Short.Apply.Audience, st.Short.Apply.TierID = usernumber.AudienceTier, navigator
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err != nil {
		t.Fatal(err)
	}
	const closedMessage = "短号只有领航者用户可以申请"
	if me, _ = numbers.Me(ctx, appID, bob); me.Rules.ApplyEnabled || me.Rules.ApplyNotice != closedMessage {
		t.Fatalf("non-navigator should get the notice without the apply entry: %+v", me.Rules)
	}
	if check, _ = numbers.ApplyCheck(ctx, appID, bob, "8"); check.Reason != usernumber.ApplyReasonClosed || check.Message != closedMessage {
		t.Fatalf("non-navigator check: %+v", check)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "8", ""); code(err) != errCodeUserNumberApplyClosed {
		t.Fatalf("non-navigator apply: %v", err)
	}
	if free, _ = numbers.ApplyFree(ctx, appID, bob, 1, 10); len(free) != 0 {
		t.Fatalf("non-navigator free numbers: %v", free)
	}
	if state, _ = numbers.ApplyState(ctx, appID, bob); state.Enabled {
		t.Fatalf("non-navigator apply state: %+v", state)
	}
	mustExec(t, ctx, pool, `INSERT INTO vip_transactions (transaction_no, user_id, appid, plan_name, duration_days, pay_channel, tier_id, lifetime)
VALUES ('UNA-VT-1', $1, $2, '领航者', 0, 'admin', $3, TRUE)`, bob, appID, navigator)
	mustExec(t, ctx, pool, `UPDATE users SET vip_lifetime_at = NOW() WHERE id = $1`, bob)
	if me, _ = numbers.Me(ctx, appID, bob); !me.Rules.ApplyEnabled || me.Rules.ApplyNotice != "" {
		t.Fatalf("navigator sees the apply entry without a notice: %+v", me.Rules)
	}
	if _, err := numbers.Apply(ctx, appID, bob, "8", ""); err != nil {
		t.Fatalf("navigator apply: %v", err)
	}
	// 受众限定档位时必须选档位
	st.Short.Apply.TierID = 0
	if _, err := numbers.SaveSettings(ctx, appID, st, "admin"); err == nil {
		t.Fatal("tier audience without a tier should be rejected")
	}
}
