package service

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	ticketdomain "aegis/internal/domain/ticket"
	"aegis/pkg/timeutil"
)

// 等待中自动关闭（docs/tickets.md「等待中自动关闭」）：处理人回复并把意见反馈设为等待中之后，
// 提单人 PendingAutoCloseAfter 内没有回复，worker 把它关闭并通知提单人。计时起点 tickets.pending_since
// 由触发器维护（迁移 000204）：进入等待中或等待中时处理人又回复，都从那一刻重新算。

// PendingAutoCloseAfter 等待提单人回复的期限。
const PendingAutoCloseAfter = 3 * 24 * time.Hour

const ticketPendingCloseActor = "等待超时"

// RunPendingAutoClose worker 巡检：关闭一批到期的等待中反馈，返回关闭条数。
func (s *TicketService) RunPendingAutoClose(ctx context.Context, limit int) (int, error) {
	before := timeutil.Now().Add(-PendingAutoCloseAfter)
	ids, err := s.pg.ListPendingExpired(ctx, before, limit)
	if err != nil {
		return 0, err
	}
	days := int(PendingAutoCloseAfter / (24 * time.Hour))
	reason := fmt.Sprintf("等待回复超过 %d 天，系统自动关闭", days)
	closed := 0
	for _, id := range ids {
		ok, err := s.pg.ClosePendingExpired(ctx, id, before)
		if err != nil {
			s.log.Warn("等待中反馈自动关闭失败", zap.Int64("ticketId", id), zap.Error(err))
			continue
		}
		if !ok {
			continue
		}
		closed++
		_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
			TicketID: id, Event: ticketdomain.EventStatusChanged, ActorType: "system", ActorName: ticketPendingCloseActor,
			FromValue: ticketdomain.StatusPending, ToValue: ticketdomain.StatusClosed,
			Summary: fmt.Sprintf("状态 %s → %s：%s",
				ticketdomain.StatusLabel(ticketdomain.StatusPending), ticketdomain.StatusLabel(ticketdomain.StatusClosed), reason),
		})
		item, err := s.pg.GetTicketByID(ctx, id)
		if err != nil || item == nil {
			continue
		}
		s.emitTicketEvent(ctx, item, ticketEventClosed, map[string]any{"reason": reason})
	}
	return closed, nil
}
