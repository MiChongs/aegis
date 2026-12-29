package service

import (
	"context"
	"sync"
	"testing"

	aidomain "aegis/internal/domain/ai"
	pgrepo "aegis/internal/repository/postgres"
	"go.uber.org/zap"
)

func TestAIChannelLimitSettings(t *testing.T) {
	for _, tc := range []struct {
		rpm, concurrent string
		valid           bool
	}{
		{"", "0", true}, {"1000000", "10000", true}, {"1000001", "1", false}, {"1", "10001", false}, {"1.2", "0", false}, {"-1", "", false}, {"", "x", false},
	} {
		err := validateAIChannelLimits(aidomain.Config{Settings: map[string]string{aidomain.KeyRPM: tc.rpm, aidomain.KeyMaxConcurrent: tc.concurrent}})
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestAIProviderLimitsIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	ai := NewAIProviderService(zap.NewNop(), pg, "channel-limit-test")
	upstream := newFakeAIUpstream(t)
	if _, err := pool.Exec(ctx, `INSERT INTO apps(id,name) VALUES(31170,'first'),(31171,'second')`); err != nil {
		t.Fatal(err)
	}
	save := func(name string, priority int) *aidomain.Config {
		config, err := ai.Save(ctx, aidomain.ConfigMutation{Name: &name, Provider: ptrTo(aidomain.ProviderCustomOpenAI), Priority: &priority, Shared: ptrTo(true),
			Settings: map[string]string{aidomain.KeyBaseURL: upstream.server.URL + "/v1", aidomain.KeyRPM: "1", aidomain.KeyMaxConcurrent: "1"},
			Secrets:  map[string]string{aidomain.KeyAPIKey: "local"}})
		if err != nil {
			t.Fatal(err)
		}
		return config
	}
	first, second := save("first", 0), save("second", 1)
	args := aiChatArgs{AppID: 31170, Request: aidomain.ChatRequest{Model: "up-ok", Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, "Hello")}}}
	if _, channel, err := ai.Chat(ctx, args); err != nil || channel.Config.ID != first.ID {
		t.Fatalf("首选通道 %v %v", channel, err)
	}
	pass := aiPassthroughRequest{Path: "images/generations", Model: "img", ContentType: "application/json", Body: []byte("{}")}
	res, err := ai.Passthrough(ctx, 31171, 0, pass)
	if err != nil || res.Channel.Config.ID != second.ID {
		t.Fatalf("共享限额后切换通道 %v %v", res, err)
	}
	if _, _, err := ai.Chat(ctx, args); errCode(err) != aiChannelBusy {
		t.Fatalf("全部通道已满 %v", err)
	}
	if _, err := ai.Passthrough(ctx, 31170, first.ID, pass); errCode(err) != aiChannelBusy {
		t.Fatalf("指定通道 %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_provider_leases SET started_at=now()-interval '61 seconds'`); err != nil {
		t.Fatal(err)
	}
	args.ConfigID = first.ID
	if _, _, err := ai.ChatStream(ctx, args, func(aidomain.StreamEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var active int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_provider_leases WHERE active_until IS NOT NULL`).Scan(&active); err != nil || active != 0 {
		t.Fatalf("结束后应释放并发名额 %d %v", active, err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := pg.AcquireAIProviderLease(ctx, first.ID, 0, 2); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_provider_leases WHERE active_until>now()`).Scan(&active); err != nil || active != 2 {
		t.Fatalf("并发名额 %d %v", active, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_provider_leases SET active_until=now()-interval '1 second' WHERE active_until IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	id, err := pg.AcquireAIProviderLease(context.Background(), first.ID, 0, 1)
	if err != nil || id == 0 {
		t.Fatalf("回收过期名额 %d %v", id, err)
	}
	if err := pg.RenewAIProviderLease(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := pg.ReleaseAIProviderLease(ctx, id, false); err != nil {
		t.Fatal(err)
	}
}
