package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	aidomain "aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	authdomain "aegis/internal/domain/auth"
	pgrepo "aegis/internal/repository/postgres"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func TestAIGatewayCacheIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	ai := NewAIProviderService(zap.NewNop(), pg, "local")
	gw := NewAIGatewayService(zap.NewNop(), pg, nil, ai)
	const appID int64 = 31190
	if _, err := pool.Exec(ctx, `INSERT INTO apps(id,name) VALUES(31190,'cache')`); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"c","object":"chat.completion","model":"chat","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":10,"total_tokens":1010,"prompt_cache_hit_tokens":600,"prompt_tokens_details":{"cached_tokens":600,"cache_write_tokens":100}}}`)
	}))
	defer upstream.Close()
	if _, err := ai.Save(ctx, aidomain.ConfigMutation{AppID: appID, Name: ptrTo("local"), Provider: ptrTo(aidomain.ProviderCustomOpenAI),
		Settings: map[string]string{aidomain.KeyBaseURL: upstream.URL + "/v1"}, Secrets: map[string]string{aidomain.KeyAPIKey: "local"}}); err != nil {
		t.Fatal(err)
	}
	n := decimal.NewFromInt
	s := aigateway.DefaultSettings()
	s.Enabled = true
	s.Sources = []string{aigateway.SourceFreeDaily}
	s.FreeDaily = n(100)
	if _, err := gw.SaveSettings(ctx, appID, s, "test"); err != nil {
		t.Fatal(err)
	}
	prices := aigateway.ModelInput{Model: "chat", Kind: aigateway.KindChat, InputPrice: n(2000), CacheReadPrice: ptrTo(n(200)), CacheWritePrice: ptrTo(n(2500)), OutputPrice: n(4000)}
	model, err := gw.CreateModel(ctx, appID, prices)
	if err != nil {
		t.Fatal(err)
	}
	userID := insertTestUser(t, ctx, pool, appID, "cache", "0")
	session := &authdomain.Session{AppID: appID, UserID: userID}
	created, err := gw.CreateKey(ctx, session, aigateway.KeyInput{Name: ptrTo("cache")})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := gw.Authenticate(ctx, created.Secret, "192.0.2.99", "test")
	if err != nil {
		t.Fatal(err)
	}
	call := func(expected string, edit func(string)) *aigateway.Request {
		t.Helper()
		result, err := gw.RelayChat(ctx, principal, AIGatewayChatInput{Endpoint: aigateway.EndpointChat, OnReserved: edit,
			Request: aidomain.ChatRequest{Model: "chat", MaxTokens: 125, Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, strings.Repeat("a", 3000))}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		record, err := gw.GetRequest(ctx, appID, result.Record.RequestNo)
		if err != nil || record.Charged.String() != expected || record.CostMicro != record.ChargedMicro || record.InputTokens != 1000 || record.CacheReadTokens != 600 || record.CacheWriteTokens != 100 || record.UsageEstimated {
			t.Fatalf("预计扣款 %s，实际 %+v %v", expected, record, err)
		}
		return record
	}
	first := call("1.01", func(string) {
		prices.CacheReadPrice = ptrTo(n(0))
		prices.CacheWritePrice = nil
		updated, err := gw.UpdateModel(ctx, appID, model.ID, prices)
		if err != nil || updated.CacheReadPrice == nil || !updated.CacheReadPrice.IsZero() || updated.CacheWritePrice != nil {
			t.Fatalf("更新单价 %+v %v", updated, err)
		}
	})
	costs := first.InputCosts
	if costs.Ordinary.String() != "0.6" || costs.Read.String() != "0.12" || costs.Write.String() != "0.25" {
		t.Fatal(costs)
	}
	stats, err := gw.Stats(ctx, appID, 7, "")
	if err != nil || stats.CacheReadTokens != 600 || stats.CacheWriteTokens != 100 || !stats.InputCosts.Ordinary.Equal(costs.Ordinary) || !stats.InputCosts.Read.Equal(costs.Read) || !stats.InputCosts.Write.Equal(costs.Write) {
		t.Fatalf("统计 %+v %v", stats, err)
	}
	usage, err := gw.MyUsage(ctx, session, "7d", nil, "")
	if err != nil || usage.Totals.CacheReadTokens != 600 || usage.Totals.CacheWriteTokens != 100 {
		t.Fatalf("个人用量 %+v %v", usage, err)
	}
	if _, err := gw.RefundRequest(ctx, aigateway.RefundInput{AppID: appID, RequestNo: first.RequestNo, Operator: "test", Reason: "缓存计价"}); err != nil {
		t.Fatal(err)
	}
	call("0.84", nil)
	prices.CacheReadPrice = nil
	if _, err := gw.UpdateModel(ctx, appID, model.ID, prices); err != nil {
		t.Fatal(err)
	}
	call("2.04", nil)
	usage, err = gw.MyUsage(ctx, session, "7d", nil, "")
	if err != nil || usage.Totals.Charged.String() != "2.88" || usage.Totals.Refund.String() != "1.01" {
		t.Fatalf("退款后的用量 %+v %v", usage, err)
	}
}
