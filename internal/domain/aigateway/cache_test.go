package aigateway

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAICachePrice(t *testing.T) {
	n := decimal.NewFromInt
	read, write, zero := n(2), n(12), n(0)
	p := Price{InputPrice: n(10), CacheReadPrice: &read, CacheWritePrice: &write, OutputPrice: n(20)}
	m := Meters{InputTokens: 100, CacheReadTokens: 60, CacheWriteTokens: 10, OutputTokens: 5}
	if cost := CostMicro(p, m, decimal.RequireFromString("1.5")); cost != 960 {
		t.Fatal(cost)
	}
	if got := p.ReservationPrice().InputPrice; !got.Equal(write) {
		t.Fatal(got)
	}
	if got := p.Scaled(n(2)); got.CacheReadPrice.String() != "4" || got.CacheWritePrice.String() != "24" {
		t.Fatal(got)
	}
	p.CacheReadPrice = &zero
	p.CacheWritePrice = nil
	if cost := CostMicro(p, m, n(1)); cost != 500 {
		t.Fatal(cost)
	}
	p.CacheReadPrice = nil
	if cost := CostMicro(p, m, n(1)); cost != 1100 {
		t.Fatal(cost)
	}
	m.CacheReadTokens = 90
	m.CacheWriteTokens = 30
	if got := m.NormalizeTokens(); got.CacheWriteTokens != 10 || got.CacheReadTokens != 90 {
		t.Fatal(got)
	}
	p.InputPrice = decimal.RequireFromString("0.001")
	m.OutputTokens = 0
	if cost := CostMicro(p, m, n(1)); cost != 1 {
		t.Fatal(cost)
	}
	p.Free = true
	if cost := CostMicro(p, m, n(1)); cost != 0 {
		t.Fatal(cost)
	}
	negative := n(-1)
	if _, err := NormalizeModel(ModelInput{Model: "chat", Kind: KindChat, InputPrice: n(10), CacheWritePrice: &negative}); err == nil {
		t.Fatal("接受了负单价")
	}
}

func TestAICachePassthrough(t *testing.T) {
	m, estimated, err := MeterImages([]byte(`{"data":[{}],"usage":{"input_tokens":16,"input_tokens_details":{"cached_tokens":10,"cache_write_tokens":3}}}`), "", "")
	if err != nil || estimated || m.InputTokens != 16 || m.CacheReadTokens != 10 || m.CacheWriteTokens != 3 {
		t.Fatal(m, estimated, err)
	}
	m, estimated, err = MeterEmbeddings([]byte(`{"data":[{}],"usage":{"prompt_tokens":20,"prompt_cache_hit_tokens":12,"prompt_tokens_details":{"cached_tokens":12}}}`), Meters{})
	if err != nil || estimated || m.CacheReadTokens != 12 {
		t.Fatal(m, estimated, err)
	}
}
