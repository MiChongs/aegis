package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	ticketdomain "aegis/internal/domain/ticket"

	"github.com/jackc/pgx/v5"
)

// 新功能提议的评论（docs/feedback-proposals.md「评论」）。
//
// 赞数与举报数每次从各自的表里数（与票数同一个做法），账号注销后它的赞随之删除，计数不会对不上。
// 评论配图沿用 ticket_attachments：上传时三个归属都为空，发评论时在同一事务里挂到 comment_id 上。

// proposalCommentColumns 评论一行：作者此刻的昵称与头像引用、应用名、赞数、举报数、当前用户是否点过赞（$1）。
const proposalCommentColumns = `pc.id, pc.ticket_id, pc.appid, pc.author_type, pc.user_id, pc.admin_id,
	CASE WHEN pc.author_type = 'admin' THEN COALESCE(NULLIF(aa.display_name, ''), aa.account, '')
		ELSE COALESCE(NULLIF(up.nickname, ''), u.account, '') END,
	COALESCE(up.avatar, ''), COALESCE(up.email, ''), COALESCE(u.account, ''),
	COALESCE(ap.name, ''), pc.content,
	(SELECT COUNT(*) FROM feedback_proposal_comment_likes l WHERE l.comment_id = pc.id),
	EXISTS (SELECT 1 FROM feedback_proposal_comment_likes ml WHERE ml.comment_id = pc.id AND ml.user_id = $1),
	(SELECT COUNT(*) FROM feedback_proposal_comment_reports rp WHERE rp.comment_id = pc.id),
	pc.created_at, COALESCE(q.id, 0),
	CASE WHEN q.author_type = 'admin' THEN COALESCE(ap.name, '') ELSE COALESCE(NULLIF(qup.nickname, ''), qu.account, '') END,
	COALESCE(LEFT(q.content, 160), ''), (SELECT COUNT(*) FROM ticket_attachments qa WHERE qa.comment_id = q.id)`

const proposalCommentJoins = ` FROM feedback_proposal_comments pc
	LEFT JOIN feedback_proposal_comments q ON q.id = pc.quote_id AND q.ticket_id = pc.ticket_id AND q.appid = pc.appid
	LEFT JOIN users qu ON qu.id = q.user_id
	LEFT JOIN user_profiles qup ON qup.user_id = q.user_id
	LEFT JOIN users u ON u.id = pc.user_id
	LEFT JOIN user_profiles up ON up.user_id = pc.user_id
	LEFT JOIN admin_accounts aa ON aa.id = pc.admin_id
	LEFT JOIN apps ap ON ap.id = pc.appid`

// proposalCommentCountSQL 一条提议的评论数（%s 是提议工单 ID 的列，例如 t.id）。
const proposalCommentCountSQL = `(SELECT COUNT(*) FROM feedback_proposal_comments cc WHERE cc.ticket_id = %s)`

func scanProposalComment(row pgx.Row) (*ticketdomain.ProposalComment, error) {
	item := &ticketdomain.ProposalComment{}
	var quote ticketdomain.ProposalQuote
	if err := row.Scan(&item.ID, &item.TicketID, &item.AppID, &item.AuthorType, &item.UserID, &item.AdminID,
		&item.AuthorName, &item.AuthorRef.Raw, &item.AuthorRef.Email, &item.AuthorRef.Account,
		&item.AppName, &item.Content, &item.LikeCount, &item.Liked, &item.ReportCount, &item.CreatedAt,
		&quote.ID, &quote.AuthorName, &quote.Content, &quote.ImageCount); err != nil {
		return nil, err
	}
	if quote.ID > 0 {
		item.Quote = &quote
	}
	return item, nil
}

// ListProposalComments 一条提议的评论分页，配图一并带出。官方评论总在最前，其余按 hot（赞多的在前）或 latest。
func (r *Repository) ListProposalComments(ctx context.Context, q ticketdomain.ProposalCommentQuery) ([]ticketdomain.ProposalComment, int64, error) {
	// 计数与列表共用筛选条件；提议 ID 在计数里是 $1，在列表里是 $2（$1 是当前用户）
	reported := ""
	if q.ReportedOnly {
		reported = " AND EXISTS (SELECT 1 FROM feedback_proposal_comment_reports rr WHERE rr.comment_id = pc.id)"
	}
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*) FROM feedback_proposal_comments pc WHERE pc.ticket_id = $1"+reported,
		q.TicketID).Scan(&total); err != nil {
		return nil, 0, err
	}
	where := " WHERE pc.ticket_id = $2" + reported
	if total == 0 {
		return []ticketdomain.ProposalComment{}, 0, nil
	}
	order := " ORDER BY (pc.author_type = 'admin') DESC, "
	if q.Sort == "latest" {
		order += "pc.created_at DESC, pc.id DESC"
	} else {
		order += "(SELECT COUNT(*) FROM feedback_proposal_comment_likes ol WHERE ol.comment_id = pc.id) DESC, pc.created_at DESC, pc.id DESC"
	}
	rows, err := r.pool.Query(ctx, "SELECT "+proposalCommentColumns+proposalCommentJoins+where+order+" LIMIT $3 OFFSET $4",
		q.ViewerID, q.TicketID, q.Limit, (q.Page-1)*q.Limit)
	if err != nil {
		return nil, 0, err
	}
	items := make([]ticketdomain.ProposalComment, 0, q.Limit)
	for rows.Next() {
		item, err := scanProposalComment(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, *item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := r.attachProposalCommentImages(ctx, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetProposalComment 一条评论（带配图）；不存在时返回 nil。
func (r *Repository) GetProposalComment(ctx context.Context, commentID, viewerID int64) (*ticketdomain.ProposalComment, error) {
	item, err := scanProposalComment(r.pool.QueryRow(ctx,
		"SELECT "+proposalCommentColumns+proposalCommentJoins+" WHERE pc.id = $2", viewerID, commentID))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items := []ticketdomain.ProposalComment{*item}
	if err := r.attachProposalCommentImages(ctx, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

func (r *Repository) attachProposalCommentImages(ctx context.Context, items []ticketdomain.ProposalComment) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(items))
	index := make(map[int64]int, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
		index[items[i].ID] = i
		items[i].Images = []ticketdomain.Attachment{}
	}
	rows, err := r.pool.Query(ctx, "SELECT "+ticketAttachmentColumns+" FROM ticket_attachments WHERE comment_id = ANY($1) ORDER BY id ASC", ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		attachment, err := scanTicketAttachment(rows)
		if err != nil {
			return err
		}
		if attachment.CommentID == nil {
			continue
		}
		if i, ok := index[*attachment.CommentID]; ok {
			items[i].Images = append(items[i].Images, *attachment)
		}
	}
	return rows.Err()
}

var ErrProposalQuoteUnavailable = errors.New("引用的评论已不可用")

// CreateProposalComment 发一条评论并挂上配图，返回评论 ID。
//
// 配图只认「尚未挂到任何地方」、类型为图片、由 owner 本人上传的附件；有一个对不上就返回
// ErrTicketAttachmentUnavailable，整个事务回滚，不会出现挂了一半图的评论。
func (r *Repository) CreateProposalComment(ctx context.Context, item ticketdomain.ProposalComment, imageIDs []int64, owner ticketdomain.AttachmentOwner) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if item.QuoteID != nil {
		var source int64
		err := tx.QueryRow(ctx, `SELECT id FROM feedback_proposal_comments
			WHERE id = $1 AND ticket_id = $2 AND appid = $3 FOR KEY SHARE`, *item.QuoteID, item.TicketID, item.AppID).Scan(&source)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrProposalQuoteUnavailable
		}
		if err != nil {
			return 0, err
		}
	}
	var id int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO feedback_proposal_comments (ticket_id, appid, author_type, user_id, admin_id, content, created_at, quote_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		item.TicketID, item.AppID, item.AuthorType, item.UserID, item.AdminID, item.Content, item.CreatedAt, item.QuoteID).Scan(&id); err != nil {
		return 0, err
	}
	if ids := distinctPositiveIDs(imageIDs); len(ids) > 0 {
		tag, err := tx.Exec(ctx, `
			UPDATE ticket_attachments SET comment_id = $1
			WHERE id = ANY($2) AND ticket_id IS NULL AND message_id IS NULL AND comment_id IS NULL
			  AND kind = 'image' AND uploaded_by_type = $3 AND uploaded_by_id = $4`,
			id, ids, owner.Type, owner.ID)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != int64(len(ids)) {
			return 0, ErrTicketAttachmentUnavailable
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return id, nil
}

// DeleteProposalComment 删除一条评论，赞、举报与配图记录随之删除。返回是否删到了。
func (r *Repository) DeleteProposalComment(ctx context.Context, commentID int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM feedback_proposal_comments WHERE id = $1`, commentID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetProposalCommentLike 点赞或取消（幂等）。
func (r *Repository) SetProposalCommentLike(ctx context.Context, commentID, userID int64, liked bool) error {
	if !liked {
		_, err := r.pool.Exec(ctx, `DELETE FROM feedback_proposal_comment_likes WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
		return err
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO feedback_proposal_comment_likes (comment_id, user_id) VALUES ($1, $2)
		ON CONFLICT (comment_id, user_id) DO NOTHING`, commentID, userID)
	return err
}

// ReportProposalComment 举报一条评论；同一人重复举报只记第一次，返回这次是否新记了一条。
func (r *Repository) ReportProposalComment(ctx context.Context, commentID, userID int64, reason string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO feedback_proposal_comment_reports (comment_id, user_id, reason) VALUES ($1, $2, $3)
		ON CONFLICT (comment_id, user_id) DO NOTHING`, commentID, userID, reason)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// CountUserProposalCommentsSince 某用户自 since 起发的评论数（发评论频率限制用）。
func (r *Repository) CountUserProposalCommentsSince(ctx context.Context, userID int64, since time.Time) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM feedback_proposal_comments WHERE user_id = $1 AND created_at >= $2`, userID, since).Scan(&count)
	return count, err
}

// CountProposalComments 一条提议的评论数。
func (r *Repository) CountProposalComments(ctx context.Context, ticketID int64) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, fmt.Sprintf("SELECT %s", fmt.Sprintf(proposalCommentCountSQL, "$1")), ticketID).Scan(&count)
	return count, err
}
