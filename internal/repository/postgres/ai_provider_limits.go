package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// AcquireAIProviderLease 以通道为单位串行检查最近一分钟的请求与在途数。返回 0 表示已达上限。
func (r *Repository) AcquireAIProviderLease(ctx context.Context, configID int64, rpm, concurrent int) (int64, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM ai_provider_configs WHERE id=$1 FOR UPDATE`, configID).Scan(&id); err != nil {
		return 0, err
	}
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return 0, err
	}
	since := now.Add(-time.Minute)
	if _, err := tx.Exec(ctx, `DELETE FROM ai_provider_leases WHERE config_id=$1 AND started_at <= $2
AND (active_until IS NULL OR active_until <= $3)`, configID, since, now); err != nil {
		return 0, err
	}
	var recent, active int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE started_at > $2), count(*) FILTER (WHERE active_until > $3)
FROM ai_provider_leases WHERE config_id=$1`, configID, since, now).Scan(&recent, &active); err != nil {
		return 0, err
	}
	if (rpm > 0 && recent >= rpm) || (concurrent > 0 && active >= concurrent) {
		return 0, tx.Commit(ctx)
	}
	var until *time.Time
	if concurrent > 0 {
		expiry := now.Add(2 * time.Minute)
		until = &expiry
	}
	if err := tx.QueryRow(ctx, `INSERT INTO ai_provider_leases(config_id,started_at,active_until) VALUES ($1,$2,$3) RETURNING id`, configID, now, until).Scan(&id); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func (r *Repository) RenewAIProviderLease(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE ai_provider_leases SET active_until=clock_timestamp()+INTERVAL '2 minutes'
WHERE id=$1 AND active_until>clock_timestamp()`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (r *Repository) ReleaseAIProviderLease(ctx context.Context, id int64, keepRecent bool) error {
	query := `DELETE FROM ai_provider_leases WHERE id=$1`
	if keepRecent {
		query = `UPDATE ai_provider_leases SET active_until=NULL WHERE id=$1`
	}
	_, err := r.pool.Exec(ctx, query, id)
	return err
}
