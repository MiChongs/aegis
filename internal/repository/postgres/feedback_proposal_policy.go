package postgres

import (
	"context"
	"errors"
)

var ErrProposalSubmissionPaused = errors.New("暂时停止接收新功能提议")

func (r *Repository) ProposalSubmissionEnabled(ctx context.Context, appID int64) (bool, error) {
	var enabled bool
	err := r.pool.QueryRow(ctx, "SELECT proposal_submission_enabled FROM apps WHERE id = $1", appID).Scan(&enabled)
	return enabled, err
}

func (r *Repository) SetProposalSubmissionEnabled(ctx context.Context, appID int64, enabled bool) (bool, error) {
	var saved bool
	err := r.pool.QueryRow(ctx, "UPDATE apps SET proposal_submission_enabled = $2 WHERE id = $1 RETURNING proposal_submission_enabled", appID, enabled).Scan(&saved)
	return saved, err
}
