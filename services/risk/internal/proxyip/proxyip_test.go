package proxyip

import "testing"

func TestContains(t *testing.T) {
	s := Parse("10.0.0.0/8,95.82.8.0/23,104.168.4.167/32, 8.221.123.21 ,2606:4700::/32,garbage")
	cases := map[string]bool{
		"10.0.1.9": true, "95.82.9.4": true, "95.82.8.0": true, "95.82.10.1": false, "104.168.4.167": true,
		"8.221.123.21": true, "8.221.123.22": false, "2606:4700::6810:62d7": true, "::ffff:95.82.9.1": true,
		"120.231.114.206": false, "not-an-ip": true,
	}
	for ip, want := range cases {
		if got := s.Contains(ip); got != want {
			t.Errorf("%s: got %v want %v", ip, got, want)
		}
	}
	if s.Len() != 5 {
		t.Fatalf("len %d", s.Len())
	}
}

func TestIsHostingAndShared(t *testing.T) {
	cases := []struct {
		ip              string
		hosting, shared bool
	}{
		{"47.100.87.160", true, false},             // 阿里云
		{"106.75.0.1", true, false},                // 北京电信 IDC
		{"223.104.196.131", false, true},           // 移动手机出口
		{"240e:3b7:3272:d8d0::/64", false, false}, // 关系图里 IPv6 线路的键
		{"not-an-ip", false, false},
	}
	for _, c := range cases {
		if got := IsHosting(c.ip); got != c.hosting {
			t.Errorf("IsHosting(%s) = %v，应为 %v", c.ip, got, c.hosting)
		}
		if got := IsShared(c.ip, 0); got != c.shared {
			t.Errorf("IsShared(%s) = %v，应为 %v", c.ip, got, c.shared)
		}
	}
	if !IsShared("203.0.113.7", SharedUsers) {
		t.Fatal("用户数达到门槛的地址是共享出口")
	}
}
