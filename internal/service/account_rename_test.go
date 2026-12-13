package service

import (
	"testing"
	"time"

	"aegis/internal/config"
	authdomain "aegis/internal/domain/auth"
	userdomain "aegis/internal/domain/user"
	"aegis/internal/event"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"

	"github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

func TestBuildAccountRenameStatus(t *testing.T) {
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	withPassword := &userdomain.User{Account: "ming", PasswordHash: "hash"}

	status := buildAccountRenameStatus(withPassword, nil, now)
	if !status.CanRename || status.NextAvailableAt != nil || status.CooldownDays != 180 || status.ReserveDays != 30 {
		t.Fatalf("没改过名应当可以改：%+v", status)
	}

	last := now.Add(-179 * 24 * time.Hour)
	status = buildAccountRenameStatus(withPassword, &last, now)
	if status.CanRename || status.NextAvailableAt == nil || !status.NextAvailableAt.Equal(last.Add(accountRenameCooldown)) {
		t.Fatalf("不满半年不能改：%+v", status)
	}

	last = now.Add(-180 * 24 * time.Hour)
	status = buildAccountRenameStatus(withPassword, &last, now)
	if !status.CanRename || status.NextAvailableAt != nil {
		t.Fatalf("满半年当刻可以改：%+v", status)
	}

	status = buildAccountRenameStatus(&userdomain.User{Account: "qq_x"}, nil, now)
	if status.CanRename || status.HasPassword {
		t.Fatalf("没有密码不能改：%+v", status)
	}
}

// 自助改名与旧名保留的端到端测试：真实 Postgres（全部迁移）+ miniredis。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55498/postgres go test ./internal/service -run TestAccountRenameIntegration
func TestAccountRenameIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	const appID = int64(32200)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'account-rename-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := config.Config{}
	cfg.JWT.Secret = "account-rename-test-secret-account-rename"
	cfg.JWT.Issuer = "aegis-test"
	cfg.JWT.TTL = time.Hour
	cfg.JWT.RefreshTTL = 24 * time.Hour
	cfg.Security.MasterKey = "account-rename-test-master-key"
	log := zap.NewNop()
	pg := pgrepo.New(pool)
	sessions := redisrepo.NewSessionRepository(rdb, "t")
	app := NewAppService(log, pg, sessions)
	auth := NewAuthService(cfg, log, pg, sessions, event.NewPublisher(&captureJetStream{published: map[string][][]byte{}}), app, nil)

	create := func(account, password string) *authdomain.Session {
		t.Helper()
		hash := ""
		if password != "" {
			var err error
			if hash, err = hashPassword(password); err != nil {
				t.Fatal(err)
			}
		}
		user, err := pg.CreateUser(ctx, appID, account, hash)
		if err != nil {
			t.Fatalf("建号 %s 失败：%v", account, err)
		}
		return &authdomain.Session{AppID: appID, UserID: user.ID}
	}
	expectCode := func(name string, err error, want int) {
		t.Helper()
		if errCode(err) != want {
			t.Fatalf("%s：期望错误码 %d，得到 %v", name, want, err)
		}
	}

	alice := create("alice", "Alice-Pass-2026")
	bob := create("bobby", "Bob-Pass-2026")
	quick := create("qq_quick_account", "")

	status, err := auth.AccountRenameStatusOf(ctx, alice)
	if err != nil || !status.CanRename || status.Account != "alice" {
		t.Fatalf("初始状态：%+v %v", status, err)
	}

	_, err = auth.RenameOwnAccount(ctx, alice, "alice_new", "wrong-password")
	expectCode("当前密码不对", err, ErrCodeCurrentPasswordIncorrect)
	_, err = auth.RenameOwnAccount(ctx, alice, "bobby", "Alice-Pass-2026")
	expectCode("改成别人正在用的名字", err, errCodeUsernameTaken)

	renamed, err := auth.RenameOwnAccount(ctx, alice, "alice_new", "Alice-Pass-2026")
	if err != nil || renamed.Account != "alice_new" || renamed.Status.CanRename || renamed.Status.NextAvailableAt == nil {
		t.Fatalf("第一次改名：%+v %v", renamed, err)
	}
	_, err = auth.RenameOwnAccount(ctx, alice, "alice_again", "Alice-Pass-2026")
	expectCode("半年内再改", err, errCodeAccountRenameCooldown)

	// 旧名保留：别人改、注册、查可用性都不行，本人可以改回
	_, err = auth.RenameOwnAccount(ctx, bob, "alice", "Bob-Pass-2026")
	expectCode("改成别人保留中的旧名", err, errCodeUsernameTaken)
	check, err := auth.CheckUsername(ctx, bob, "ALICE")
	if err != nil || check.Available {
		t.Fatalf("保留中的旧名不可用（忽略大小写）：%+v %v", check, err)
	}
	if !auth.accountReserved(ctx, appID, "alice", 0) {
		t.Fatal("注册时保留中的旧名应当不可用")
	}
	aliceUser, err := pg.GetUserByID(ctx, alice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.ensureUsernameAvailable(ctx, aliceUser, "alice"); err != nil {
		t.Fatalf("本人可以改回保留中的旧名：%v", err)
	}

	// 保留期过后别人可以用
	if _, err := pool.Exec(ctx, `UPDATE user_account_renames SET reserved_until = NOW() - INTERVAL '1 second' WHERE user_id = $1`, alice.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.RenameOwnAccount(ctx, bob, "alice", "Bob-Pass-2026"); err != nil {
		t.Fatalf("保留期过后改成旧名：%v", err)
	}

	// 管理员改名不受半年限制，旧名同样保留
	if _, err := auth.AdminRenameUser(ctx, appID, alice.UserID, "alice_admin"); err != nil {
		t.Fatalf("管理员改名：%v", err)
	}
	if !auth.accountReserved(ctx, appID, "alice_new", bob.UserID) {
		t.Fatal("管理员改名后旧名应当保留")
	}
	status, err = auth.AccountRenameStatusOf(ctx, alice)
	if err != nil || status.Account != "alice_admin" || status.CanRename {
		t.Fatalf("管理员改名不重置自助改名的冷却期：%+v %v", status, err)
	}

	// 没有密码的账号要先设置密码
	_, err = auth.RenameOwnAccount(ctx, quick, "quick_new", "")
	expectCode("没有密码", err, errCodeAccountRenameNeedsPassword)
}
