package service

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"go.uber.org/zap"

	"aegis/internal/domain/usernumber"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// 号码规则的端到端集成测试：真实 Postgres（全部迁移跑两遍）。
// 「短号默认关闭 → 开放 3–4 位并给 SVIP 一条免费的四位 AABB 规则 → 普通会员被拦下、SVIP 自选成功、规则记在用户上 →
// 配额满了别人拿不到 → 积分花费的生日号 → 档位方案的冷却 → 会员到期后巡检记收回时间、宽限期到了收回成普通号、旧号冻结给本人 →
// 规则推出的发号排除让新用户拿不到独占号 → 设置改动日志 → 管理员收回 / 结束冷却 / 豁免 / 库存 / 按规则统计」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestUserNumberRulesIntegration -p 1
func TestUserNumberRulesIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	numbers := NewUserNumberService(zap.NewNop(), pg, nil)
	clock := time.Now()
	numbers.now = func() time.Time { return clock }

	const appID = int64(33100)
	mustExec(t, ctx, pool, `INSERT INTO apps (id, name) VALUES ($1, 'user-number-rules') ON CONFLICT DO NOTHING`, appID)
	var svip, vip int64
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, 'SVIP') RETURNING id`, appID).Scan(&svip); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, 'VIP') RETURNING id`, appID).Scan(&vip); err != nil {
		t.Fatal(err)
	}
	seq := 0
	grantTier := func(userID, tierID int64) {
		seq++
		mustExec(t, ctx, pool, `INSERT INTO vip_transactions (transaction_no, user_id, appid, plan_name, duration_days, pay_channel, expire_after, tier_id)
VALUES ($1, $2, $3, '会员', 30, 'admin', NOW() + INTERVAL '30 days', $4)`, "UNR-VT-"+strconv.Itoa(seq), userID, appID, tierID)
		mustExec(t, ctx, pool, `UPDATE users SET vip_expire_at = NOW() + INTERVAL '30 days' WHERE id = $1`, userID)
	}
	expireVip := func(userID int64) {
		mustExec(t, ctx, pool, `UPDATE vip_transactions SET expire_after = NOW() - INTERVAL '1 day' WHERE user_id = $1`, userID)
		mustExec(t, ctx, pool, `UPDATE users SET vip_expire_at = NOW() - INTERVAL '1 day' WHERE id = $1`, userID)
	}
	code := func(err error) int {
		t.Helper()
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return appErr.Code
		}
		t.Fatalf("not an app error: %v", err)
		return 0
	}

	guest := insertTestUser(t, ctx, pool, appID, "unr-guest", "0")
	plainVip := insertTestUser(t, ctx, pool, appID, "unr-vip", "0")
	star := insertTestUser(t, ctx, pool, appID, "unr-svip", "0")
	other := insertTestUser(t, ctx, pool, appID, "unr-svip2", "0")
	grantTier(plainVip, vip)
	grantTier(star, svip)
	grantTier(other, svip)

	// 短号默认关闭
	check, err := numbers.Check(ctx, appID, star, "3377")
	if err != nil {
		t.Fatal(err)
	}
	if check.Reason != numberReasonShort || check.Valid {
		t.Fatalf("short closed by default: %+v", check)
	}

	settings, err := numbers.Settings(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	draft := *settings
	draft.CooldownDays = 7
	draft.Short = usernumber.ShortPolicy{Enabled: true, Lengths: []int{3, 4}, Quotas: [4]int{0, 0, 0, 1}}
	draft.Profiles = []usernumber.Profile{{Audience: usernumber.AudienceTier, TierID: svip, CooldownDays: 0}}
	draft.Retention = usernumber.Retention{Mode: usernumber.RetentionKeep}
	draft.Rules = []usernumber.Rule{
		{ID: "svip4", Name: "SVIP 四位 AABB", Enabled: true, Exclusive: true,
			Match:     usernumber.Matcher{Kind: usernumber.MatchTemplate, Template: "AABB", Anchor: usernumber.AnchorFull, Lengths: []int{4}},
			Access:    []usernumber.Access{{Audience: usernumber.AudienceTier, TierID: svip, Pick: true, Draw: true, DrawWeight: 5, Cost: usernumber.Cost{Kind: usernumber.CostFree}}},
			Retention: usernumber.Retention{Mode: usernumber.RetentionReclaim, GraceDays: 3}},
		{ID: "tail77", Name: "尾号 77 只给会员", Enabled: true, Exclusive: true,
			Match:  usernumber.Matcher{Kind: usernumber.MatchTail, Values: []string{"77"}},
			Access: []usernumber.Access{{Audience: usernumber.AudienceMember, Pick: true}}},
		{ID: "bday", Name: "生日号花积分", Enabled: true,
			Match:  usernumber.Matcher{Kind: usernumber.MatchBirthday, Format: usernumber.BirthdayMMDD},
			Access: []usernumber.Access{{Audience: usernumber.AudienceAll, Pick: true, Cost: usernumber.Cost{Kind: usernumber.CostPoints, Amount: 300}}}},
	}
	if _, err := numbers.SaveSettings(ctx, appID, draft, "tester"); err != nil {
		t.Fatal(err)
	}
	logs, total, err := numbers.SettingsLog(ctx, appID, 1, 20)
	if err != nil || total != 1 || len(logs[0].Summary) == 0 || logs[0].Operator != "tester" {
		t.Fatalf("settings log: %d %+v %v", total, logs, err)
	}

	// 普通会员被拦下，SVIP 自选免费
	if check, err = numbers.Check(ctx, appID, plainVip, "3377"); err != nil {
		t.Fatal(err)
	}
	if !check.Available || check.CanChange || check.Block != numberBlockRule || len(check.NeedAudiences) != 1 || check.NeedAudiences[0] != "SVIP" {
		t.Fatalf("vip blocked by rule: %+v", check)
	}
	if _, err := numbers.Change(ctx, appID, plainVip, "3377", 0, "", 0); code(err) != errCodeUserNumberRuleLocked {
		t.Fatalf("vip change: %v", err)
	}
	if check, err = numbers.Check(ctx, appID, star, "3377"); err != nil {
		t.Fatal(err)
	}
	if !check.CanChange || check.Rule != "svip4" || check.Cost == nil || check.Cost.Kind != usernumber.CostFree {
		t.Fatalf("svip check: %+v", check)
	}
	res, err := numbers.Change(ctx, appID, star, "3377", 0, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rule != "svip4" || res.Source != usernumber.SourceRule || res.NextChangeAt != nil {
		t.Fatalf("svip change result (cooldown 0 via profile): %+v", res)
	}
	rec, _ := pg.GetUserNumber(ctx, appID, star)
	if rec.Number != "3377" || rec.Rule != "svip4" {
		t.Fatalf("rule recorded on user: %+v", rec)
	}

	// 配额 1：四位短号已经发出 1 个，另一个 SVIP 拿不到
	if check, err = numbers.Check(ctx, appID, other, "5566"); err != nil {
		t.Fatal(err)
	}
	if check.Block != numberBlockQuota {
		t.Fatalf("quota block: %+v", check)
	}
	if _, err := numbers.Change(ctx, appID, other, "5566", 0, "", 0); code(err) != errCodeUserNumberQuota {
		t.Fatalf("quota change: %v", err)
	}

	// 尾号 77 独占给会员：非会员拿不到
	if _, err := numbers.Change(ctx, appID, guest, "530271677", 0, "", 0); code(err) != errCodeUserNumberRuleLocked {
		t.Fatalf("tail 77 for guest: %v", err)
	}

	// 生日号花积分：不够报 42940，够了扣 300
	if _, err := numbers.Change(ctx, appID, guest, "530290520", 0, "", 0); code(err) != errCodeUserNumberNoPoints {
		t.Fatalf("birthday without points: %v", err)
	}
	mustExec(t, ctx, pool, `UPDATE users SET integral = 1000 WHERE id = $1`, guest)
	res, err = numbers.Change(ctx, appID, guest, "530290520", 0, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Charged == nil || res.Charged.Kind != usernumber.CostPoints || res.NextChangeAt == nil {
		t.Fatalf("birthday change: %+v", res)
	}
	var integral int64
	_ = pool.QueryRow(ctx, `SELECT integral FROM users WHERE id = $1`, guest).Scan(&integral)
	if integral != 700 {
		t.Fatalf("points charged: %d", integral)
	}

	// 摇号：SVIP 的候选里会出现按规则造的四位号（配额满时被跳过），非会员摇不到尾号 77
	mustExec(t, ctx, pool, `UPDATE users SET number_changed_at = NULL WHERE id = $1`, guest)
	if _, err := pg.AdjustUserNumberRight(ctx, appID, guest, usernumber.RightDraw, 0, 3, "tester", ""); err != nil {
		t.Fatal(err)
	}
	drawn, err := numbers.Draw(ctx, appID, guest)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range drawn.Draw.Candidates {
		d := c.Number
		if len(d) <= 4 || d[len(d)-2:] == "77" {
			t.Fatalf("guest drew a number reserved by rules: %s", c.Number)
		}
	}

	// 会员到期：巡检记收回时间，宽限期到了收回
	expireVip(star)
	sweep, err := numbers.SweepRetention(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	if sweep.Lapsing != 1 || sweep.Reclaimed != 0 {
		t.Fatalf("first sweep: %+v", sweep)
	}
	me, err := numbers.Me(ctx, appID, star)
	if err != nil {
		t.Fatal(err)
	}
	if me.LapseAt == nil || me.Rule == nil || me.Rule.ID != "svip4" {
		t.Fatalf("me shows lapse: %+v", me)
	}
	clock = clock.Add(4 * 24 * time.Hour)
	if sweep, err = numbers.SweepRetention(ctx, appID); err != nil || sweep.Reclaimed != 1 {
		t.Fatalf("second sweep: %+v %v", sweep, err)
	}
	rec, _ = pg.GetUserNumber(ctx, appID, star)
	if rec.Number == "3377" || rec.Rule != "" || len(rec.Number) != draft.DefaultLength || rec.Number[0] == '0' {
		t.Fatalf("reclaimed into plain number: %+v", rec)
	}
	hold, _ := pg.CheckUserNumber(ctx, appID, "3377")
	if hold.Hold == nil || hold.Hold.Kind != usernumber.HoldFrozen || hold.Hold.UserID == nil || *hold.Hold.UserID != star {
		t.Fatalf("old number frozen for owner: %+v", hold.Hold)
	}
	// 没恢复资格前，冻结的旧号也换不回去
	if _, err := numbers.Change(ctx, appID, star, "3377", 0, "", 0); code(err) != errCodeUserNumberRuleLocked {
		t.Fatalf("frozen own number without qualification: %v", err)
	}
	// 恢复资格后免费换回
	grantTier(star, svip)
	if res, err = numbers.Change(ctx, appID, star, "3377", 0, "", 0); err != nil || res.Source != usernumber.SourceFrozen {
		t.Fatalf("back to frozen number: %+v %v", res, err)
	}

	// 管理员：豁免后巡检不再动它；收回；结束冷却
	if err := numbers.ExemptRetention(ctx, appID, star); err != nil {
		t.Fatal(err)
	}
	expireVip(star)
	if sweep, err = numbers.SweepRetention(ctx, appID); err != nil || sweep.Lapsing != 0 {
		t.Fatalf("exempt user ignored: %+v %v", sweep, err)
	}
	if _, err := numbers.Reclaim(ctx, appID, star, "", "tester"); err != nil {
		t.Fatal(err)
	}
	if err := numbers.ResetCooldown(ctx, appID, guest); err != nil {
		t.Fatal(err)
	}
	if me, err = numbers.Me(ctx, appID, guest); err != nil || me.NextChangeAt != nil {
		t.Fatalf("cooldown reset: %+v %v", me, err)
	}

	// 新用户的默认号：规则推出的排除让它们不落在独占规则里（尾号 77）
	settings, _ = numbers.Settings(ctx, appID)
	for i := range 40 {
		id := insertTestUser(t, ctx, pool, appID, "unr-new-"+strconv.Itoa(i), "0")
		r, _ := pg.GetUserNumber(ctx, appID, id)
		if !settings.IsPlainDefault(r.Number) {
			t.Fatalf("default number %s is not plain under rules", r.Number)
		}
	}
	// 发号排除的 SQL 与 Go 的规则判定一致：Go 判为不能白送的默认位数号，SQL 一定也排除
	rnd := rand.New(rand.NewPCG(11, 12))
	for i := range 3000 {
		// 一成的样本首位是 0：SQL 一律不放行（默认号首位不为 0），Go 也一律判不能白送
		n := strconv.Itoa(100000000 + rnd.IntN(900000000))
		if i%10 == 0 {
			n = "0" + n[1:]
		}
		var plain bool
		if err := pool.QueryRow(ctx, `SELECT aegis_user_number_plain($1, $2)`, n, settings.PlainDeny).Scan(&plain); err != nil {
			t.Fatal(err)
		}
		if plain && !settings.IsPlainDefault(n) {
			t.Fatalf("SQL lets %s through but Go says it is not plain", n)
		}
	}

	// 模板（反向引用）与生日规则编成的排除正则在真实 Postgres 上同样是超集：Go 判命中的号，SQL 一定排除
	probe := usernumber.DefaultSettings()
	probe.Rules = []usernumber.Rule{
		{ID: "t1", Name: "模板 AABB", Enabled: true, Exclusive: true, Match: usernumber.Matcher{Kind: usernumber.MatchTemplate, Template: "AABB"}},
		{ID: "t2", Name: "模板 ABCABC 任意位置", Enabled: true, Tier: new(int), Match: usernumber.Matcher{Kind: usernumber.MatchTemplate, Template: "ABAxB", Anchor: usernumber.AnchorAny}},
		{ID: "t3", Name: "完整生日", Enabled: true, Exclusive: true, Match: usernumber.Matcher{Kind: usernumber.MatchBirthday, Format: usernumber.BirthdayYYYYMMDD}},
	}
	*probe.Rules[1].Tier = usernumber.TierRare
	probe.Normalize()
	if len(probe.PlainDeny) != 3 {
		t.Fatalf("probe deny: %v", probe.PlainDeny)
	}
	hits := 0
	for range 4000 {
		n := strconv.Itoa(100000000 + rnd.IntN(900000000))
		d := n
		matched := false
		for i := range probe.Rules {
			if probe.Rules[i].Match.Matches(d) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		hits++
		var plain bool
		if err := pool.QueryRow(ctx, `SELECT aegis_user_number_plain($1, $2)`, n, probe.PlainDeny).Scan(&plain); err != nil {
			t.Fatal(err)
		}
		if plain {
			t.Fatalf("SQL deny %v misses %s", probe.PlainDeny, n)
		}
	}
	if hits == 0 {
		t.Fatal("probe rules never matched")
	}

	// 预览：四位 AABB 对每类人的结论
	preview, err := numbers.Preview(ctx, appID, UserNumberPreviewRequest{Number: "8899", UserID: plainVip})
	if err != nil {
		t.Fatal(err)
	}
	if usernumber.FirstError(preview.Issues) != nil || preview.Number == nil || len(preview.Number.Matched) != 1 {
		t.Fatalf("preview: %+v", preview)
	}
	for _, cell := range preview.Number.Matrix {
		want := cell.Audience == usernumber.AudienceTier && cell.TierID == svip
		if (cell.Blocked == "") != want {
			t.Fatalf("preview cell %s: %+v", cell.Key, cell)
		}
	}
	if preview.Number.User == nil || preview.Number.User.Blocked != usernumber.BlockRule {
		t.Fatalf("preview for vip user: %+v", preview.Number.User)
	}

	// 库存与按规则统计
	inv, err := numbers.Inventory(ctx, appID)
	if err != nil || len(inv) != usernumber.HardMaxLength || !inv[3].Open || inv[3].Quota != 1 {
		t.Fatalf("inventory: %+v %v", inv, err)
	}
	stats, err := numbers.RuleStats(ctx, appID)
	if err != nil || len(stats) != 3 || stats[0].TakenTotal < 2 {
		t.Fatalf("rule stats: %+v %v", stats, err)
	}

	// 批量保留 3 位 AABB 不成立（模板 4 位）→ 按位数保留全部空闲的 3 位号（首位为 0 的「000」–「099」也算，共 1000 个）
	reserved, err := numbers.BulkReserve(ctx, appID, UserNumberBulkReserveRequest{Lengths: []int{3}, Note: "预留"}, "tester")
	if err != nil || len(reserved.Reserved) != 1000 || !slices.Contains(reserved.Reserved, "000") || !slices.Contains(reserved.Reserved, "007") {
		t.Fatalf("bulk reserve: %d %v", len(reserved.Reserved), err)
	}
}
