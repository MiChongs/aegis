package aigateway

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestFreeQuotaUnitsAndCapacity(t *testing.T) {
	three := dec("3")
	if got := FreeQuotaUnits(50_000_000, three); got != 150_000_000 {
		t.Fatalf("50 点价格按 3 倍应移走 150 点，得到 %d", got)
	}
	if got := FreeQuotaCapacity(100_000_000, three); got != 33_333_333 {
		t.Fatalf("100 点免费额度按 3 倍最多付 33.333333 点，得到 %d", got)
	}
	if got := FreeQuotaUnits(7, dec("1")); got != 7 {
		t.Fatalf("倍率 1 不折算，得到 %d", got)
	}
	if got := FreeQuotaCapacity(7, decimal.Zero); got != 7 {
		t.Fatalf("倍率 0（旧快照）按 1 算，得到 %d", got)
	}
	if got := FreeQuotaUnits(1, dec("1.25")); got != 2 {
		t.Fatalf("1 微点按 1.25 倍向上取整为 2，得到 %d", got)
	}
}

// 暂扣按能力取、结算按单调换算：任何剩余与倍率下都不会移走超过剩余的额度。
func TestFreeQuotaNeverOverdraws(t *testing.T) {
	multipliers := []decimal.Decimal{dec("1.01"), dec("1.5"), dec("2"), dec("2.37"), dec("3"), dec("7.77"), dec("100")}
	remainders := []int64{1, 2, 3, 99, 100, 101, 999_999, 1_000_000, 33_333_334, 123_456_789}
	for _, m := range multipliers {
		for _, units := range remainders {
			capacity := FreeQuotaCapacity(units, m)
			if moved := FreeQuotaUnits(capacity, m); moved > units {
				t.Fatalf("倍率 %s 剩余 %d：能力 %d 要移走 %d，超过剩余", m, units, capacity, moved)
			}
			if capacity+1 <= units && FreeQuotaUnits(capacity+1, m) <= units {
				t.Fatalf("倍率 %s 剩余 %d：能力 %d 不是最大值", m, units, capacity)
			}
			for used := int64(0); used <= capacity && used < 50; used++ {
				if FreeQuotaUnits(used, m) > FreeQuotaUnits(capacity, m) {
					t.Fatalf("倍率 %s：换算不单调（%d > %d）", m, used, capacity)
				}
			}
		}
	}
}

func TestLotTake(t *testing.T) {
	paid, units := LotTake(100_000_000, 50_000_000, dec("3"))
	if paid != 33_333_333 || units != 99_999_999 {
		t.Fatalf("100 点赠送批次付 50 点价格：应付 33.333333、移走 99.999999，得到 %d / %d", paid, units)
	}
	paid, units = LotTake(100_000_000, 20_000_000, dec("3"))
	if paid != 20_000_000 || units != 60_000_000 {
		t.Fatalf("够付时付满：得到 %d / %d", paid, units)
	}
	paid, units = LotTake(100_000_000, 20_000_000, dec("1"))
	if paid != 20_000_000 || units != 20_000_000 {
		t.Fatalf("买来的批次不折算：得到 %d / %d", paid, units)
	}
}

func TestFreeQuotaMultiplierScope(t *testing.T) {
	s := DefaultSettings()
	if m := s.FreeQuotaMultiplier("gpt-image-2", KindImage); !m.Equal(dec("1")) {
		t.Fatalf("默认不加价，得到 %s", m)
	}
	s.FreeQuota = FreeQuotaPricing{Enabled: true, Multiplier: dec("3"), Kinds: []string{KindImage}}
	if m := s.FreeQuotaMultiplier("gpt-image-2", KindImage); !m.Equal(dec("3")) {
		t.Fatalf("生图应按 3 倍，得到 %s", m)
	}
	if m := s.FreeQuotaMultiplier("deepseek", KindChat); !m.Equal(dec("1")) {
		t.Fatalf("对话不在范围内，得到 %s", m)
	}
	s.FreeQuota.Models = []string{"seedream-5.5"}
	if m := s.FreeQuotaMultiplier("gpt-image-2", KindImage); !m.Equal(dec("1")) {
		t.Fatalf("模型与种类同时满足才加价，得到 %s", m)
	}
	s.FreeQuota.Enabled = false
	if m := s.FreeQuotaMultiplier("seedream-5.5", KindImage); !m.Equal(dec("1")) {
		t.Fatalf("关闭后不加价，得到 %s", m)
	}
}

func TestNormalizeFreeQuota(t *testing.T) {
	base := DefaultSettings()
	base.FreeQuota = FreeQuotaPricing{Enabled: true, Multiplier: dec("3"), Kinds: []string{" image ", "image"}}
	out, err := NormalizeSettings(base)
	if err != nil {
		t.Fatalf("合法设置被拒：%v", err)
	}
	if len(out.FreeQuota.Kinds) != 1 || out.FreeQuota.Kinds[0] != KindImage {
		t.Fatalf("种类应去空白去重：%v", out.FreeQuota.Kinds)
	}
	for _, bad := range []FreeQuotaPricing{
		{Enabled: true, Multiplier: dec("0.5")},
		{Enabled: true, Multiplier: dec("101")},
		{Enabled: true, Multiplier: dec("2.345")},
		{Enabled: true, Multiplier: dec("3"), Kinds: []string{"painting"}},
	} {
		s := DefaultSettings()
		s.FreeQuota = bad
		if _, err := NormalizeSettings(s); err == nil {
			t.Fatalf("应拒绝 %+v", bad)
		}
	}
	empty := DefaultSettings()
	empty.FreeQuota = FreeQuotaPricing{}
	out, err = NormalizeSettings(empty)
	if err != nil || !out.FreeQuota.Multiplier.Equal(dec("1")) {
		t.Fatalf("旧设置没有这一项时倍率补为 1：%v %s", err, out.FreeQuota.Multiplier)
	}
}

func TestKindEndpoints(t *testing.T) {
	if got := KindEndpoints(KindImage); len(got) != 2 {
		t.Fatalf("生图应包含生成与改图两个接口：%v", got)
	}
	if KindEndpoints("painting") != nil {
		t.Fatal("不认识的种类应返回 nil")
	}
}

func TestIsFreeQuotaLot(t *testing.T) {
	for origin, want := range map[string]bool{LotWelcome: true, LotAdmin: true, LotGrant: true, LotPurchase: false, "": false} {
		if IsFreeQuotaLot(origin) != want {
			t.Fatalf("批次来源 %q 判定错误", origin)
		}
	}
}
