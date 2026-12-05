package service

import (
	"encoding/json"
	"strings"
	"testing"

	aidomain "aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	authdomain "aegis/internal/domain/auth"
	pgrepo "aegis/internal/repository/postgres"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// TestAIGatewayFreeQuotaIntegration 免费额度加价的端到端（docs/ai-billing.md「免费额度加价」）：
// 生图用每日免费额度与新人礼按 3 倍消耗、对话不加价、买来的额度包不加价、
// 免费额度折算后不够付时拒绝、结算溢出从免费额度补时同样折算、失败原样放回、退款按移走的额度还回。
//
// AEGIS_TEST_PG_DSN=postgres://…/aegis_aig_test go test ./internal/service -run TestAIGatewayFreeQuotaIntegration
func TestAIGatewayFreeQuotaIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	log := zap.NewNop()
	ai := NewAIProviderService(log, pg, "ai-gateway-test-master-key")
	gw := NewAIGatewayService(log, pg, nil, ai)
	upstream := newFakeAIUpstream(t)

	const appID = int64(31200)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'ai-free-quota-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := ai.Save(ctx, aidomain.ConfigMutation{AppID: appID, Name: ptrTo("fake"),
		Provider: ptrTo(aidomain.ProviderCustomOpenAI), Enabled: ptrTo(true),
		Settings: map[string]string{aidomain.KeyBaseURL: upstream.server.URL + "/v1"},
		Secrets:  map[string]string{aidomain.KeyAPIKey: "upstream-secret"}}); err != nil {
		t.Fatalf("建通道失败：%v", err)
	}
	dec := decimal.RequireFromString
	const point = aigateway.MicroPerPoint

	settings := aigateway.DefaultSettings()
	settings.Enabled = true
	settings.Sources = []string{aigateway.SourceFreeDaily, aigateway.SourcePack, aigateway.SourceCredit, aigateway.SourceWallet}
	settings.FreeDaily = dec("12")
	settings.WalletRate = dec("0.01")
	settings.RPM, settings.MaxConcurrent, settings.DefaultMaxTokens = 0, 100, 1000
	settings.Welcome = aigateway.WelcomeGift{Enabled: true, Amount: dec("60"), ValidityDays: 7}
	settings.FreeQuota = aigateway.FreeQuotaPricing{Enabled: true, Multiplier: dec("3"), Kinds: []string{aigateway.KindImage}}
	saveSettings := func(mutate func(*aigateway.Settings)) {
		t.Helper()
		next := settings
		mutate(&next)
		saved, err := gw.SaveSettings(ctx, appID, next, "test")
		if err != nil {
			t.Fatalf("保存设置失败：%v", err)
		}
		settings = *saved
	}
	saveSettings(func(*aigateway.Settings) {})
	if !settings.FreeQuota.Enabled || !settings.FreeQuota.Multiplier.Equal(dec("3")) {
		t.Fatalf("免费额度加价没有保存下来：%+v", settings.FreeQuota)
	}

	// 生图 5 点 / 张（假上游每次给 2 张）；对话 1.5 点 / 次。
	if _, err := gw.CreateModel(ctx, appID, aigateway.ModelInput{Model: "img", UpstreamModel: "up-img", Kind: aigateway.KindImage,
		ImagePrice: decimal.NewFromInt(5)}); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.CreateModel(ctx, appID, aigateway.ModelInput{Model: "chat", UpstreamModel: "up-ok", Kind: aigateway.KindChat,
		InputPrice: decimal.NewFromInt(2000), OutputPrice: decimal.NewFromInt(4000)}); err != nil {
		t.Fatal(err)
	}

	newUser := func(account, wallet string) (int64, *authdomain.Session, *AIGatewayPrincipal) {
		t.Helper()
		userID := insertTestUser(t, ctx, pool, appID, account, wallet)
		session := &authdomain.Session{AppID: appID, UserID: userID}
		created, err := gw.CreateKey(ctx, session, aigateway.KeyInput{Name: ptrTo("test")})
		if err != nil {
			t.Fatal(err)
		}
		principal, err := gw.Authenticate(ctx, created.Secret, "127.0.0.1", "go-test")
		if err != nil {
			t.Fatal(err)
		}
		return userID, session, principal
	}
	fresh := func(stale *AIGatewayPrincipal) *AIGatewayPrincipal {
		t.Helper()
		principal := *stale
		current, err := gw.GetSettings(ctx, appID)
		if err != nil {
			t.Fatal(err)
		}
		principal.Settings = *current
		return &principal
	}
	image := func(principal *AIGatewayPrincipal, path string, estimate int64) (*AIGatewayPassthroughResult, error) {
		t.Helper()
		return gw.RelayPassthrough(ctx, fresh(principal), AIGatewayPassthroughInput{
			Endpoint: aigateway.EndpointImageGenerate, Path: path, Model: "img",
			Build: func(upstreamModel string) ([]byte, string, error) {
				body, err := json.Marshal(map[string]any{"model": upstreamModel, "prompt": "cat", "n": estimate})
				return body, "application/json", err
			},
			Estimate: aigateway.Meters{Images: estimate},
			Meter: func(_ string, body []byte) (aigateway.Meters, bool, error) {
				return aigateway.MeterImages(body, "", "")
			},
		})
	}
	quotaOf := func(userID int64) (used, reserved int64) {
		t.Helper()
		err := pool.QueryRow(ctx, `SELECT COALESCE(SUM(used), 0)::bigint, COALESCE(SUM(reserved), 0)::bigint FROM ai_gateway_quota_usage
WHERE user_id = $1 AND source = $2`, userID, aigateway.SourceFreeDaily).Scan(&used, &reserved)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	lotOf := func(id int64) (remaining, frozen int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT remaining, frozen FROM ai_gateway_credit_lots WHERE id = $1`, id).
			Scan(&remaining, &frozen); err != nil {
			t.Fatal(err)
		}
		return
	}
	chargeOf := func(record *aigateway.Request, source string) aigateway.Charge {
		t.Helper()
		for _, charge := range record.Charges {
			if charge.Source == source {
				return charge
			}
		}
		t.Fatalf("调用 %s 没有来源 %s 的扣费：%+v", record.RequestNo, source, record.Charges)
		return aigateway.Charge{}
	}

	// ── 1. 免费额度折算后不够付：12 点每日额度只能付 4 点价格，3 张图要 15 点 ──
	user, session, principal := newUser("free-quota", "0")
	if _, err := image(principal, "images/generations", 3); errCode(err) != 40201 {
		t.Fatalf("每日免费额度按 3 倍只够付 4 点，15 点的暂扣应返回余额不足 40201，得到 %v", err)
	}
	if used, reserved := quotaOf(user); used != 0 || reserved != 0 {
		t.Fatalf("被拒的调用不应动额度：used %d reserved %d", used, reserved)
	}

	// 用户端模型列表与总览带出倍率。
	models, err := gw.Models(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range models {
		want := "1"
		if model.Kind == aigateway.KindImage {
			want = "3"
		}
		if !model.FreeQuotaMultiplier.Equal(dec(want)) {
			t.Fatalf("模型 %s 的免费额度倍率应为 %s，得到 %s", model.Model, want, model.FreeQuotaMultiplier)
		}
	}

	// ── 2. 新人礼 60 点按 3 倍能付 20 点：暂扣 15 点（每日额度 4 + 新人礼 11），实际 2 张 10 点 ──
	welcome, err := gw.ClaimWelcome(ctx, session)
	if err != nil {
		t.Fatalf("领新人礼失败：%v", err)
	}
	welcomeLot := welcome.Lot.ID
	result, err := image(principal, "images/generations", 3)
	if err != nil {
		t.Fatalf("生图失败：%v", err)
	}
	record := result.Record
	if record.Images != 2 || record.CostMicro != 10*point || record.ChargedMicro != 10*point {
		t.Fatalf("2 张图价格应为 10 点：%+v", record)
	}
	if !record.Billing.FreeQuotaMultiplier.Equal(dec("3")) {
		t.Fatalf("快照应记下倍率 3，得到 %s", record.Billing.FreeQuotaMultiplier)
	}
	if used, reserved := quotaOf(user); used != 12*point || reserved != 0 {
		t.Fatalf("每日额度付 4 点价格应用掉 12 点：used %d reserved %d", used, reserved)
	}
	if remaining, frozen := lotOf(welcomeLot); remaining != 42*point || frozen != 0 {
		t.Fatalf("新人礼付 6 点价格应移走 18 点：remaining %d frozen %d", remaining, frozen)
	}
	if charge := chargeOf(record, aigateway.SourceFreeDaily); charge.Micro != 4*point || charge.Quota != 12*point {
		t.Fatalf("每日额度扣费应记价格 4 点、额度 12 点：%+v", charge)
	}
	pack := chargeOf(record, aigateway.SourcePack)
	if pack.Micro != 6*point || len(pack.Lots) != 1 || pack.Lots[0].Micro != 18*point || pack.Lots[0].Price != 6*point {
		t.Fatalf("新人礼扣费应记价格 6 点、批次移走 18 点：%+v", pack)
	}
	var ledgerAmount int64
	if err := pool.QueryRow(ctx, `SELECT amount FROM ai_gateway_credit_ledger WHERE user_id = $1 AND kind = 'consume' AND ref_id = $2`,
		user, record.RequestNo).Scan(&ledgerAmount); err != nil {
		t.Fatal(err)
	}
	if ledgerAmount != -18*point {
		t.Fatalf("额度包流水应记实际移走的 -18 点，得到 %d", ledgerAmount)
	}

	// ── 3. 对话不在加价范围：新人礼按原价付 1.5 点 ──
	chatResult, err := gw.RelayChat(ctx, fresh(principal), AIGatewayChatInput{Endpoint: aigateway.EndpointChat,
		Request: aidomain.ChatRequest{Model: "chat", MaxTokens: 125,
			Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, strings.Repeat("a", 1500))}}}, nil)
	if err != nil {
		t.Fatalf("对话失败：%v", err)
	}
	if chatResult.Record.Billing.FreeQuotaMultiplier.GreaterThan(dec("1")) {
		t.Fatalf("对话不应加价：%s", chatResult.Record.Billing.FreeQuotaMultiplier)
	}
	if remaining, _ := lotOf(welcomeLot); remaining != 42*point-chatResult.Record.ChargedMicro {
		t.Fatalf("对话应按原价从新人礼扣 %d：remaining %d", chatResult.Record.ChargedMicro, remaining)
	}
	afterChat, _ := lotOf(welcomeLot)

	// ── 4. 上游失败：暂扣的批次原样放回（2 张 10 点价格，新人礼剩余按 3 倍够付）──
	if _, err := image(principal, "images/broken", 2); err == nil || errCode(err) == 40201 {
		t.Fatalf("应暂扣成功后因上游 404 失败，得到 %v", err)
	}
	if used, reserved := quotaOf(user); used != 12*point || reserved != 0 {
		t.Fatalf("失败调用不应动每日额度：used %d reserved %d", used, reserved)
	}
	if remaining, frozen := lotOf(welcomeLot); remaining != afterChat || frozen != 0 {
		t.Fatalf("失败调用应把新人礼原样放回：remaining %d frozen %d", remaining, frozen)
	}

	// ── 5. 退款：同一天的每日额度还回 12 点，新人礼还回 18 点 ──
	if _, err := gw.RefundRequest(ctx, aigateway.RefundInput{AppID: appID, RequestNo: record.RequestNo, Reason: "测试", Operator: "test"}); err != nil {
		t.Fatalf("退款失败：%v", err)
	}
	if used, _ := quotaOf(user); used != 0 {
		t.Fatalf("退款应还回 12 点每日额度：used %d", used)
	}
	if remaining, _ := lotOf(welcomeLot); remaining != afterChat+18*point {
		t.Fatalf("退款应还回 18 点新人礼：remaining %d", remaining)
	}
	var credit int64
	if err := pool.QueryRow(ctx, `SELECT credit FROM ai_gateway_accounts WHERE user_id = $1`, user).Scan(&credit); err != nil {
		t.Fatal(err)
	}
	if credit != 0 {
		t.Fatalf("全部退回原处，不应多出永久额度：%d", credit)
	}

	// ── 6. 买来的额度包按原价：每日额度付 4 点（用 12 点），额度包付 6 点（移走 6 点）──
	pkg, err := gw.CreatePackage(ctx, appID, aigateway.PackageInput{Name: "标准包", Points: dec("20"), Price: dec("1.00"), ValidityDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	buyer, buyerSession, buyerPrincipal := newUser("free-quota-buyer", "10.00")
	bought, err := gw.Purchase(ctx, buyerSession, pkg.ID, "free-quota-buy-1", nil, "127.0.0.1")
	if err != nil {
		t.Fatalf("购买失败：%v", err)
	}
	result, err = image(buyerPrincipal, "images/generations", 2)
	if err != nil {
		t.Fatalf("生图失败：%v", err)
	}
	if used, _ := quotaOf(buyer); used != 12*point {
		t.Fatalf("买家的每日额度同样按 3 倍：used %d", used)
	}
	if remaining, _ := lotOf(bought.Lot.ID); remaining != 14*point {
		t.Fatalf("买来的批次按原价扣 6 点：remaining %d", remaining)
	}
	if lots := chargeOf(result.Record, aigateway.SourcePack).Lots; len(lots) != 1 || lots[0].Price != 0 || lots[0].Micro != 6*point {
		t.Fatalf("买来的批次不应记加价：%+v", lots)
	}

	// ── 7. 溢出：暂扣按 1 张（5 点）估算，实际 2 张，多出的 5 点从每日额度补，同样按 3 倍 ──
	saveSettings(func(s *aigateway.Settings) { s.FreeDaily = dec("30") })
	overflowUser, _, overflowPrincipal := newUser("free-quota-overflow", "0")
	result, err = image(overflowPrincipal, "images/generations", 1)
	if err != nil {
		t.Fatalf("生图失败：%v", err)
	}
	if result.Record.ChargedMicro != 10*point || result.Record.ShortfallMicro != 0 {
		t.Fatalf("溢出应全部补上：%+v", result.Record)
	}
	if used, reserved := quotaOf(overflowUser); used != 30*point || reserved != 0 {
		t.Fatalf("10 点价格应用掉 30 点每日额度：used %d reserved %d", used, reserved)
	}
	if charge := chargeOf(result.Record, aigateway.SourceFreeDaily); charge.Micro != 10*point || charge.Quota != 30*point {
		t.Fatalf("暂扣与溢出应合并成一条每日额度扣费：%+v", charge)
	}

	// ── 8. 我的调用记录：对话与生图都列出（不论从哪个来源付款），可按种类筛选，记录带种类 ──
	listMine := func(kind string) []aigateway.Request {
		t.Helper()
		page, err := gw.ListMyRequests(ctx, session, aigateway.RequestQuery{Kind: kind, Page: 1, Limit: 50})
		if err != nil {
			t.Fatalf("查调用记录失败：%v", err)
		}
		return page.Items
	}
	all := listMine("")
	images, chats := listMine(aigateway.KindImage), listMine(aigateway.KindChat)
	// 生图两条：第 2 步成功后退款的一条、第 4 步上游失败的一条（第 1 步暂扣被拒，不留记录）。
	if len(images)+len(chats) != len(all) || len(chats) != 1 || len(images) != 2 {
		summary := make([]string, 0, len(all))
		for _, item := range all {
			summary = append(summary, item.Endpoint+"/"+item.Status)
		}
		t.Fatalf("全部 %d 条应等于生图 %d 条加对话 %d 条：%v", len(all), len(images), len(chats), summary)
	}
	for _, item := range images {
		if item.Kind != aigateway.KindImage || !strings.HasPrefix(item.Endpoint, "images.") {
			t.Fatalf("生图筛选混进了别的记录：%s %s", item.Kind, item.Endpoint)
		}
	}
	if chats[0].Kind != aigateway.KindChat {
		t.Fatalf("对话记录的种类应为 chat：%s", chats[0].Kind)
	}
	if none := listMine("painting"); len(none) != 0 {
		t.Fatalf("不认识的种类不应查到记录：%d", len(none))
	}
}
