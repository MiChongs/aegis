package service

import (
	"context"
	"fmt"
	"testing"
)

// 223.104.196.131 是中国移动的出口（运营商级 NAT）：同一出口上一台设备撞库被锁，不连累同出口的其他设备；
// 普通地址与没带设备码的请求仍按地址计
func TestLoginGuardSharedEgressByDevice(t *testing.T) {
	svc, _ := newLoginGuardForTest(t)
	ctx := context.Background()
	const appID = int64(10000)
	const egress = "223.104.196.131"

	if k := LoginGuardIPKey(egress, "a1b2c3d4e5f60718"); k != egress+"#d:a1b2c3d4e5f60718" {
		t.Fatalf("共享出口主体 = %q", k)
	}
	if k := LoginGuardIPKey(egress, ""); k != egress {
		t.Fatalf("无设备码主体 = %q", k)
	}
	if k := LoginGuardIPKey("203.0.113.7", "a1b2c3d4e5f60718"); k != "203.0.113.7" {
		t.Fatalf("普通地址主体 = %q", k)
	}

	attacker := LoginGuardIPKey(egress, "a1b2c3d4e5f60718")
	for i := 0; i < 5; i++ { // IP 阈值 5
		svc.RegisterFailure(ctx, appID, fmt.Sprintf("victim-%d", i), attacker)
	}
	if err := svc.Check(ctx, appID, "someone", attacker); err == nil {
		t.Fatal("撞库的设备应被锁")
	}
	if err := svc.Check(ctx, appID, "neighbor", LoginGuardIPKey(egress, "f0e1d2c3b4a59687")); err != nil {
		t.Fatalf("同一出口的其他设备不应被锁：%v", err)
	}
	if err := svc.Check(ctx, appID, "neighbor", egress); err != nil {
		t.Fatalf("同一出口没带设备码的请求不应被锁：%v", err)
	}
	// 解除时带上设备码才能清到按设备记的锁
	svc.ResetIP(ctx, appID, egress, "a1b2c3d4e5f60718")
	if err := svc.Check(ctx, appID, "someone", attacker); err != nil {
		t.Fatalf("解除后应放行：%v", err)
	}
	if got := loginGuardIPOf(attacker); got != egress {
		t.Fatalf("取回地址 = %q", got)
	}
}
