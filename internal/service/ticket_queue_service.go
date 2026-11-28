package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"

	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
)

// 工单排队（docs/ticket-queue.md）。纯规则在 domain/ticket/queue.go，存取在 ticket_queue_repository.go。
//
// 入口：
//   - 建单（create）：策略覆盖这种类型时不再按处理组立即派人，而是按提单人当前持有的会员档位定级入队；
//     队列满了拒收。
//   - 改策略：开启时把已在待受理、无人认领的单补进队列；按新的通道与提前量重算全部在排单的排序键。
//   - 用户查看自己的反馈：在排的单按他此刻的档位重新定级（刚开通会员的人立刻换到会员通道，原入队时刻不变）。
//   - 处理人「领取下一张」、管理员置顶、自动派单（worker 每 30 秒一轮 + 建单后立刻一轮）。
//
// 出队不需要这里记：触发器在受理人落上或状态离开「待受理」时写 queue_left_at。

const (
	errCodeTicketQueueFull  = 42961 // 429 排队人数已满
	errCodeTicketQueueEmpty = 40469 // 404 队列里没有可领取的单
	ticketQueueRerankLimit  = 5000
	ticketQueueDispatchMax  = 200 // 一轮里一个应用最多派多少张
	ticketQueueSystemActor  = "排队系统"
)

// ─────────────── 策略 ───────────────

// TicketQueuePolicy 读应用的排队策略（没有配置时返回推荐默认值，未开启），通道回填档位当前名称。
func (s *TicketService) TicketQueuePolicy(ctx context.Context, access *admindomain.AccessContext, appID int64) (*ticketdomain.QueuePolicy, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if appID <= 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	scoped := &appID
	if !s.can(ctx, access, PermTicketRead, scoped) && !s.can(ctx, access, PermTicketManage, scoped) {
		return nil, apperrors.New(40311, http.StatusForbidden, "无权查看该应用的排队策略")
	}
	policy, err := s.pg.GetTicketQueuePolicy(ctx, appID)
	if err != nil {
		return nil, err
	}
	s.fillQueueTierNames(ctx, policy)
	return policy, nil
}

// SaveTicketQueuePolicy 修改应用的排队策略（ticket:manage），随后补队、重排。
func (s *TicketService) SaveTicketQueuePolicy(ctx context.Context, access *admindomain.AccessContext, policy ticketdomain.QueuePolicy) (*ticketdomain.QueuePolicy, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if policy.AppID <= 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	if !s.can(ctx, access, PermTicketManage, &policy.AppID) {
		return nil, apperrors.New(40311, http.StatusForbidden, "修改排队策略需要该应用的「工单配置」权限")
	}
	normalized, err := ticketdomain.NormalizeQueuePolicy(policy)
	if err != nil {
		return nil, mapTicketQueueError(err)
	}
	// 通道只能挂本应用的档位
	if len(normalized.Levels) > 0 {
		tiers, err := s.pg.ListVipTierBriefs(ctx, normalized.AppID)
		if err != nil {
			return nil, err
		}
		for _, level := range normalized.Levels {
			if _, ok := tiers[level.TierID]; !ok {
				return nil, apperrors.New(40000, http.StatusBadRequest, "会员通道里有不属于该应用的档位")
			}
		}
	}
	saved, err := s.pg.SaveTicketQueuePolicy(ctx, normalized, nullableAdmin(access.AdminID), adminDisplayName(access))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, apperrors.New(40400, http.StatusNotFound, "应用不存在")
		}
		return nil, err
	}
	if saved.Enabled {
		if _, err := s.pg.BackfillTicketQueue(ctx, saved.AppID, saved.Kinds); err != nil {
			return nil, err
		}
		if err := s.rerankQueue(ctx, *saved); err != nil {
			return nil, err
		}
		if saved.AutoDispatch {
			s.dispatchApp(ctx, *saved)
		}
	}
	s.fillQueueTierNames(ctx, saved)
	return saved, nil
}

func mapTicketQueueError(err error) error {
	var policyErr *ticketdomain.QueuePolicyError
	if errors.As(err, &policyErr) {
		return apperrors.New(40000, http.StatusBadRequest, policyErr.Message)
	}
	return err
}

func (s *TicketService) fillQueueTierNames(ctx context.Context, policy *ticketdomain.QueuePolicy) {
	if policy == nil || len(policy.Levels) == 0 {
		return
	}
	tiers, err := s.pg.ListVipTierBriefs(ctx, policy.AppID)
	if err != nil {
		return
	}
	for i := range policy.Levels {
		policy.Levels[i].TierName = tiers[policy.Levels[i].TierID].Name
	}
}

// activeQueuePolicy 覆盖这种类型的已开启策略；没开、没覆盖或读失败时返回 nil（读失败不挡建单）。
func (s *TicketService) activeQueuePolicy(ctx context.Context, appID int64, kind string) *ticketdomain.QueuePolicy {
	if appID <= 0 {
		return nil
	}
	policy, err := s.pg.GetTicketQueuePolicy(ctx, appID)
	if err != nil {
		s.log.Warn("读取排队策略失败", zap.Int64("appid", appID), zap.Error(err))
		return nil
	}
	if !policy.Covers(kind) {
		return nil
	}
	return policy
}

// ─────────────── 定级与入队 ───────────────

// heldQueueTiers 提单人此刻持有的会员档位。管理员提的单、取不到会员信息时都按普通通道。
func (s *TicketService) heldQueueTiers(ctx context.Context, appID int64, userID *int64) ([]int64, map[int64]string) {
	if userID == nil || *userID <= 0 {
		return nil, nil
	}
	holdings, err := s.pg.GetVipHoldings(ctx, appID, *userID)
	if err != nil {
		s.log.Debug("排队定级读取会员档位失败", zap.Int64("user_id", *userID), zap.Error(err))
		return nil, nil
	}
	ids := make([]int64, 0, len(holdings.Tiers))
	names := make(map[int64]string, len(holdings.Tiers))
	for _, tier := range holdings.Tiers {
		ids = append(ids, tier.ID)
		names[tier.ID] = tier.Name
	}
	return ids, names
}

// checkQueueCapacity 队列满了拒收新单。
func (s *TicketService) checkQueueCapacity(ctx context.Context, policy *ticketdomain.QueuePolicy, kind string) error {
	if policy == nil || policy.MaxLength <= 0 {
		return nil
	}
	length, err := s.pg.CountTicketQueue(ctx, policy.AppID, kind)
	if err != nil {
		return err
	}
	if length >= int64(policy.MaxLength) {
		return apperrors.New(errCodeTicketQueueFull, http.StatusTooManyRequests, "当前排队人数已满，请稍后再提交")
	}
	return nil
}

// enqueueTicket 新单定级入队，时间线记一条。失败只记日志：单子已经建好，最多是不在队列里，
// 处理人照样能在收件箱看到并处理。
func (s *TicketService) enqueueTicket(ctx context.Context, item *ticketdomain.Ticket, policy *ticketdomain.QueuePolicy) {
	if item == nil || policy == nil {
		return
	}
	held, names := s.heldQueueTiers(ctx, item.AppID, item.RequesterUserID)
	queuedAt := item.CreatedAt
	if queuedAt.IsZero() {
		queuedAt = timeutil.Now()
	}
	placement := policy.Place(held, names, item.Priority, queuedAt)
	if err := s.pg.SetTicketQueuePlacement(ctx, item.ID, queuedAt, placement); err != nil {
		s.log.Warn("工单入队失败", zap.Int64("ticket_id", item.ID), zap.Error(err))
		return
	}
	summary := "进入排队：" + placement.Label
	_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
		TicketID: item.ID, Event: ticketdomain.EventQueued, ActorType: "system", ActorName: ticketQueueSystemActor,
		ToValue: placement.Label, Summary: summary,
		Metadata: map[string]any{"tierId": placement.TierID, "boostMinutes": placement.BoostMinutes, "rank": placement.Rank},
	})
	if policy.AutoDispatch {
		s.dispatchApp(context.WithoutCancel(ctx), *policy)
	}
}

// rerankQueue 按当前策略重算应用里全部在排单的排序键：记过档位的按记录的档位算，
// 补进来的（没定过级）现查提单人的会员档位。
func (s *TicketService) rerankQueue(ctx context.Context, policy ticketdomain.QueuePolicy) error {
	rows, err := s.pg.ListTicketQueueForRerank(ctx, policy.AppID, ticketQueueRerankLimit)
	if err != nil {
		return err
	}
	tierNames := map[int64]string{}
	if briefs, err := s.pg.ListVipTierBriefs(ctx, policy.AppID); err == nil {
		for id, brief := range briefs {
			tierNames[id] = brief.Name
		}
	}
	for _, row := range rows {
		if !slices.Contains(policy.Kinds, row.Kind) {
			continue
		}
		var placement ticketdomain.QueuePlacement
		if row.Level == "" && row.TierID == nil {
			held, names := s.heldQueueTiers(ctx, policy.AppID, row.RequesterUserID)
			placement = policy.Place(held, names, row.Priority, row.QueuedAt)
		} else {
			tierID := int64(0)
			if row.TierID != nil {
				tierID = *row.TierID
			}
			placement = policy.LevelOf(tierID, tierNames, row.Priority, row.QueuedAt)
		}
		if err := s.pg.SetTicketQueuePlacement(ctx, row.ID, row.QueuedAt, placement); err != nil {
			return err
		}
	}
	return nil
}

// refreshQueuePlacement 在排的单按提单人此刻的档位重新定级（入队时刻不变）。返回是否换了通道。
func (s *TicketService) refreshQueuePlacement(ctx context.Context, item *ticketdomain.Ticket, policy *ticketdomain.QueuePolicy, spot *pgrepo.TicketQueueSpot) bool {
	if item == nil || policy == nil || spot == nil || !spot.Waiting || spot.QueuedAt == nil {
		return false
	}
	held, names := s.heldQueueTiers(ctx, item.AppID, item.RequesterUserID)
	placement := policy.Place(held, names, item.Priority, *spot.QueuedAt)
	current := int64(0)
	if spot.TierID != nil {
		current = *spot.TierID
	}
	if placement.TierID == current && placement.Label == spot.Level {
		return false
	}
	if err := s.pg.SetTicketQueuePlacement(ctx, item.ID, *spot.QueuedAt, placement); err != nil {
		s.log.Warn("排队重新定级失败", zap.Int64("ticket_id", item.ID), zap.Error(err))
		return false
	}
	_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
		TicketID: item.ID, Event: ticketdomain.EventQueued, ActorType: "system", ActorName: ticketQueueSystemActor,
		FromValue: spot.Level, ToValue: placement.Label, Summary: "排队通道调整为：" + placement.Label,
	})
	return true
}

// ─────────────── 状态 ───────────────

// queueStatus 一张单的排队情况；没入过队、或策略已关闭 / 不再覆盖这种类型时返回 nil。
// refresh=true 时先按提单人此刻的档位重新定级（用户自己查看时）。
func (s *TicketService) queueStatus(ctx context.Context, item *ticketdomain.Ticket, refresh bool) *ticketdomain.QueueStatus {
	if item == nil {
		return nil
	}
	policy := s.activeQueuePolicy(ctx, item.AppID, item.Kind)
	if policy == nil {
		return nil
	}
	spot, err := s.pg.GetTicketQueueSpot(ctx, item.ID)
	if err != nil || spot == nil {
		return nil
	}
	if refresh && s.refreshQueuePlacement(ctx, item, policy, spot) {
		if again, err := s.pg.GetTicketQueueSpot(ctx, item.ID); err == nil && again != nil {
			spot = again
		}
	}
	return s.buildQueueStatus(ctx, item, policy, spot)
}

func (s *TicketService) buildQueueStatus(ctx context.Context, item *ticketdomain.Ticket, policy *ticketdomain.QueuePolicy, spot *pgrepo.TicketQueueSpot) *ticketdomain.QueueStatus {
	now := timeutil.Now()
	status := &ticketdomain.QueueStatus{
		Level:    spot.Level,
		Priority: spot.TierID != nil && *spot.TierID > 0,
		Pinned:   spot.Pinned,
		QueuedAt: spot.QueuedAt,
		LeftAt:   spot.LeftAt,
		Notice:   policy.Notice,
	}
	if status.Level == "" {
		status.Level = policy.BaseLabel
	}
	if spot.QueuedAt != nil {
		end := now
		if !spot.Waiting && spot.LeftAt != nil {
			end = *spot.LeftAt
		}
		status.WaitedMinutes = int(end.Sub(*spot.QueuedAt).Minutes())
		if status.WaitedMinutes < 0 {
			status.WaitedMinutes = 0
		}
	}
	if !spot.Waiting {
		// 出过队又被别的路径处理完的单：只有还没结论时才说「有人在处理」，结了就不再显示排队信息
		if ticketdomain.IsFinished(item.Status) {
			return nil
		}
		status.State = ticketdomain.QueueStateServing
		status.Text = ticketdomain.QueueStatusText(*status, policy.ShowPosition)
		return status
	}
	status.State = ticketdomain.QueueStateQueued
	status.Ahead = spot.Ahead
	status.Length = spot.Length
	if policy.ShowPosition {
		status.Position = spot.Ahead + 1
	}
	if policy.ShowEstimate {
		served, _, err := s.pg.TicketQueueThroughput(ctx, item.AppID, item.Kind, now.Add(-ticketdomain.QueueThroughputWindow))
		if err == nil {
			status.EstimatedMinutes = ticketdomain.QueueEstimate(spot.Ahead, served, ticketdomain.QueueThroughputWindow)
		}
	}
	status.Text = ticketdomain.QueueStatusText(*status, policy.ShowPosition)
	if !policy.ShowPosition {
		status.Ahead = 0
		status.Length = 0
	}
	return status
}

// queuePositions 列表页一次带出在排单的名次（只对开启了排队的应用）。
func (s *TicketService) queuePositions(ctx context.Context, items []ticketdomain.Ticket) map[int64]int64 {
	ids := make([]int64, 0, len(items))
	for i := range items {
		if items[i].Status == ticketdomain.StatusOpen && items[i].AssigneeAdminID == nil {
			ids = append(ids, items[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	positions, err := s.pg.TicketQueuePositions(ctx, ids)
	if err != nil {
		return nil
	}
	return positions
}

// ─────────────── 管理端：队列视图 / 领取 / 置顶 / 派单 ───────────────

// TicketQueue 一个应用 + 类型的队列：概览、按处理顺序的在排单、可派单的处理人与负载。
func (s *TicketService) TicketQueue(ctx context.Context, access *admindomain.AccessContext, appID int64, kind string, limit int) (*ticketdomain.QueueOverview, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if appID <= 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	kind = normalizeTicketKind(kind)
	if kind == "" {
		kind = ticketdomain.KindFeedback
	}
	scope, err := s.ResolveScope(ctx, access)
	if err != nil {
		return nil, err
	}
	agents, err := s.pg.ListTicketQueueAgents(ctx, appID)
	if err != nil {
		return nil, err
	}
	// 没有该应用的查看权限时，只有在该应用（或平台级）处理组里的人能看：别的应用的组员看不到这里的排队计数
	if !scope.All && !slices.Contains(scope.AppIDs, appID) &&
		!slices.ContainsFunc(agents, func(agent pgrepo.QueueAgentRow) bool { return agent.AdminID == access.AdminID }) {
		return nil, apperrors.New(40311, http.StatusForbidden, "无权查看该应用的队列")
	}
	policy, err := s.pg.GetTicketQueuePolicy(ctx, appID)
	if err != nil {
		return nil, err
	}
	s.fillQueueTierNames(ctx, policy)
	overview := &ticketdomain.QueueOverview{
		AppID: appID, Kind: kind, Policy: *policy, Enabled: policy.Covers(kind),
		ByLevel: []ticketdomain.QueueLevelCount{}, Items: []ticketdomain.QueueTicket{}, Agents: []ticketdomain.QueueAgent{},
	}
	now := timeutil.Now()
	if overview.Length, err = s.pg.CountTicketQueue(ctx, appID, kind); err != nil {
		return nil, err
	}
	byLevel, oldest, err := s.pg.TicketQueueLevelCounts(ctx, appID, kind)
	if err != nil {
		return nil, err
	}
	overview.ByLevel = byLevel
	if oldest != nil {
		overview.OldestWaitMinutes = int(now.Sub(*oldest).Minutes())
	}
	served, avg, err := s.pg.TicketQueueThroughput(ctx, appID, kind, now.Add(-ticketdomain.QueueThroughputWindow))
	if err != nil {
		return nil, err
	}
	overview.Served24h = served
	overview.AvgWaitMinutes24h = int(avg / 60)
	overview.EstimatedMinutes = ticketdomain.QueueEstimate(overview.Length, served, ticketdomain.QueueThroughputWindow)
	if overview.Items, err = s.pg.ListTicketQueue(ctx, appID, kind, scope, limit); err != nil {
		return nil, err
	}
	for _, agent := range agents {
		item := agent.QueueAgent
		item.Capacity = policy.AgentCapacity
		overview.Agents = append(overview.Agents, item)
	}
	return overview, nil
}

// ClaimQueuedTicket 处理人「领取下一张」：按处理顺序把第一张自己能处理的单交给自己。
// 有该应用回复权限的人领全队列；只是处理组成员的，只领挂在自己组里的单。
func (s *TicketService) ClaimQueuedTicket(ctx context.Context, access *admindomain.AccessContext, appID int64, kind string) (*ticketdomain.Ticket, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if appID <= 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	kind = normalizeTicketKind(kind)
	if kind == "" {
		kind = ticketdomain.KindFeedback
	}
	appWide := s.can(ctx, access, PermTicketReply, &appID)
	var groupIDs []int64
	if !appWide {
		ids, err := s.pg.ListTicketGroupIDsForAdmin(ctx, access.AdminID)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, apperrors.New(40311, http.StatusForbidden, "无权领取该应用的单")
		}
		groupIDs = ids
	}
	heads, err := s.pg.TicketQueueHeads(ctx, appID, kind, groupIDs, !appWide, 20)
	if err != nil {
		return nil, err
	}
	for _, head := range heads {
		taken, err := s.pg.TakeQueuedTicket(ctx, head.ID, access.AdminID)
		if err != nil {
			return nil, err
		}
		if !taken {
			continue // 被别人抢先领走，换下一张
		}
		adminID := access.AdminID
		_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
			TicketID: head.ID, Event: ticketdomain.EventQueueClaimed, ActorType: "admin", ActorID: &adminID,
			ActorName: adminDisplayName(access), ToValue: int64PtrString(&adminID), Summary: "从队列领取",
		})
		item, err := s.pg.GetTicketByID(ctx, head.ID)
		if err != nil {
			return nil, err
		}
		s.emitTicketEventAs(ctx, item, ticketEventAssigned, ticketActor{AdminID: &adminID}, map[string]any{
			"assignedBy": adminDisplayName(access), "reason": "从队列领取",
		})
		return item, nil
	}
	return nil, apperrors.New(errCodeTicketQueueEmpty, http.StatusNotFound, "队列里没有可领取的单")
}

// PinQueuedTicket 置顶 / 取消置顶一张在排的单（ticket:assign）。
func (s *TicketService) PinQueuedTicket(ctx context.Context, access *admindomain.AccessContext, ticketID int64, pinned bool) (*ticketdomain.QueueStatus, error) {
	item, _, actions, err := s.requireTicketAccess(ctx, access, ticketID)
	if err != nil {
		return nil, err
	}
	if !actions.Assign {
		return nil, apperrors.New(40311, http.StatusForbidden, "无权调整该单的排队")
	}
	changed, err := s.pg.SetTicketQueuePinned(ctx, ticketID, pinned)
	if err != nil {
		return nil, err
	}
	if !changed {
		return nil, apperrors.New(40900, http.StatusConflict, "这张单已不在队列里")
	}
	adminID := access.AdminID
	event, summary := ticketdomain.EventQueuePinned, "在队列中置顶"
	if !pinned {
		event, summary = ticketdomain.EventQueueUnpinned, "取消队列置顶"
	}
	_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
		TicketID: ticketID, Event: event, ActorType: "admin", ActorID: &adminID,
		ActorName: adminDisplayName(access), Summary: summary,
	})
	status := s.queueStatus(ctx, item, false)
	if status == nil {
		return &ticketdomain.QueueStatus{State: ticketdomain.QueueStateQueued, Pinned: pinned}, nil
	}
	return status, nil
}

// DispatchTicketQueue 立刻按策略给这个应用派一轮单（ticket:assign），返回派出的张数。
func (s *TicketService) DispatchTicketQueue(ctx context.Context, access *admindomain.AccessContext, appID int64) (int, error) {
	if access == nil {
		return 0, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if appID <= 0 {
		return 0, apperrors.New(40000, http.StatusBadRequest, "请指定应用")
	}
	if !s.can(ctx, access, PermTicketAssign, &appID) {
		return 0, apperrors.New(40311, http.StatusForbidden, "派单需要该应用的「指派」权限")
	}
	policy, err := s.pg.GetTicketQueuePolicy(ctx, appID)
	if err != nil {
		return 0, err
	}
	if !policy.Enabled {
		return 0, apperrors.New(40900, http.StatusConflict, "该应用没有开启排队")
	}
	return s.dispatchApp(ctx, *policy), nil
}

// RunQueueDispatch worker 巡检：给开启了自动派单的应用各派一轮。
func (s *TicketService) RunQueueDispatch(ctx context.Context) (int, error) {
	policies, err := s.pg.ListEnabledTicketQueuePolicies(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, policy := range policies {
		if !policy.AutoDispatch {
			continue
		}
		total += s.dispatchApp(ctx, policy)
	}
	return total, nil
}

// dispatchApp 按处理顺序把在排单派给手上未结单少于上限、且负载最低的处理人：
// 挂了处理组的单只派给该组成员；没挂组的派给应用下任一处理组的成员。
func (s *TicketService) dispatchApp(ctx context.Context, policy ticketdomain.QueuePolicy) int {
	agents, err := s.pg.ListTicketQueueAgents(ctx, policy.AppID)
	if err != nil {
		s.log.Warn("派单读取处理人失败", zap.Int64("appid", policy.AppID), zap.Error(err))
		return 0
	}
	capacity := int64(policy.AgentCapacity)
	if capacity <= 0 {
		capacity = 5
	}
	free := func() bool {
		for _, agent := range agents {
			if agent.Active < capacity {
				return true
			}
		}
		return false
	}
	dispatched := 0
	for _, kind := range policy.Kinds {
		if !free() || dispatched >= ticketQueueDispatchMax {
			break
		}
		heads, err := s.pg.TicketQueueHeads(ctx, policy.AppID, kind, nil, false, ticketQueueDispatchMax)
		if err != nil {
			s.log.Warn("派单读取队首失败", zap.Int64("appid", policy.AppID), zap.Error(err))
			continue
		}
		for _, head := range heads {
			if dispatched >= ticketQueueDispatchMax || !free() {
				break
			}
			pick := -1
			for i, agent := range agents {
				if agent.Active >= capacity {
					continue
				}
				if head.GroupID != nil && !slices.Contains(agent.GroupIDs, *head.GroupID) {
					continue
				}
				if pick < 0 || agent.Active < agents[pick].Active {
					pick = i
				}
			}
			if pick < 0 {
				continue // 这张挂的组里没人有空，看下一张
			}
			agentID := agents[pick].AdminID
			taken, err := s.pg.TakeQueuedTicket(ctx, head.ID, agentID)
			if err != nil {
				s.log.Warn("自动派单失败", zap.Int64("ticket_id", head.ID), zap.Error(err))
				continue
			}
			if !taken {
				continue
			}
			agents[pick].Active++
			dispatched++
			_ = s.pg.AddTicketEvent(ctx, ticketdomain.Event{
				TicketID: head.ID, Event: ticketdomain.EventDispatched, ActorType: "system", ActorName: ticketQueueSystemActor,
				ToValue: int64PtrString(&agentID), Summary: "自动派单给 " + agents[pick].DisplayName,
			})
			if item, err := s.pg.GetTicketByID(ctx, head.ID); err == nil && item != nil {
				s.emitTicketEvent(ctx, item, ticketEventAssigned, map[string]any{
					"assignedBy": ticketQueueSystemActor, "reason": "自动派单",
				})
			}
		}
	}
	return dispatched
}

// ─────────────── 用户端 ───────────────

// FeedbackQueueSnapshot 提交反馈前看一眼队列：开没开、排了多少、自己在哪个通道、现在提交大约等多久。
func (s *TicketService) FeedbackQueueSnapshot(ctx context.Context, session *authdomain.Session) (*ticketdomain.QueueSnapshot, error) {
	if session == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "用户未认证")
	}
	snapshot := &ticketdomain.QueueSnapshot{Channels: []ticketdomain.QueueChannel{}}
	policy := s.activeQueuePolicy(ctx, session.AppID, ticketdomain.KindFeedback)
	if policy == nil {
		return snapshot, nil
	}
	snapshot.Enabled = true
	snapshot.Mode = policy.Mode
	snapshot.Notice = policy.Notice
	length, err := s.pg.CountTicketQueue(ctx, session.AppID, ticketdomain.KindFeedback)
	if err != nil {
		return nil, err
	}
	if policy.ShowPosition {
		snapshot.Length = length
	}
	snapshot.Full = policy.MaxLength > 0 && length >= int64(policy.MaxLength)
	userID := session.UserID
	held, names := s.heldQueueTiers(ctx, session.AppID, &userID)
	placement := policy.Place(held, names, ticketdomain.PriorityNormal, timeutil.Now())
	snapshot.Level = placement.Label
	snapshot.Priority = placement.Priority
	if policy.ShowEstimate {
		now := timeutil.Now()
		served, _, err := s.pg.TicketQueueThroughput(ctx, session.AppID, ticketdomain.KindFeedback, now.Add(-ticketdomain.QueueThroughputWindow))
		if err == nil {
			// 新提交的单前面有几位：按他的通道粗算（严格分级时高于他的档位都在前面，这里取保守值 = 全队列）
			snapshot.EstimatedMinutes = ticketdomain.QueueEstimate(length, served, ticketdomain.QueueThroughputWindow)
		}
	}
	tierNames := map[int64]string{}
	if briefs, err := s.pg.ListVipTierBriefs(ctx, session.AppID); err == nil {
		for id, brief := range briefs {
			tierNames[id] = brief.Name
		}
	}
	for _, level := range policy.Levels {
		label := strings.TrimSpace(level.Label)
		if label == "" {
			label = tierNames[level.TierID]
		}
		channel := ticketdomain.QueueChannel{
			TierID: level.TierID, Label: label, TierName: tierNames[level.TierID],
			Current: placement.TierID == level.TierID,
		}
		if policy.Mode == ticketdomain.QueueModeWeighted {
			channel.BoostMinutes = level.BoostMinutes
		}
		snapshot.Channels = append(snapshot.Channels, channel)
	}
	return snapshot, nil
}

// FeedbackQueueStatus 本人一条反馈的排队情况（客户端轮询用）。没在排队时 state 为空。
func (s *TicketService) FeedbackQueueStatus(ctx context.Context, session *authdomain.Session, feedbackID int64) (*ticketdomain.QueueStatus, error) {
	item, err := s.requireUserFeedback(ctx, session, feedbackID)
	if err != nil {
		return nil, err
	}
	status := s.queueStatus(ctx, item, true)
	if status == nil {
		return &ticketdomain.QueueStatus{}, nil
	}
	return status, nil
}
