package service

import "testing"

func TestParseLifetimeLookupKey(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want lifetimeLookupKey
		ok   bool
	}{
		{name: "九位号码", raw: "123456789", want: lifetimeLookupKey{Number: 123456789}, ok: true},
		{name: "五位靓号", raw: "88888", want: lifetimeLookupKey{Number: 88888}, ok: true},
		{name: "前后空白", raw: "  10001 ", want: lifetimeLookupKey{Number: 10001}, ok: true},
		{name: "对外 ID 下界", raw: "1000000000000000", want: lifetimeLookupKey{PublicID: 1_000_000_000_000_000}, ok: true},
		{name: "对外 ID 上界", raw: "9007199254740991", want: lifetimeLookupKey{PublicID: 1<<53 - 1}, ok: true},
		{name: "超出对外 ID 号段", raw: "9007199254740992", ok: false},
		{name: "号段下界减一仍按号码", raw: "999999999999999", want: lifetimeLookupKey{Number: 999_999_999_999_999}, ok: true},
		{name: "空串", raw: "", ok: false},
		{name: "零", raw: "0", ok: false},
		{name: "负数", raw: "-5", ok: false},
		{name: "含字母", raw: "12ab", ok: false},
		{name: "小数", raw: "1.5", ok: false},
		{name: "邮箱", raw: "Alice@Example.com", want: lifetimeLookupKey{Email: "Alice@Example.com"}, ok: true},
		{name: "邮箱前后空白", raw: " bob@example.com ", want: lifetimeLookupKey{Email: "bob@example.com"}, ok: true},
		{name: "带显示名的邮箱", raw: "Bob <bob@example.com>", ok: false},
		{name: "缺域名", raw: "bob@", ok: false},
		{name: "只有 @", raw: "@", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseLifetimeLookupKey(tc.raw)
			if ok != tc.ok {
				t.Fatalf("ok = %v，期望 %v", ok, tc.ok)
			}
			if ok && got != tc.want {
				t.Fatalf("得到 %+v，期望 %+v", got, tc.want)
			}
		})
	}
}
