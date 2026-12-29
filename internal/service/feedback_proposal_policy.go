package service

import (
	"context"
	"errors"
	"net/http"

	admindomain "aegis/internal/domain/admin"
	apperrors "aegis/pkg/errors"
	"github.com/jackc/pgx/v5"
)

// ProposalPolicy 在同一应用范围内读取或更新提议提交开关。next 为空时只读取。
func (s *TicketService) ProposalPolicy(ctx context.Context, access *admindomain.AccessContext, appID int64, next *bool) (bool, error) {
	if access == nil {
		return false, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if appID <= 0 {
		return false, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	if !access.MCPKey.AllowsApp(appID) || (!s.can(ctx, access, PermTicketManage, &appID) &&
		(next != nil || !s.can(ctx, access, PermTicketRead, &appID))) {
		return false, apperrors.New(40311, http.StatusForbidden, "无权操作该应用的新功能提议设置")
	}
	var enabled bool
	var err error
	if next == nil {
		enabled, err = s.pg.ProposalSubmissionEnabled(ctx, appID)
	} else {
		enabled, err = s.pg.SetProposalSubmissionEnabled(ctx, appID, *next)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, apperrors.New(40400, http.StatusNotFound, "应用不存在")
	}
	return enabled, err
}
