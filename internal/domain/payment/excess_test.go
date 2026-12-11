package payment

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestOverpaidExcess(t *testing.T) {
	d := decimal.RequireFromString
	ptr := func(s string) *decimal.Decimal { v := d(s); return &v }
	cases := []struct {
		amount string
		paid   *decimal.Decimal
		want   string
	}{
		{"1", ptr("5"), "4"},
		{"5.1", ptr("5.10"), "0"},
		{"49.9", ptr("50"), "0.1"},
		{"10.2", ptr("11"), "0.8"},
		{"3", ptr("2"), "0"},
		{"1", nil, "0"},
		{"0.995", ptr("1.004"), "0"},
	}
	for _, c := range cases {
		got := OverpaidExcess(d(c.amount), c.paid)
		if !got.Equal(d(c.want)) {
			t.Fatalf("OverpaidExcess(%s, %v) = %s, want %s", c.amount, c.paid, got, c.want)
		}
	}
}
