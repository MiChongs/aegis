package service

import (
	"aegis/internal/config"
	devicedomain "aegis/internal/domain/device"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	apperrors "aegis/pkg/errors"
	riskevents "aegis/services/risk/events"
	"aegis/services/risk/netclass"
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// 登录防爆破维度。
const (
	loginGuardKindAccount = "acct"
	loginGuardKindIP      = "ip"
)

// LoginGuardAccountKey 账号维度的计数主体。
//
// 登录名、邮箱、手机号可能绑在同一个账号上：账号存在时一律按账号 ID 计（#<ID>），换着用也只算一个人，
// 不会各自攒一份失败次数、多出几轮尝试。账号不存在（或邮箱挂在多个账号上分不出是谁）时按输入的登录名计；
// 以 # 开头的登录名补一个 #，撞不上别人的 #<ID>，也就没法用它去锁别人的账号。
// 与风控平台的 bundle.AccountKeyPrefix 写法一致。
func LoginGuardAccountKey(account string, userID int64) string {
	if userID > 0 {
		return "#" + strconv.FormatInt(userID, 10)
	}
	v := strings.ToLower(strings.TrimSpace(account))
	if strings.HasPrefix(v, "#") {
		v = "#" + v
	}
	return v
}

// LoginGuardIPKey IP 维度的计数主体，与风控平台以 IP 为主体的计数同一个取法（netclass.Key）。
//
// 大陆家宽、手机的 IPv4 共享出口（运营商级 NAT）后面是整片基站或小区里互不相关的用户：按地址计失败次数，
// 别人输错几次密码就会把同一出口上的所有人一起锁在外面。所以这类地址上带了设备码时按「地址#d:设备码」计；
// IPv6 按所在的 /64 计（后 64 位由设备自己生成、隔一阵就换，按单个地址计等于换个地址就重新开始）；
// 其余地址、没带设备码时按地址本身计。
func LoginGuardIPKey(ip, deviceID string) string {
	return netclass.Key(ip, devicedomain.NormalizeID(deviceID))
}

// loginGuardIPOf 从 IP 维度主体里取回地址（日志与上报风控用）：IPv6 的 /64 主体取这段的首地址，与原地址同一条线路
func loginGuardIPOf(subject string) string {
	ip, _, _ := strings.Cut(subject, netclass.KeyDeviceSep)
	if p, err := netip.ParsePrefix(ip); err == nil {
		return p.Addr().String()
	}
	return ip
}

// loginGuardUserID 从 #<ID> 主体里取回账号 ID；不是这种写法返回 0
func loginGuardUserID(subject string) int64 {
	rest, ok := strings.CutPrefix(subject, "#")
	if !ok || strings.HasPrefix(rest, "#") {
		return 0
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// SceneLoginBruteforce 防爆破锁定写入 risk_assessments 的场景标识。
const SceneLoginBruteforce = "login_bruteforce"

// LoginGuardService 登录防爆破：账号 + IP 双维度失败计数与指数退避锁定。
// 各方法的 account 是账号维度主体（LoginGuardAccountKey），ip 是 IP 维度主体（LoginGuardIPKey），空串表示不计这个维度。
//
// 语义：
//   - 失败计数在滑动窗口（默认 15m）内累计；登录成功清零
//   - 账号维度阈值（默认 5）防单账号爆破；IP 维度阈值（默认 20）防撞库
//   - 触发锁定后清空计数并按 2 的幂递增锁定时长（5m → 10m → 20m → ... 封顶 24h），
//     退避级别记忆窗口与锁定上限一致
//   - Redis 故障一律 fail-open（只告警不阻断登录），与防火墙限流一致
//   - 每次锁定异步写入一条 risk_assessments（scene=login_bruteforce）供风控中心追溯
type LoginGuardService struct {
	riskHook
	cfg   config.LoginGuardConfig
	log   *zap.Logger
	redis *redisrepo.LoginGuardRepository
	pg    *pgrepo.Repository
}

// NewLoginGuardService 创建登录防爆破服务。
func NewLoginGuardService(cfg config.LoginGuardConfig, log *zap.Logger, redis *redisrepo.LoginGuardRepository, pg *pgrepo.Repository) *LoginGuardService {
	return &LoginGuardService{cfg: config.NormalizeLoginGuardConfig(cfg), log: log, redis: redis, pg: pg}
}

// Check 登录前置检查：账号或 IP 处于锁定期则拒绝。
// 两个维度的 Redis 查询互相独立，并行执行将前置检查耗时降为单次 RTT；
// 错误优先级固定为 账号锁 > IP 锁，与原串行语义一致。
func (s *LoginGuardService) Check(ctx context.Context, appID int64, account, ip string) error {
	if s == nil || !s.cfg.Enabled || s.redis == nil {
		return nil
	}
	var acctErr, ipErr error
	var g errgroup.Group
	if account != "" {
		g.Go(func() error {
			rem, err := s.redis.LockRemaining(ctx, loginGuardKindAccount, appID, account)
			if err != nil {
				s.log.Warn("login guard 账号锁查询失败（fail-open）", zap.Error(err))
			} else if rem > 0 {
				acctErr = apperrors.NewPublic(ErrCodeLoginAccountLocked, http.StatusTooManyRequests,
					fmt.Sprintf("登录失败次数过多，该账号已被临时锁定，请 %s 后重试", humanizeLockDuration(rem)))
			}
			return nil
		})
	}
	if ip != "" {
		g.Go(func() error {
			rem, err := s.redis.LockRemaining(ctx, loginGuardKindIP, appID, ip)
			if err != nil {
				s.log.Warn("login guard IP 锁查询失败（fail-open）", zap.Error(err))
			} else if rem > 0 {
				ipErr = apperrors.NewPublic(ErrCodeLoginNetworkLocked, http.StatusTooManyRequests,
					fmt.Sprintf("当前网络环境登录异常已被临时限制，请 %s 后重试", humanizeLockDuration(rem)))
			}
			return nil
		})
	}
	_ = g.Wait()
	if acctErr != nil {
		return acctErr
	}
	return ipErr
}

// RegisterFailure 记录一次登录失败（账号不存在 / 密码错误统一计数，防账号枚举探测）。
// 账号 / IP 两个维度的计数与锁定判定互不依赖，并行执行。
func (s *LoginGuardService) RegisterFailure(ctx context.Context, appID int64, account, ip string) {
	if s == nil || !s.cfg.Enabled || s.redis == nil {
		return
	}
	var g errgroup.Group
	if account != "" {
		g.Go(func() error {
			cnt, err := s.redis.IncrFailure(ctx, loginGuardKindAccount, appID, account, s.cfg.Window)
			if err != nil {
				s.log.Warn("login guard 账号失败计数失败", zap.Error(err))
			} else if cnt >= int64(s.cfg.AccountThreshold) {
				s.lock(ctx, loginGuardKindAccount, appID, account, account, loginGuardIPOf(ip), cnt)
			}
			return nil
		})
	}
	if ip != "" {
		g.Go(func() error {
			cnt, err := s.redis.IncrFailure(ctx, loginGuardKindIP, appID, ip, s.cfg.Window)
			if err != nil {
				s.log.Warn("login guard IP 失败计数失败", zap.Error(err))
			} else if cnt >= int64(s.cfg.IPThreshold) {
				s.lock(ctx, loginGuardKindIP, appID, ip, account, loginGuardIPOf(ip), cnt)
			}
			return nil
		})
	}
	_ = g.Wait()
}

// RegisterSuccess 登录成功后清空两个维度的失败计数（不解除已生效的锁）。
func (s *LoginGuardService) RegisterSuccess(ctx context.Context, appID int64, account, ip string) {
	if s == nil || !s.cfg.Enabled || s.redis == nil {
		return
	}
	if account != "" {
		_ = s.redis.ClearFailure(ctx, loginGuardKindAccount, appID, account)
	}
	if ip != "" {
		_ = s.redis.ClearFailure(ctx, loginGuardKindIP, appID, ip)
	}
}

// ResetAccount 本人完成找回密码后解除账号维度的锁定与计数（IP 维度不动：
// 同一个 IP 上可能还有别人在猜别的账号）。账号 ID 与登录名两种主体都清（升级前的锁按登录名记）。
func (s *LoginGuardService) ResetAccount(ctx context.Context, appID int64, account string, userID int64) {
	if s == nil || s.redis == nil {
		return
	}
	if userID > 0 {
		_ = s.redis.ResetSubject(ctx, loginGuardKindAccount, appID, LoginGuardAccountKey("", userID))
	}
	if strings.TrimSpace(account) != "" {
		_ = s.redis.ResetSubject(ctx, loginGuardKindAccount, appID, LoginGuardAccountKey(account, 0))
	}
}

// ResetIP 清掉一个地址的失败计数、锁定与退避级别（解除风控时用）。
// IPv6 清所在 /64 的主体；共享出口上按设备分开的主体要给出设备码才找得到，devices 是这次一并解除的设备
func (s *LoginGuardService) ResetIP(ctx context.Context, appID int64, ip string, devices ...string) {
	if s == nil || s.redis == nil || strings.TrimSpace(ip) == "" {
		return
	}
	_ = s.redis.ResetSubject(ctx, loginGuardKindIP, appID, ip)
	if line := LoginGuardIPKey(ip, ""); line != ip {
		_ = s.redis.ResetSubject(ctx, loginGuardKindIP, appID, line)
	}
	for _, d := range devices {
		if k := LoginGuardIPKey(ip, d); k != ip {
			_ = s.redis.ResetSubject(ctx, loginGuardKindIP, appID, k)
		}
	}
}

// lock 触发一次锁定：指数退避定时长、清空计数、记录风控评估。
func (s *LoginGuardService) lock(ctx context.Context, kind string, appID int64, subject, account, ip string, failCount int64) {
	lvl, err := s.redis.EscalateLevel(ctx, kind, appID, subject, s.cfg.MaxLockDuration)
	if err != nil {
		s.log.Warn("login guard 退避级别递增失败", zap.Error(err))
		lvl = 1
	}
	duration := lockDurationForLevel(s.cfg.BaseLockDuration, s.cfg.MaxLockDuration, lvl)
	if err := s.redis.SetLock(ctx, kind, appID, subject, duration); err != nil {
		s.log.Warn("login guard 写入锁定失败", zap.Error(err))
		return
	}
	_ = s.redis.ClearFailure(ctx, kind, appID, subject)

	kindLabel := "账号"
	if kind == loginGuardKindIP {
		kindLabel = "IP"
	}
	s.log.Warn("登录防爆破触发锁定",
		zap.String("kind", kindLabel),
		zap.Int64("app_id", appID),
		zap.String("account", account),
		zap.String("ip", ip),
		zap.String("subject", subject),
		zap.Int64("fail_count", failCount),
		zap.Int64("level", lvl),
		zap.Duration("duration", duration),
	)
	s.recordAssessment(kind, appID, account, ip, failCount, lvl, duration)
}

// recordAssessment 锁定事件报给风控平台（login.locked）：流式特征与行为模式能据此识别撞库与爆破
func (s *LoginGuardService) recordAssessment(kind string, appID int64, account, ip string, failCount, level int64, duration time.Duration) {
	kindLabel := "account"
	if kind == loginGuardKindIP {
		kindLabel = "ip"
	}
	// 按账号 ID 计的锁：事件带账号 ID 而不是 #<ID>（风控那边按账号 ID 归并）
	var userID int64
	if id := loginGuardUserID(account); id > 0 {
		userID, account = id, ""
	}
	s.riskReport(context.Background(), riskevents.Event{
		Type: riskevents.TypeLoginLocked, Scene: SceneLoginBruteforce, AppID: appID, UserID: userID, Account: account, IP: ip,
		Props: map[string]any{"dimension": kindLabel, "failCount": failCount, "level": level, "lockSeconds": int64(duration.Seconds())},
	})
	s.log.Info("登录防爆破锁定", zap.String("dimension", kindLabel), zap.Int64("fails", failCount), zap.Int64("level", level),
		zap.Duration("lock", duration), zap.String("account", maskAccount(account)), zap.String("ip", ip), zap.String("detail", fmt.Sprintf("app %d", appID)))
}

// lockDurationForLevel 按退避级别计算锁定时长：base × 2^(level-1)，封顶 max。
func lockDurationForLevel(base, max time.Duration, level int64) time.Duration {
	if level < 1 {
		level = 1
	}
	if level > 20 {
		level = 20 // 防位移溢出；2^19 × 5m 已远超任何合理上限
	}
	d := base << uint(level-1)
	if d > max || d <= 0 {
		return max
	}
	return d
}

// humanizeLockDuration 把剩余锁定时长转为用户可读文案。
func humanizeLockDuration(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%.1f 小时", d.Hours())
	case d >= time.Minute:
		return fmt.Sprintf("%d 分钟", int(d.Minutes())+1)
	default:
		return fmt.Sprintf("%d 秒", int(d.Seconds())+1)
	}
}

// maskAccount 审计文案中弱化账号明文（保留首尾各 2 字符）。
func maskAccount(account string) string {
	account = strings.TrimSpace(account)
	r := []rune(account)
	if len(r) <= 4 {
		return "***"
	}
	return string(r[:2]) + "***" + string(r[len(r)-2:])
}
