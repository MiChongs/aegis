package service

import (
	"testing"
	"time"

	"aegis/internal/config"
	devicedomain "aegis/internal/domain/device"
	"aegis/internal/event"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"

	miniredis "github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

// 刷新令牌的重放宽限与会话错误码：真实 Postgres + miniredis。
//
// AEGIS_TEST_PG_DSN=postgres://… go test ./internal/service -run TestRefreshReuseGraceIntegration
func TestRefreshReuseGraceIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	const appID = int64(34200)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'refresh-grace-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	log := zap.NewNop()
	pg := pgrepo.New(pool)
	sessions := redisrepo.NewSessionRepository(rdb, "t")
	apps := NewAppService(log, pg, sessions)
	newAuth := func(grace time.Duration) *AuthService {
		cfg := config.Config{}
		cfg.JWT.Secret = "refresh-grace-test-secret-refresh-grace-test-secret"
		cfg.JWT.Issuer = "aegis-test"
		cfg.JWT.TTL = time.Hour
		cfg.JWT.RefreshTTL = 24 * time.Hour
		cfg.JWT.RefreshReuseGrace = grace
		return NewAuthService(cfg, log, pg, sessions, event.NewPublisher(&captureJetStream{published: map[string][][]byte{}}), apps, nil)
	}
	auth := newAuth(time.Minute)
	strict := newAuth(0)

	hash, _ := bcrypt.GenerateFromPassword([]byte("Passw0rd!"), bcrypt.MinCost)
	if _, err := pg.CreateUser(ctx, appID, "carol", string(hash)); err != nil {
		t.Fatal(err)
	}
	signIn := func(deviceID string) (access, refresh string) {
		t.Helper()
		lctx := devicedomain.WithClient(ctx, devicedomain.Client{Model: "M", Platform: "android"})
		result, err := auth.PasswordLogin(lctx, appID, "carol", "Passw0rd!", deviceID, "手机", "10.0.0.1", "ua-phone")
		if err != nil {
			t.Fatal(err)
		}
		return result.AccessToken, result.RefreshToken
	}
	refresh := func(svc *AuthService, token, deviceID string) (string, string, error) {
		result, err := svc.Refresh(ctx, token, deviceID, "10.0.0.1", "ua-phone")
		if err != nil {
			return "", "", err
		}
		return result.AccessToken, result.RefreshToken, nil
	}

	// ── 响应丢失：宽限期内带着旧刷新令牌再来一次，换发成功且登录链不吊销 ──
	_, r0 := signIn("dev-a")
	_, r1, err := refresh(auth, r0, "dev-a")
	if err != nil {
		t.Fatalf("第一次刷新应成功：%v", err)
	}
	a2, r2, err := refresh(auth, r0, "dev-a")
	if err != nil {
		t.Fatalf("宽限期内重放旧刷新令牌应换发成功：%v", err)
	}
	if r2 == r1 || r2 == r0 {
		t.Fatal("重放应拿到一份新的刷新令牌")
	}
	if _, err := auth.ValidateAccessToken(ctx, a2); err != nil {
		t.Fatalf("重放换来的访问令牌应可用：%v", err)
	}
	// 第一次换发的那份没被吊销：客户端若其实收到了它，也能接着用
	if _, _, err := refresh(auth, r1, "dev-a"); err != nil {
		t.Fatalf("第一次换发的刷新令牌应仍可用：%v", err)
	}
	if _, _, err := refresh(auth, r2, "dev-a"); err != nil {
		t.Fatalf("重放换来的刷新令牌应可用：%v", err)
	}

	// ── 换了设备：不算重放，按盗用处理 ──
	_, r0 = signIn("dev-b")
	if _, _, err := refresh(auth, r0, "dev-b"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := refresh(auth, r0, "dev-other"); errCode(err) != ErrCodeSessionRevoked {
		t.Fatalf("换设备重放应返回 %d，实际 %v", ErrCodeSessionRevoked, err)
	}

	// ── 超出宽限期：吊销整条登录链，连同刚换发的那份 ──
	_, r0 = signIn("dev-c")
	a1, r1, err := refresh(strict, r0, "dev-c")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = refresh(strict, r0, "dev-c")
	if errCode(err) != ErrCodeSessionRevoked {
		t.Fatalf("超出宽限期的重放应返回 %d，实际 %v", ErrCodeSessionRevoked, err)
	}
	if err.Error() != MsgSessionEnded {
		t.Fatalf("对外文案应为「%s」，实际 %q", MsgSessionEnded, err.Error())
	}
	if _, _, err := refresh(strict, r1, "dev-c"); errCode(err) != ErrCodeSessionRevoked {
		t.Fatalf("登录链吊销后新换发的刷新令牌也应失效，实际 %v", err)
	}
	_, err = strict.ValidateAccessToken(ctx, a1)
	if failure := AccessTokenFailure(err); failure.Code != ErrCodeSignInRequired || failure.Message != MsgSessionEnded {
		t.Fatalf("吊销后的访问令牌应答复 40100「%s」，实际 %+v", MsgSessionEnded, failure)
	}

	// ── 认不出的刷新令牌：40102，文案不含技术名词 ──
	_, _, err = refresh(auth, "v4.local.not-a-real-token", "dev-a")
	if errCode(err) != ErrCodeSessionInvalid || err.Error() != MsgSessionEnded {
		t.Fatalf("伪造的刷新令牌应返回 %d「%s」，实际 %v", ErrCodeSessionInvalid, MsgSessionEnded, err)
	}

	// ── 服务端已没有这份登录记录：40105 ──
	_, r0 = signIn("dev-d")
	mr.FlushAll()
	_, _, err = refresh(auth, r0, "dev-d")
	if errCode(err) != ErrCodeSessionExpired || err.Error() != MsgSessionExpired {
		t.Fatalf("登录记录不在时应返回 %d「%s」，实际 %v", ErrCodeSessionExpired, MsgSessionExpired, err)
	}
}
