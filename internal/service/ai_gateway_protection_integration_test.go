package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	aidomain "aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	authdomain "aegis/internal/domain/auth"
	pgrepo "aegis/internal/repository/postgres"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func TestAIGatewayWelcomeLimitsIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	gw := NewAIGatewayService(zap.NewNop(), pg, nil, nil)
	const appID int64 = 31180
	if _, err := pool.Exec(ctx, `INSERT INTO apps(id,name) VALUES(31180,'welcome')`); err != nil {
		t.Fatal(err)
	}
	s := aigateway.DefaultSettings()
	s.Enabled = true
	s.Welcome.Enabled = true
	s.Welcome.Amount = decimal.NewFromInt(5)
	s.Welcome.IPDailyLimit = 1
	s.Welcome.AppDailyLimit = 2
	s.Welcome.RequireOAuth = true
	save := func() {
		t.Helper()
		if _, err := gw.SaveSettings(ctx, appID, s, "test"); err != nil {
			t.Fatal(err)
		}
	}
	save()
	session := func(i int) *authdomain.Session {
		return &authdomain.Session{AppID: appID, UserID: insertTestUser(t, ctx, pool, appID, fmt.Sprint("welcome", i), "0"), DeviceID: fmt.Sprint("device", i), IP: "192.0.2.10"}
	}
	alice := session(1)
	rejected := func(user *authdomain.Session) {
		t.Helper()
		overview, err := gw.Overview(ctx, user)
		if err != nil || overview.Welcome.Claimable || overview.Welcome.Reason == "" {
			t.Fatalf("总览应说明限制 %+v %v", overview, err)
		}
		if _, err := gw.ClaimWelcome(ctx, user); errCode(err) != 40244 {
			t.Fatalf("应拒绝领取 %v", err)
		}
	}
	rejected(alice)
	if _, err := pool.Exec(ctx, `INSERT INTO oauth_bindings(appid,user_id,provider,provider_user_id) VALUES($1,$2,'github','alice')`, appID, alice.UserID); err != nil {
		t.Fatal(err)
	}
	s.Welcome.MinAccountHours = 24
	save()
	rejected(alice)
	if _, err := pool.Exec(ctx, `UPDATE users SET created_at=now()-interval '25 hours' WHERE id=$1`, alice.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.ClaimWelcome(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.ClaimWelcome(ctx, alice); errCode(err) != 40240 {
		t.Fatalf("重复领取 %v", err)
	}
	s.Welcome.RequireOAuth = false
	s.Welcome.MinAccountHours = 0
	save()
	bob := session(2)
	bob.IP = "::ffff:192.0.2.10"
	rejected(bob)
	bob.IP = "192.0.2.11"
	bob.DeviceID = alice.DeviceID
	rejected(bob)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 3; i <= 14; i++ {
		u := session(i)
		u.IP = fmt.Sprintf("198.51.100.%d", i)
		wg.Go(func() {
			if _, err := gw.ClaimWelcome(ctx, u); err == nil {
				winners.Add(1)
			} else if errCode(err) != 40244 {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("剩余一个名额，成功领取 %d 次", winners.Load())
	}
	stats, err := gw.Stats(ctx, appID, 7, "")
	if err != nil || stats.WelcomeClaims != 2 {
		t.Fatalf("统计 %+v %v", stats, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_gateway_accounts SET welcome_claimed_at=now()-interval '25 hours' WHERE appid=$1`, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.ClaimWelcome(ctx, bob); err != nil {
		t.Fatalf("次日应能领取 %v", err)
	}
}

func TestAIGatewayDisconnectProtectionIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	ai := NewAIProviderService(zap.NewNop(), pg, "local")
	gw := NewAIGatewayService(zap.NewNop(), pg, nil, ai)
	const appID int64 = 31181
	if _, err := pool.Exec(ctx, `INSERT INTO apps(id,name) VALUES(31181,'disconnect')`); err != nil {
		t.Fatal(err)
	}
	arrived := make(chan struct{}, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer upstream.Close()
	if _, err := ai.Save(ctx, aidomain.ConfigMutation{AppID: appID, Name: ptrTo("local"), Provider: ptrTo(aidomain.ProviderCustomOpenAI),
		Settings: map[string]string{aidomain.KeyBaseURL: upstream.URL + "/v1", aidomain.KeyMaxConcurrent: "1"}, Secrets: map[string]string{aidomain.KeyAPIKey: "local"}}); err != nil {
		t.Fatal(err)
	}
	s := aigateway.DefaultSettings()
	s.Enabled = true
	s.Sources = []string{aigateway.SourceFreeDaily}
	s.FreeDaily = decimal.NewFromInt(10)
	s.DisconnectGuard.Threshold = 2
	if _, err := gw.SaveSettings(ctx, appID, s, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.CreateModel(ctx, appID, aigateway.ModelInput{Model: "chat", Kind: aigateway.KindChat, InputPrice: decimal.NewFromInt(1000), OutputPrice: decimal.NewFromInt(1000)}); err != nil {
		t.Fatal(err)
	}
	userID := insertTestUser(t, ctx, pool, appID, "disconnected", "0")
	session := &authdomain.Session{AppID: appID, UserID: userID}
	created, err := gw.CreateKey(ctx, session, aigateway.KeyInput{Name: ptrTo("test")})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := gw.Authenticate(ctx, created.Secret, "192.0.2.99", "test")
	if err != nil {
		t.Fatal(err)
	}
	input := AIGatewayChatInput{Endpoint: aigateway.EndpointChat, Request: aidomain.ChatRequest{Model: "chat", MaxTokens: 10, Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, "hello")}}}
	for i := range 2 {
		run, cancel := context.WithCancel(ctx)
		input.Stream = i == 0
		var no string
		input.OnReserved = func(n string) { no = n }
		finished := make(chan error, 1)
		go func() {
			_, err := gw.RelayChat(run, principal, input, func(aidomain.StreamEvent) error { return nil })
			finished <- err
		}()
		select {
		case <-arrived:
			cancel()
		case err := <-finished:
			cancel()
			t.Fatalf("上游收到请求前结束 %v", err)
		case <-time.After(10 * time.Second):
			cancel()
			t.Fatal("等待上游超时")
		}
		if err := <-finished; err == nil {
			t.Fatal("预期连接中断")
		}
		record, err := gw.GetRequest(ctx, appID, no)
		if err != nil || record.Status != aigateway.StatusFailed || record.ErrorCode != "client_closed" || record.Charged.Sign() != 0 || (record.CooldownUntil != nil) != (i == 1) {
			t.Fatalf("中断结算 %+v %v", record, err)
		}
		if _, err := pg.ReleaseAIGatewayRequest(ctx, aigateway.ReleaseInput{RequestNo: no, ErrorCode: "client_closed"}); err != nil {
			t.Fatal(err)
		}
		own, err := gw.GetMyRequest(ctx, session, no)
		if err != nil || own.Billing.DisconnectGuard != nil || own.CooldownUntil != nil {
			t.Fatalf("用户记录包含保护配置 %+v %v", own, err)
		}
	}
	if _, err := gw.RelayChat(ctx, principal, input, nil); errCode(err) != 40245 {
		t.Fatalf("达到阈值应暂停调用 %v", err)
	}
	stats, err := gw.Stats(ctx, appID, 7, "")
	if err != nil || stats.CoolingUsers != 1 || stats.Disconnects != 2 || stats.ReservedNow != 0 || stats.Requests != 2 {
		t.Fatalf("中断统计 %+v %v", stats, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_gateway_accounts SET cooldown_until=now()-interval '1 second' WHERE user_id=$1`, userID); err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	input.OnReserved = func(string) { cancel() }
	_, err = gw.RelayChat(run, principal, input, nil)
	cancel()
	if err == nil || errCode(err) == 40245 {
		t.Fatalf("冷却期结束后应通过检查 %v", err)
	}
	stats, err = gw.Stats(ctx, appID, 7, "")
	if err != nil || stats.CoolingUsers != 0 || stats.Disconnects != 2 || stats.Requests != 3 {
		t.Fatalf("请求发出前取消 %+v %v", stats, err)
	}
}
