package postgres

import (
	"context"
	"errors"
	"time"

	"aegis/internal/domain/aigateway"

	"github.com/jackc/pgx/v5"
)

var ErrAIGatewayCooling = errors.New("ai gateway: disconnect cooldown")

type AIWelcomeRestrictedError struct{ Reason string }

func (e *AIWelcomeRestrictedError) Error() string { return e.Reason }

func (r *Repository) AIWelcomeRestriction(ctx context.Context, appID, userID int64, settings aigateway.Settings, id aigateway.WelcomeIdentity, now time.Time) (string, error) {
	return aiWelcomeRestrictionQ(ctx, r.pool, appID, userID, settings, id, now)
}

func aiWelcomeRestrictionQ(ctx context.Context, q queryExecutor, appID, userID int64, settings aigateway.Settings, id aigateway.WelcomeIdentity, now time.Time) (string, error) {
	var facts aigateway.WelcomeFacts
	w := settings.Welcome
	if w.MinAccountHours > 0 || w.RequireOAuth {
		err := q.QueryRow(ctx, `SELECT created_at,EXISTS(SELECT 1 FROM oauth_bindings WHERE appid=$1 AND user_id=$2)
FROM users WHERE appid=$1 AND id=$2`, appID, userID).Scan(&facts.CreatedAt, &facts.HasOAuth)
		if err != nil {
			return "", err
		}
	}
	if w.AppDailyLimit > 0 || w.IPDailyLimit > 0 || w.DeviceDailyLimit > 0 {
		local := now.In(settings.Location())
		start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
		err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE welcome_ip_hash=$4),
count(*) FILTER (WHERE welcome_device_hash=$5) FROM ai_gateway_accounts
WHERE appid=$1 AND welcome_claimed_at >= $2 AND welcome_claimed_at < $3`, appID, start, start.AddDate(0, 0, 1), id.IPHash, id.DeviceHash).
			Scan(&facts.AppClaims, &facts.IPClaims, &facts.DeviceClaims)
		if err != nil {
			return "", err
		}
	}
	return w.WelcomeRestriction(now, id, facts), nil
}

func (r *Repository) AIGatewayCooldown(ctx context.Context, appID, userID int64) (*time.Time, error) {
	var until *time.Time
	err := r.pool.QueryRow(ctx, `SELECT cooldown_until FROM ai_gateway_accounts
WHERE appid=$1 AND user_id=$2 AND cooldown_until>now()`, appID, userID).Scan(&until)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err == nil {
		settings, err := r.GetAIGatewaySettings(ctx, appID)
		if err != nil || !settings.DisconnectGuard.Enabled {
			return nil, err
		}
	}
	return until, err
}

// 在放回暂扣的事务内计算窗口，已锁定账户。上一轮冷却结束后重新累计。
func (l *aiGatewayLedger) recordDisconnect(ctx context.Context, guard aigateway.DisconnectGuard) error {
	_, err := l.tx.Exec(ctx, `UPDATE ai_gateway_accounts a SET cooldown_until=statement_timestamp()+$3*interval '1 minute'
WHERE a.appid=$1 AND a.user_id=$2 AND (a.cooldown_until IS NULL OR a.cooldown_until<=statement_timestamp())
AND (SELECT count(*) FROM ai_gateway_requests r WHERE r.appid=$1 AND r.user_id=$2
AND r.status='failed' AND r.error_code='client_closed'
AND r.billing->'disconnectGuard'->>'enabled'='true'
AND r.settled_at>GREATEST(a.cooldown_until,statement_timestamp()-$4*interval '1 minute')) >= $5`,
		l.appID, l.userID, guard.CooldownMinutes, guard.WindowMinutes, guard.Threshold)
	return err
}
