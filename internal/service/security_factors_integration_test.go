package service

import (
	"context"
	"testing"
	"time"

	"aegis/internal/config"
	authdomain "aegis/internal/domain/auth"
	securitydomain "aegis/internal/domain/security"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

// 安全要素的用户自助与管理端解除：真实 Postgres（全部迁移）+ miniredis。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestSecurityFactorsIntegration
func TestSecurityFactorsIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	env := newFactorTestEnv(t, ctx, pool)

	// ── 没开两步验证：删除 Passkey 不需要额外凭据 ──
	plain := env.user(t, "plain", "Passw0rd!plain")
	plainSession := env.session(plain, "plain")
	plainKey := env.passkey(t, ctx, plain, "phone")
	if err := env.security.RemovePasskeyVerified(ctx, plainSession, credentialIDToString(plainKey.CredentialID), securitydomain.FactorProof{}); err != nil {
		t.Fatalf("没开两步验证时删除 Passkey 应直接成功：%v", err)
	}

	// ── 开了两步验证：删除 Passkey、解绑第三方登录都要动态码或恢复码 ──
	bob := env.user(t, "bob", "Passw0rd!bob")
	bobSession := env.session(bob, "bob")
	secret := env.enableTOTP(t, ctx, bobSession)
	bobKey := env.passkey(t, ctx, bob, "laptop")
	credential := credentialIDToString(bobKey.CredentialID)
	if err := env.security.RemovePasskeyVerified(ctx, bobSession, credential, securitydomain.FactorProof{}); errCode(err) != 40059 {
		t.Fatalf("缺动态码应回 40059，得到 %v", err)
	}
	if err := env.security.RemovePasskeyVerified(ctx, bobSession, credential, securitydomain.FactorProof{Code: "000000"}); errCode(err) != 40109 {
		t.Fatalf("错误的动态码应回 40109，得到 %v", err)
	}
	if err := env.security.RemovePasskeyVerified(ctx, bobSession, credential, securitydomain.FactorProof{Code: env.code(t, secret)}); err != nil {
		t.Fatalf("带正确动态码删除 Passkey 失败：%v", err)
	}
	env.binding(t, ctx, bob, "github", "gh-bob")
	if err := env.security.UnbindOAuthVerified(ctx, bobSession, "github", securitydomain.FactorProof{}); errCode(err) != 40059 {
		t.Fatalf("解绑第三方登录缺动态码应回 40059，得到 %v", err)
	}
	if err := env.security.UnbindOAuthVerified(ctx, bobSession, "github", securitydomain.FactorProof{Code: env.code(t, secret)}); err != nil {
		t.Fatalf("带动态码解绑第三方登录失败：%v", err)
	}

	// ── 重新绑定两步验证：要旧密钥的码，完成后旧密钥与旧恢复码失效 ──
	oldCodes, err := env.security.ListRecoveryCodes(ctx, bobSession)
	if err != nil || oldCodes.Remaining == 0 {
		t.Fatalf("启用两步验证后应已有恢复码：%+v / %v", oldCodes, err)
	}
	if _, err := env.security.BeginTOTPEnrollment(ctx, bobSession); errCode(err) != 40920 {
		t.Fatalf("已开启时普通绑定应回 40920，得到 %v", err)
	}
	if _, err := env.security.BeginTOTPReset(ctx, bobSession, securitydomain.FactorProof{}); errCode(err) != 40059 {
		t.Fatalf("重新绑定缺动态码应回 40059，得到 %v", err)
	}
	reset, err := env.security.BeginTOTPReset(ctx, bobSession, securitydomain.FactorProof{Code: env.code(t, secret)})
	if err != nil || !reset.Replace || reset.Secret == secret {
		t.Fatalf("发起重新绑定结果不对：%+v / %v", reset, err)
	}
	// 完成之前旧密钥照常可用
	if err := env.security.verifyUserSecondFactor(ctx, env.appID, bob, env.code(t, secret), ""); err != nil {
		t.Fatalf("重新绑定完成前旧密钥应仍然有效：%v", err)
	}
	status, issued, err := env.security.EnableTOTP(ctx, bobSession, reset.EnrollmentID, env.code(t, reset.Secret))
	if err != nil || !status.Enabled || issued == nil || len(issued.Codes) == 0 {
		t.Fatalf("完成重新绑定失败：%+v / %+v / %v", status, issued, err)
	}
	if err := env.security.verifyUserSecondFactor(ctx, env.appID, bob, env.code(t, secret), ""); errCode(err) != 40109 {
		t.Fatalf("重新绑定后旧密钥应失效，得到 %v", err)
	}
	newSecret := reset.Secret
	env.waitNotification(t, ctx, bob, "双因子认证已重新绑定")

	// ── 管理端概览 ──
	env.passkey(t, ctx, bob, "tablet")
	second := env.passkey(t, ctx, bob, "desktop")
	env.binding(t, ctx, bob, "qq", "qq-bob")
	overview, err := env.security.FactorOverview(ctx, env.appID, bob)
	if err != nil {
		t.Fatal(err)
	}
	if !overview.HasPassword || !overview.TwoFactor.Enabled || overview.Passkeys.Count != 2 ||
		overview.RecoveryCodes.Remaining != len(issued.Codes) || len(overview.OAuthBindings) != 1 {
		t.Fatalf("概览不对：%+v", overview)
	}
	if _, err := env.security.FactorOverview(ctx, env.appID+1, bob); errCode(err) != 40401 {
		t.Fatalf("跨应用查看应回 40401，得到 %v", err)
	}

	// ── 管理端删除一个 Passkey ──
	removed, err := env.security.AdminRevokeFactors(ctx, securitydomain.AdminFactorInput{
		AppID: env.appID, UserID: bob, Factors: []string{securitydomain.FactorPasskeys}, PasskeyID: second.ID, Notify: true,
	})
	if err != nil || removed.PasskeysRemoved != 1 || !removed.Notified {
		t.Fatalf("删除单个 Passkey 结果不对：%+v / %v", removed, err)
	}
	if _, err := env.security.AdminRevokeFactors(ctx, securitydomain.AdminFactorInput{
		AppID: env.appID, UserID: bob, Factors: []string{securitydomain.FactorPasskeys}, PasskeyID: second.ID,
	}); errCode(err) != 40421 {
		t.Fatalf("重复删除应回 40421，得到 %v", err)
	}

	// ── 管理端关闭两步验证：恢复码一并作废，站内信写明原因 ──
	disabled, err := env.security.AdminRevokeFactors(ctx, securitydomain.AdminFactorInput{
		AppID: env.appID, UserID: bob, Factors: []string{securitydomain.FactorTOTP}, Reason: "用户丢失手机", Notify: true,
	})
	if err != nil || !disabled.TOTPDisabled || disabled.RecoveryCodesRevoked != len(issued.Codes) {
		t.Fatalf("关闭两步验证结果不对：%+v / %v", disabled, err)
	}
	if err := env.security.verifyUserSecondFactor(ctx, env.appID, bob, env.code(t, newSecret), ""); errCode(err) != 40060 {
		t.Fatalf("关闭后不应再有可用的第二因子，得到 %v", err)
	}
	if _, err := env.security.AdminRevokeFactors(ctx, securitydomain.AdminFactorInput{
		AppID: env.appID, UserID: bob, Factors: []string{securitydomain.FactorTOTP},
	}); errCode(err) != 40051 {
		t.Fatalf("未开启时单独关闭应回 40051，得到 %v", err)
	}
	var content string
	if err := pool.QueryRow(ctx, `SELECT content FROM notifications WHERE user_id = $1 AND title = $2 ORDER BY id DESC LIMIT 1`,
		bob, "账号安全设置已被管理员调整").Scan(&content); err != nil {
		t.Fatalf("没有收到管理员调整的站内信：%v", err)
	}
	if want := "管理员为你的账号关闭了两步验证，作废了恢复码。原因：用户丢失手机。"; len(content) < len(want) || content[:len(want)] != want {
		t.Fatalf("站内信内容不对：%s", content)
	}

	// ── 没有密码的账号：解除全部第三方登录要强制，且拒绝时不动任何一项 ──
	carol := env.user(t, "carol", "")
	carolSession := env.session(carol, "carol")
	env.enableTOTP(t, ctx, carolSession)
	env.passkey(t, ctx, carol, "phone")
	env.binding(t, ctx, carol, "wechat", "wx-carol")
	reject := securitydomain.AdminFactorInput{
		AppID: env.appID, UserID: carol,
		Factors: []string{securitydomain.FactorTOTP, securitydomain.FactorPasskeys, securitydomain.FactorOAuthBindings},
	}
	if _, err := env.security.AdminRevokeFactors(ctx, reject); errCode(err) != 40094 {
		t.Fatalf("无密码账号解除全部第三方登录应回 40094，得到 %v", err)
	}
	untouched, _ := env.security.FactorOverview(ctx, env.appID, carol)
	if !untouched.TwoFactor.Enabled || untouched.Passkeys.Count != 1 || len(untouched.OAuthBindings) != 1 {
		t.Fatalf("被拒绝的重置不应改动任何一项：%+v", untouched)
	}
	reject.Force = true
	reject.Notify = false
	done, err := env.security.AdminRevokeFactors(ctx, reject)
	if err != nil || !done.TOTPDisabled || done.PasskeysRemoved != 1 || len(done.OAuthUnbound) != 1 || done.Notified {
		t.Fatalf("强制重置结果不对：%+v / %v", done, err)
	}
	if _, err := env.security.AdminRevokeFactors(ctx, securitydomain.AdminFactorInput{AppID: env.appID, UserID: carol, Factors: []string{"sms"}}); errCode(err) != 40000 {
		t.Fatalf("不支持的要素应回 40000，得到 %v", err)
	}
}

type factorTestEnv struct {
	appID    int64
	pool     *pgxpool.Pool
	pg       *pgrepo.Repository
	security *SecurityService
}

func newFactorTestEnv(t *testing.T, ctx context.Context, pool *pgxpool.Pool) *factorTestEnv {
	t.Helper()
	const appID = int64(31500)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'factor-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := config.Config{}
	cfg.JWT.Secret = "factor-test-secret-factor-test-secret"
	cfg.Security.MasterKey = "factor-test-master-key"
	cfg.Security.Modules.TOTPEnabled = true
	cfg.Security.Modules.RecoveryCodesEnabled = true
	cfg.Security.Modules.PasskeyEnabled = true
	cfg.Security.TOTP.Enabled = true
	cfg.Security.TOTP.Digits = 6
	cfg.Security.TOTP.Skew = 1
	cfg.Security.RecoveryCode.Enabled = true
	cfg.Security.Passkey.Enabled = true
	cfg.Security.Passkey.RPID = "localhost"
	cfg.Security.Passkey.RPDisplayName = "Aegis"
	cfg.Security.Passkey.RPOrigins = []string{"http://localhost"}

	log := zap.NewNop()
	pg := pgrepo.New(pool)
	sessions := redisrepo.NewSessionRepository(rdb, "t")
	app := NewAppService(log, pg, sessions)
	security := NewSecurityService(cfg, log, pg, sessions, app)
	security.SetNotificationService(NewNotificationService(log, pg, sessions, nil))
	security.SetOAuthBindings(NewAppOAuthService(log, pg, cfg))
	return &factorTestEnv{appID: appID, pool: pool, pg: pg, security: security}
}

func (e *factorTestEnv) user(t *testing.T, account, password string) int64 {
	t.Helper()
	hash := ""
	if password != "" {
		raw, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
		hash = string(raw)
	}
	var id int64
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO users (appid, account, password_hash, enabled) VALUES ($1, $2, $3, TRUE) RETURNING id`,
		e.appID, account, hash).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO user_profiles (user_id) VALUES ($1)`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *factorTestEnv) session(userID int64, account string) *authdomain.Session {
	return &authdomain.Session{AppID: e.appID, UserID: userID, Account: account, IssuedAt: time.Now().UTC()}
}

// enableTOTP 走真实的绑定流程开启两步验证，返回密钥。
func (e *factorTestEnv) enableTOTP(t *testing.T, ctx context.Context, session *authdomain.Session) string {
	t.Helper()
	enrollment, err := e.security.BeginTOTPEnrollment(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.security.EnableTOTP(ctx, session, enrollment.EnrollmentID, e.code(t, enrollment.Secret)); err != nil {
		t.Fatal(err)
	}
	return enrollment.Secret
}

func (e *factorTestEnv) code(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func (e *factorTestEnv) passkey(t *testing.T, ctx context.Context, userID int64, name string) *securitydomain.PasskeyRecord {
	t.Helper()
	record, err := e.pg.CreateUserPasskey(ctx, securitydomain.PasskeyRecord{
		UserID: userID, AppID: e.appID, CredentialID: []byte(name + "-credential"), CredentialName: name,
		CredentialJSON: []byte(`{}`), AAGUID: make([]byte, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func (e *factorTestEnv) binding(t *testing.T, ctx context.Context, userID int64, provider, providerUserID string) {
	t.Helper()
	if _, err := e.pool.Exec(ctx, `INSERT INTO oauth_bindings (appid, user_id, provider, provider_user_id) VALUES ($1, $2, $3, $4)`,
		e.appID, userID, provider, providerUserID); err != nil {
		t.Fatal(err)
	}
}

func (e *factorTestEnv) waitNotification(t *testing.T, ctx context.Context, userID int64, title string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		_ = e.pool.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND title = $2`, userID, title).Scan(&n)
		if n > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("没有收到站内信「%s」", title)
}
