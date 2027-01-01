package postgres

import (
	"context"
	"errors"

	"aegis/internal/domain/aigateway"
	"github.com/jackc/pgx/v5"
)

const responseRouteFields = `appid,user_id,credential_id,response_id,config_id,model,upstream,request_no,input_estimate,context_tokens,output_ids,pending,created_at`

func scanResponseRoute(row pgx.Row) (*aigateway.ResponseRoute, error) {
	var d aigateway.ResponseRoute
	err := row.Scan(&d.AppID, &d.UserID, &d.CredentialID, &d.ID, &d.ConfigID, &d.Model, &d.Upstream, &d.RequestNo, &d.InputEstimate, &d.ContextTokens, &d.OutputIDs, &d.Pending, &d.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAIGatewayRequestNotFound
	}
	return &d, err
}

func (r *Repository) AIResponseRoute(ctx context.Context, owner aigateway.ResponseOwner, id string, item bool) (*aigateway.ResponseRoute, error) {
	cond := "response_id=$4"
	if item {
		cond = "output_ids @> ARRAY[$4::text]"
	}
	return scanResponseRoute(r.pool.QueryRow(ctx, `SELECT `+responseRouteFields+` FROM ai_gateway_responses WHERE appid=$1 AND user_id=$2 AND credential_id=$3 AND expires_at>now() AND `+cond+` ORDER BY created_at DESC LIMIT 1`, owner.AppID, owner.UserID, owner.CredentialID, id))
}

// 先登记再交付响应编号。重复的流式快照只能更新同一笔请求，不能改写归属。
func (r *Repository) SaveAIResponseRoute(ctx context.Context, d *aigateway.ResponseRoute) error {
	tag, err := r.pool.Exec(ctx, `INSERT INTO ai_gateway_responses AS existing
        (appid,user_id,credential_id,response_id,config_id,model,upstream,request_no,input_estimate,context_tokens,output_ids,pending,next_poll)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,COALESCE($11::text[],'{}'),$12,now()+interval '10 seconds')
        ON CONFLICT (appid,user_id,credential_id,response_id) DO UPDATE SET
        context_tokens=greatest(existing.context_tokens,excluded.context_tokens),
        output_ids=ARRAY(SELECT DISTINCT item FROM unnest(existing.output_ids || excluded.output_ids) AS item),
        pending=existing.pending AND excluded.pending
        WHERE existing.request_no=excluded.request_no AND existing.config_id=excluded.config_id`,
		d.AppID, d.UserID, d.CredentialID, d.ID, d.ConfigID, d.Model, d.Upstream, d.RequestNo, d.InputEstimate, d.ContextTokens, d.OutputIDs, d.Pending)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrAIGatewayRequestNotFound
	}
	return err
}

func (r *Repository) DeleteAIResponseRoute(ctx context.Context, d *aigateway.ResponseRoute) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM ai_gateway_responses WHERE appid=$1 AND user_id=$2 AND credential_id=$3 AND response_id=$4 AND request_no=$5`, d.AppID, d.UserID, d.CredentialID, d.ID, d.RequestNo)
	return err
}

// 多实例按批领取待结算的后台响应。下一次查询的时间也是进程退出后的接管时间。
func (r *Repository) ClaimAIResponses(ctx context.Context) ([]*aigateway.ResponseRoute, error) {
	rows, err := r.pool.Query(ctx, `UPDATE ai_gateway_responses SET next_poll=now()+interval '30 seconds'
        WHERE (config_id,response_id) IN (SELECT config_id,response_id FROM ai_gateway_responses
            WHERE pending AND next_poll<=now() ORDER BY next_poll LIMIT 16 FOR UPDATE SKIP LOCKED)
        RETURNING `+responseRouteFields)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var routes []*aigateway.ResponseRoute
	for rows.Next() {
		d, err := scanResponseRoute(rows)
		if err != nil {
			return nil, err
		}
		routes = append(routes, d)
	}
	return routes, rows.Err()
}

func (r *Repository) SweepAIResponses(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM ai_gateway_responses WHERE NOT pending AND expires_at<=now()`)
	return err
}

func (r *Repository) TouchAIResponseConversation(ctx context.Context, d *aigateway.ResponseRoute, tokens int64, appendItems bool) error {
	_, err := r.pool.Exec(ctx, `UPDATE ai_gateway_responses SET expires_at=now()+interval '30 days',
        context_tokens=CASE WHEN $7 THEN context_tokens+$6 ELSE $6 END
        WHERE appid=$1 AND user_id=$2 AND credential_id=$3 AND response_id=$4 AND request_no=$5`, d.AppID, d.UserID, d.CredentialID, d.ID, d.RequestNo, tokens, appendItems)
	return err
}

func (r *Repository) FinishAIResponseTrace(ctx context.Context, requestNo, status string) error {
	_, err := r.pool.Exec(ctx, `UPDATE ai_gateway_requests SET finish_reason=$2 WHERE request_no=$1 AND status <> 'reserved'`, requestNo, status)
	return err
}

// 只有上游已返回的条目才能在后续请求中用 item_reference 引用。
func (r *Repository) UpdateAIResponseItems(ctx context.Context, d *aigateway.ResponseRoute, ids []string, remove string) error {
	if len(ids) == 0 && remove == "" {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE ai_gateway_responses SET output_ids=ARRAY(
            SELECT DISTINCT item FROM unnest(output_ids || COALESCE($6::text[],'{}')) AS item WHERE item<>$7)
        WHERE appid=$1 AND user_id=$2 AND credential_id=$3 AND response_id=$4 AND request_no=$5`,
		d.AppID, d.UserID, d.CredentialID, d.ID, d.RequestNo, ids, remove)
	return err
}
