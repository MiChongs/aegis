package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"aegis/internal/domain/usernumber"
	vipdomain "aegis/internal/domain/vip"
)

// 号码规则的账目（docs/user-number.md「短号」「号码规则」）：会员事实、按规则的花费、短号配额、
// 失去资格后的收回、库存与按规则的统计、设置改动日志。

// ── 会员事实 ──

// GetUserNumberMembership 判定号码规则用的会员事实：是不是会员、是不是永久、名下仍生效的档位。
// 与 /vip/status 同一份事实（vipEntitlementFactsQ → Evaluate / HoldingsOf）。
func (r *Repository) GetUserNumberMembership(ctx context.Context, appID, userID int64) (usernumber.Membership, error) {
	return userNumberMembershipQ(ctx, r.pool, appID, userID, time.Now())
}

func userNumberMembershipQ(ctx context.Context, q queryExecutor, appID, userID int64, now time.Time) (usernumber.Membership, error) {
	facts, err := vipEntitlementFactsQ(ctx, q, appID, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return usernumber.Membership{}, ErrUserNumberUserNotFound
		}
		return usernumber.Membership{}, err
	}
	entitlement := vipdomain.Evaluate(*facts, now)
	holdings := vipdomain.HoldingsOf(*facts, now)
	out := usernumber.Membership{Member: entitlement.IsVIP, Lifetime: entitlement.IsLifetime}
	for _, tier := range holdings.Tiers {
		out.Tiers = append(out.Tiers, tier.ID)
	}
	return out, nil
}

// ── 花费与配额 ──

// chargeUserNumberRuleTx 按号码规则写明的花费扣：免费不扣；指定权益扣 amount 份（不够整笔不扣）；
// 积分走积分账本（分类 user_number，周期排行榜不计）。顺手填好换号记录的来源与权益。
func chargeUserNumberRuleTx(ctx context.Context, tx pgx.Tx, req usernumber.ChangeRequest, sw *numberSwitch) error {
	ref := req.Number
	cost := req.Cost
	sw.note = usernumber.CostLabel(cost)
	switch cost.Kind {
	case usernumber.CostFree:
		sw.source = usernumber.SourceRule
	case usernumber.CostRight:
		if err := consumeUserNumberRightsTx(ctx, tx, req.AppID, req.UserID, cost.Right, cost.Level, cost.Amount,
			usernumber.OriginChange, ref, "号码规则："+usernumber.CostLabel(cost), ErrUserNumberNoRight); err != nil {
			return err
		}
		sw.rightKind, sw.rightLevel = cost.Right, cost.Level
		switch cost.Right {
		case usernumber.RightChange:
			sw.source = usernumber.SourceChange
		case usernumber.RightTicket:
			sw.source = usernumber.SourceTicket
		default:
			sw.source = usernumber.SourceRule
		}
	case usernumber.CostPoints:
		if _, _, _, err := applyIntegralChangeTx(ctx, tx, req.UserID, req.AppID, -cost.Amount,
			"consume", "user_number", "自选号码", "号码 "+ref, "user_number", nil,
			map[string]any{"number": req.Number, "rule": req.RuleID}); err != nil {
			if errors.Is(err, ErrInsufficientIntegral) {
				return ErrUserNumberNoPoints
			}
			return err
		}
		sw.source, sw.rightKind = usernumber.SourceRule, "points"
	default:
		return fmt.Errorf("不认识的花费方式：%s", cost.Kind)
	}
	return nil
}

// checkShortQuotaTx 短号配额：这个位数在用的号（不算本人）+ 别人摇号锁定中的候选，满了报 ErrUserNumberQuota。
// 同一应用同一位数的判定串行（事务级咨询锁），两个人并发抢最后一个名额不会都过。
func checkShortQuotaTx(ctx context.Context, tx pgx.Tx, appID, userID int64, number string, quota int) error {
	digits := len(number)
	if quota <= 0 || digits > usernumber.ShortMaxLength {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(4210, hashtext($1))`,
		strconv.FormatInt(appID, 10)+":"+strconv.Itoa(digits)); err != nil {
		return err
	}
	// 位数就是串长（「007」是 3 位）；length(number) <= 4 让查询走迁移 000187 的短号部分索引。
	// number::text：列是 TEXT 时这个转换不存在（解析时就去掉了，索引照用），迁移之前列还是 BIGINT 时也能跑
	var used int64
	if err := tx.QueryRow(ctx, `SELECT
  (SELECT COUNT(*) FROM users WHERE appid = $1 AND length(number::text) <= 4 AND length(number::text) = $2 AND id <> $3)
+ (SELECT COUNT(*) FROM user_number_holds h WHERE h.appid = $1 AND h.kind IN ('candidate', 'apply') AND length(h.number::text) = $2
     AND (h.user_id IS NULL OR h.user_id <> $3) AND (h.expires_at IS NULL OR h.expires_at > NOW()))`,
		appID, digits, userID).Scan(&used); err != nil {
		return err
	}
	if used >= int64(quota) {
		return ErrUserNumberQuota
	}
	return nil
}

func pow10(n int) int64 {
	out := int64(1)
	for range n {
		out *= 10
	}
	return out
}

// ── 保留策略：失去规则资格后的收回 ──

// UserNumberRuleHolder 一个按规则取得号码的人。
type UserNumberRuleHolder struct {
	UserID  int64
	Number  string
	Rule    string
	LapseAt *time.Time
}

// ListUserNumberRuleApps 有人按规则取得号码的应用。
func (r *Repository) ListUserNumberRuleApps(ctx context.Context) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT appid FROM users WHERE number_rule <> '' ORDER BY appid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ListUserNumberRuleHolders 一个应用里按规则取得号码的人（按主键翻页）。
func (r *Repository) ListUserNumberRuleHolders(ctx context.Context, appID, afterID int64, limit int) ([]UserNumberRuleHolder, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, number, number_rule, number_lapse_at FROM users
WHERE appid = $1 AND number_rule <> '' AND id > $2 ORDER BY id LIMIT $3`, appID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserNumberRuleHolder{}
	for rows.Next() {
		var h UserNumberRuleHolder
		if err := rows.Scan(&h.UserID, &h.Number, &h.Rule, &h.LapseAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetUserNumberLapse 记下（或清掉）收回时间；号码与规则已经变了时不动。
func (r *Repository) SetUserNumberLapse(ctx context.Context, appID, userID int64, number, rule string, lapseAt *time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE users SET number_lapse_at = $5
WHERE appid = $1 AND id = $2 AND number = $3 AND number_rule = $4`, appID, userID, number, rule, lapseAt)
	return err
}

// ReclaimUserNumber 收回号码：换成一个默认位数的普通号（发号函数与建号同一个），旧号冻结给本人。
// expect 非空且号码已经不是它（用户自己换了）时什么都不做，返回 nil, nil。
func (r *Repository) ReclaimUserNumber(ctx context.Context, appID, userID int64, expect, operator, note string,
	settings usernumber.Settings, now time.Time) (*usernumber.History, error) {
	var h *usernumber.History
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		cur, err := lockUserNumberTx(ctx, tx, appID, userID)
		if err != nil {
			return err
		}
		if expect != "" && cur.number != expect {
			return nil
		}
		fresh, err := issueUserNumberTx(ctx, tx, appID)
		if err != nil {
			return err
		}
		freeze := settings.FreezeDays
		if freeze <= 0 {
			freeze = 1 // 收回的号至少给本人留一天换回的机会
		}
		h, err = applyUserNumberSwitchTx(ctx, tx, numberSwitch{appID: appID, userID: userID, oldNumber: cur.number, newNumber: fresh,
			tier: usernumber.TierCommon, source: usernumber.SourceReclaim, operator: operator, note: note, freezeDays: freeze, now: now})
		return err
	})
	return h, err
}

// ResetUserNumberCooldown 管理员结束一个人当前的换号冷却：不动上次换号时间，把已加速的秒数记满
// （与冷却加速卡同一个口径，下一次自己换号时清零）。
func (r *Repository) ResetUserNumberCooldown(ctx context.Context, appID, userID int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET number_cooldown_boost_seconds = 315360000, updated_at = NOW()
WHERE appid = $1 AND id = $2`, appID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNumberUserNotFound
	}
	return nil
}

// ExemptUserNumberRetention 管理员让一个人的当前号码脱离规则（不再受保留策略约束，永久持有）。
func (r *Repository) ExemptUserNumberRetention(ctx context.Context, appID, userID int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET number_rule = '', number_lapse_at = NULL, updated_at = NOW()
WHERE appid = $1 AND id = $2`, appID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNumberUserNotFound
	}
	return nil
}

// ── 库存与统计 ──

// UserNumberLengthStock 一个位数的号码：在用、保留、冻结、候选、配额。
type UserNumberLengthStock struct {
	Length    int   `json:"length"`
	InUse     int64 `json:"inUse"`
	Reserved  int64 `json:"reserved"`
	Frozen    int64 `json:"frozen"`
	Candidate int64 `json:"candidate"`
	// Applied 短号申请待审核锁住的
	Applied int64 `json:"applied"`
	// Space 这个位数一共有多少个号：首位可以是 0 时是 10^位数，否则 9×10^(位数−1)
	Space int64 `json:"space"`
	// LeadingZero 其中首位为 0 的在用号码数
	LeadingZero int64 `json:"leadingZero"`
}

// UserNumberInventory 各位数的号码占用（1–12 位全列，没有的为 0）。zero 为应用是否开放首位为 0 的号（只影响 space）。
func (r *Repository) UserNumberInventory(ctx context.Context, appID int64, zero bool) ([]UserNumberLengthStock, error) {
	out := make([]UserNumberLengthStock, usernumber.HardMaxLength)
	for i := range out {
		out[i] = UserNumberLengthStock{Length: i + 1, Space: 9 * pow10(i)}
		if zero {
			out[i].Space = 10 * pow10(i)
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT length(number::text), COUNT(*), COUNT(*) FILTER (WHERE number::text LIKE '0%') FROM users
WHERE appid = $1 GROUP BY 1`, appID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l int
		var n, zeros int64
		if err := rows.Scan(&l, &n, &zeros); err != nil {
			rows.Close()
			return nil, err
		}
		if l >= 1 && l <= len(out) {
			out[l-1].InUse, out[l-1].LeadingZero = n, zeros
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = r.pool.Query(ctx, `SELECT length(number::text), kind, COUNT(*) FROM user_number_holds
WHERE appid = $1 AND (expires_at IS NULL OR expires_at > NOW()) GROUP BY 1, 2`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l int
		var kind string
		var n int64
		if err := rows.Scan(&l, &kind, &n); err != nil {
			return nil, err
		}
		if l < 1 || l > len(out) {
			continue
		}
		switch kind {
		case usernumber.HoldReserved:
			out[l-1].Reserved = n
		case usernumber.HoldFrozen:
			out[l-1].Frozen = n
		case usernumber.HoldCandidate:
			out[l-1].Candidate = n
		case usernumber.HoldApply:
			out[l-1].Applied = n
		}
	}
	return out, rows.Err()
}

// UserNumberRuleTally 一条规则名下的号码与近况。
type UserNumberRuleTally struct {
	Rule string `json:"rule"`
	// Holders 当前按这条规则持有号码的人数；Lapsing 其中已失去资格、等待收回的
	Holders int64 `json:"holders"`
	Lapsing int64 `json:"lapsing"`
	// Taken7d / TakenTotal 近 7 天 / 累计按这条规则换上的次数
	Taken7d    int64 `json:"taken7d"`
	TakenTotal int64 `json:"takenTotal"`
}

// UserNumberRuleStats 按规则统计（只列有数据的规则）。
func (r *Repository) UserNumberRuleStats(ctx context.Context, appID int64, now time.Time) ([]UserNumberRuleTally, error) {
	tallies := map[string]*UserNumberRuleTally{}
	get := func(rule string) *UserNumberRuleTally {
		if t, ok := tallies[rule]; ok {
			return t
		}
		t := &UserNumberRuleTally{Rule: rule}
		tallies[rule] = t
		return t
	}
	rows, err := r.pool.Query(ctx, `SELECT number_rule, COUNT(*), COUNT(number_lapse_at) FROM users
WHERE appid = $1 AND number_rule <> '' GROUP BY 1`, appID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rule string
		var holders, lapsing int64
		if err := rows.Scan(&rule, &holders, &lapsing); err != nil {
			rows.Close()
			return nil, err
		}
		t := get(rule)
		t.Holders, t.Lapsing = holders, lapsing
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = r.pool.Query(ctx, `SELECT rule_id, COUNT(*) FILTER (WHERE created_at >= $2), COUNT(*) FROM user_number_history
WHERE appid = $1 AND rule_id <> '' GROUP BY 1`, appID, now.Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rule string
		var week, total int64
		if err := rows.Scan(&rule, &week, &total); err != nil {
			return nil, err
		}
		t := get(rule)
		t.Taken7d, t.TakenTotal = week, total
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]UserNumberRuleTally, 0, len(tallies))
	for _, t := range tallies {
		out = append(out, *t)
	}
	return out, nil
}

// ── 设置改动日志 ──

// UserNumberSettingsLog 一次设置改动。
type UserNumberSettingsLog struct {
	ID        int64               `json:"id"`
	Operator  string              `json:"operator"`
	Summary   []string            `json:"summary"`
	Before    usernumber.Settings `json:"before"`
	After     usernumber.Settings `json:"after"`
	CreatedAt time.Time           `json:"createdAt"`
}

// ListUserNumberSettingsLog 设置改动日志（新的在前）。
func (r *Repository) ListUserNumberSettingsLog(ctx context.Context, appID int64, limit, offset int) ([]UserNumberSettingsLog, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM user_number_settings_log WHERE appid = $1`, appID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id, operator, summary, before, after, created_at FROM user_number_settings_log
WHERE appid = $1 ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`, appID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []UserNumberSettingsLog{}
	for rows.Next() {
		var item UserNumberSettingsLog
		var summary, before, after []byte
		if err := rows.Scan(&item.ID, &item.Operator, &summary, &before, &after, &item.CreatedAt); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(summary, &item.Summary)
		item.Before, item.After = usernumber.DefaultSettings(), usernumber.DefaultSettings()
		_ = json.Unmarshal(before, &item.Before)
		_ = json.Unmarshal(after, &item.After)
		item.Before.Normalize()
		item.After.Normalize()
		if item.Summary == nil {
			item.Summary = []string{}
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// ── 批量保留 ──

// ReserveUserNumbersBulk 一次保留一大批号码（一条语句；有人在用的跳过，覆盖冻结与候选）。返回实际保留的号码。
func (r *Repository) ReserveUserNumbersBulk(ctx context.Context, appID int64, numbers []string, tiers []int16, note string,
	expiresAt *time.Time, operator string) ([]string, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `INSERT INTO user_number_holds (appid, number, kind, tier, note, expires_at, created_by)
SELECT $1, t.n, 'reserved', t.tier, $4, $5, $6 FROM unnest($2::text[], $3::smallint[]) AS t(n, tier)
WHERE NOT EXISTS (SELECT 1 FROM users WHERE appid = $1 AND number = t.n)
ON CONFLICT (appid, number) DO UPDATE
SET kind = 'reserved', tier = EXCLUDED.tier, user_id = NULL, draw_id = NULL, note = EXCLUDED.note,
    expires_at = EXCLUDED.expires_at, created_by = EXCLUDED.created_by, created_at = NOW()
RETURNING number`, appID, numbers, tiers, truncateColumn(note, 256), expiresAt, truncateColumn(operator, 128))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return nil, fmt.Errorf("批量保留失败：%s", pgErr.Message)
		}
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// GetUserNumberPoints 积分余额（号码规则花积分时判够不够）。
func (r *Repository) GetUserNumberPoints(ctx context.Context, appID, userID int64) (int64, error) {
	var points int64
	err := r.pool.QueryRow(ctx, `SELECT integral FROM users WHERE appid = $1 AND id = $2`, appID, userID).Scan(&points)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrUserNumberUserNotFound
	}
	return points, err
}

// UserNumberQuotaFull 短号配额满了没有（查号与联想展示用，不加锁；换号时事务里再判一次）。
func (r *Repository) UserNumberQuotaFull(ctx context.Context, appID, userID int64, number string, quota int) (bool, error) {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return checkShortQuotaTx(ctx, tx, appID, userID, number, quota)
	})
	if errors.Is(err, ErrUserNumberQuota) {
		return true, nil
	}
	return false, err
}

// issueUserNumberTx 按应用的默认位数发一个普通号（与建号触发器同一个函数）。迁移 000187 之前库里只有
// BIGINT 版的 aegis_new_user_number，找不到新函数时退回它（滚动发布时新代码先于迁移上线）。
func issueUserNumberTx(ctx context.Context, tx pgx.Tx, appID int64) (string, error) {
	var fresh string
	if _, err := tx.Exec(ctx, `SAVEPOINT issue_user_number`); err != nil {
		return "", err
	}
	err := tx.QueryRow(ctx, `SELECT aegis_issue_user_number($1)`, appID).Scan(&fresh)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42883" {
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT issue_user_number`); err != nil {
			return "", err
		}
		err = tx.QueryRow(ctx, `SELECT aegis_new_user_number($1)::text`, appID).Scan(&fresh)
	}
	return fresh, err
}
