package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	admindomain "aegis/internal/domain/admin"
	paymentdomain "aegis/internal/domain/payment"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 管理端事件出口（docs/mcp-events.md）：MCP 服务端按游标取「等着管理员处理」的新事件，
// 再以 MCP Events 扩展推给客户端（轮询、推送流、Webhook）。
//
// 放行口径与工作台「待处理」一致：每类事件挂一个处理权限点，按生效权限集（EffectivePermissions）算可见应用；
// 工单与反馈沿用 TicketService.ResolveScope（应用、处理组、本人相关）；组织邀请只给被邀请人。
// 密钥限定了应用时，只放行这些应用的事件。

const (
	// adminEventMaxLimit 一次最多取多少条
	adminEventMaxLimit = 200
	// adminEventMaxWait 长轮询最多等多久
	adminEventMaxWait = 30 * time.Second
	// adminEventRetention 事件保留多久
	adminEventRetention = 7 * 24 * time.Hour
	// adminEventUnfulfilledAfter 付款多久仍未履约算待处理（后台每 2 分钟自动补发一次）
	adminEventUnfulfilledAfter = 30 * time.Minute
	// adminEventRecheck 等待期间没有收到通知时多久复查一次（快照 xmin 被别的长事务压住时靠它推进）
	adminEventRecheck = time.Second
)

// 事件的放行方式
const (
	AdminEventScopeApp      = "app"
	AdminEventScopePlatform = "platform"
	AdminEventScopeSelf     = "self"
	adminEventScopeTicket   = "ticket"
)

// AdminEventType 事件目录里的一项。
type AdminEventType struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Permission 处理权限点（组织邀请为空）
	Permission string `json:"permission,omitempty"`
	// Scope app（按应用）/ platform（平台级）/ self（发给本人）
	Scope         string         `json:"scope"`
	PayloadSchema map[string]any `json:"payloadSchema"`

	scope string
}

// AdminEventRequest 一次取事件。
type AdminEventRequest struct {
	Types []string
	// App appKey 或数字应用 ID；空为全部可见应用
	App string
	// Cursor 上次返回的游标；空且 Since 为空时只返回当前位置
	Cursor string
	Since  *time.Time
	Limit  int
	// Wait 没有新事件时最多等多久
	Wait time.Duration
}

// AdminEventPage 取事件的结果。
type AdminEventPage struct {
	Events []AdminEventItem `json:"events"`
	// Cursor 这一批之后的位置
	Cursor string `json:"cursor"`
	// From 实际开始的位置（发生截断时比请求的游标靠后）
	From      *string `json:"from"`
	Truncated bool    `json:"truncated"`
	HasMore   bool    `json:"hasMore"`
}

// AdminEventItem 一条事件。
type AdminEventItem struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	OccurredAt time.Time       `json:"occurredAt"`
	Cursor     string          `json:"cursor"`
	Data       json.RawMessage `json:"data"`
}

// AdminEventService 事件出口。
type AdminEventService struct {
	log     *zap.Logger
	pg      *pgrepo.Repository
	admin   *AdminService
	tickets *TicketService
	types   []AdminEventType
	signal  *adminEventSignal

	stop     chan struct{}
	stopOnce sync.Once
}

// NewAdminEventService 创建事件出口；admin 与 tickets 用于判定放行范围。
func NewAdminEventService(log *zap.Logger, pg *pgrepo.Repository, admin *AdminService, tickets *TicketService) *AdminEventService {
	return &AdminEventService{
		log: log, pg: pg, admin: admin, tickets: tickets,
		types: adminEventTypes(), signal: newAdminEventSignal(), stop: make(chan struct{}),
	}
}

// Catalog 当前凭证能订阅的事件类型。
func (s *AdminEventService) Catalog(ctx context.Context, access *admindomain.AccessContext) ([]AdminEventType, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	resolver := s.newResolver(ctx, access)
	items := make([]AdminEventType, 0, len(s.types))
	for _, item := range s.types {
		if _, err := resolver.filter(item); err == nil {
			items = append(items, item)
		}
	}
	return items, nil
}

// Fetch 按游标取事件；Wait 大于零且暂时没有事件时长轮询。
func (s *AdminEventService) Fetch(ctx context.Context, access *admindomain.AccessContext, req AdminEventRequest) (*AdminEventPage, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	names := normalizeEventTypes(req.Types)
	if len(names) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "types 不能为空")
	}
	if len(names) > len(s.types) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "types 数量超出事件类型总数")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, adminEventMaxLimit)
	wait := min(max(req.Wait, 0), adminEventMaxWait)

	query := pgrepo.AdminEventQuery{Limit: limit, Since: req.Since}
	resolver := s.newResolver(ctx, access)
	for _, name := range names {
		item, ok := s.lookup(name)
		if !ok {
			return nil, apperrors.New(40404, http.StatusNotFound, "未知的事件类型："+name)
		}
		filter, err := resolver.filter(item)
		if err != nil {
			return nil, err
		}
		query.Filters = append(query.Filters, filter)
	}
	apps, err := s.requestApps(ctx, access, req.App)
	if err != nil {
		return nil, err
	}
	query.Apps = apps

	page := &AdminEventPage{Events: []AdminEventItem{}}
	cursor := strings.TrimSpace(req.Cursor)
	switch {
	case cursor != "":
		position, err := pgrepo.ParseAdminEventPosition(cursor)
		if err != nil {
			return nil, apperrors.New(40000, http.StatusBadRequest, err.Error())
		}
		query.After = position
		from := position.String()
		page.From = &from
	case req.Since == nil:
		// 从现在开始：只回当前位置
		batch, err := s.pg.ListAdminEvents(ctx, pgrepo.AdminEventQuery{Limit: 1})
		if err != nil {
			return nil, err
		}
		page.Cursor = pgrepo.AdminEventPosition{TxID: batch.Horizon}.String()
		return page, nil
	}

	// 位置落在已清理的范围里：从清理位置接着读，并标记中间可能漏了事件
	if watermark, prunedBefore, ok, err := s.pg.AdminEventRetention(ctx); err != nil {
		return nil, err
	} else if ok {
		truncated := cursor != "" && query.After.Less(watermark)
		if cursor == "" && req.Since != nil && req.Since.Before(prunedBefore) {
			truncated = true
		}
		if truncated {
			page.Truncated = true
			if query.After.Less(watermark) {
				query.After = watermark
			}
			from := query.After.String()
			page.From = &from
		}
	}
	// 续读时带了回放下限：游标之后、下限之前有被跳过的事件，同样标记截断
	if cursor != "" && req.Since != nil && !page.Truncated {
		skipped := query
		skipped.Since, skipped.Before, skipped.Limit = nil, req.Since, 1
		batch, err := s.pg.ListAdminEvents(ctx, skipped)
		if err != nil {
			return nil, err
		}
		if len(batch.Events) > 0 {
			page.Truncated = true
		}
	}

	deadline := time.Now().Add(wait)
	for {
		wake := s.signal.wait()
		batch, err := s.pg.ListAdminEvents(ctx, query)
		if err != nil {
			return nil, err
		}
		last := query.After
		for _, event := range batch.Events {
			last = event.Position
			page.Events = append(page.Events, AdminEventItem{
				ID:         "ae_" + strconv.FormatInt(event.Position.ID, 10),
				Name:       event.Name,
				OccurredAt: event.OccurredAt,
				Cursor:     event.Position.String(),
				Data:       event.Data,
			})
		}
		page.HasMore = batch.HasMore
		next := last
		if !batch.HasMore {
			// 快照 xmin 之前的都已读完，位置推进到 xmin，下次不再从头扫过滤掉的事件
			if horizon := (pgrepo.AdminEventPosition{TxID: batch.Horizon}); next.Less(horizon) {
				next = horizon
			}
		}
		page.Cursor = next.String()
		query.After = next
		if len(page.Events) > 0 || !time.Now().Before(deadline) {
			return page, nil
		}
		timer := time.NewTimer(min(adminEventRecheck, time.Until(deadline)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return page, nil
		case <-wake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

// Start 起后台循环：监听新事件通知、补记超时未履约的订单、清理过期事件。多实例同时跑靠事务级咨询锁，只有一个动手。
func (s *AdminEventService) Start(ctx context.Context) {
	go s.listenLoop(ctx)
	go s.maintainLoop(ctx)
}

// Stop 停止后台循环。
func (s *AdminEventService) Stop() {
	s.stopOnce.Do(func() { close(s.stop) })
}

func (s *AdminEventService) listenLoop(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("管理端事件监听异常退出", zap.Any("panic", r))
		}
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	backoff := time.Second
	for {
		started := time.Now()
		err := s.pg.ListenAdminEvents(ctx, s.signal.broadcast)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		s.log.Warn("管理端事件监听中断，稍后重连", zap.Error(err), zap.Duration("retry", backoff))
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (s *AdminEventService) maintainLoop(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("管理端事件维护异常退出", zap.Any("panic", r))
		}
	}()
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	var lastPrune time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-timer.C:
		}
		if n, err := s.pg.EmitUnfulfilledOrderEvents(ctx, paymentdomain.LegacyIntentMetaKeys(), paymentdomain.LegacyIntentTypes(),
			adminEventUnfulfilledAfter, adminEventRetention); err != nil {
			s.log.Warn("补记未履约订单事件失败", zap.Error(err))
		} else if n > 0 {
			s.log.Info("已补记未履约订单事件", zap.Int64("count", n))
		}
		if time.Since(lastPrune) >= time.Hour {
			if n, err := s.pg.PruneAdminEvents(ctx, time.Now().Add(-adminEventRetention)); err != nil {
				s.log.Warn("清理过期管理端事件失败", zap.Error(err))
			} else {
				lastPrune = time.Now()
				if n > 0 {
					s.log.Info("已清理过期管理端事件", zap.Int64("count", n))
				}
			}
		}
		timer.Reset(time.Minute)
	}
}

func (s *AdminEventService) lookup(name string) (AdminEventType, bool) {
	for _, item := range s.types {
		if item.Name == name {
			return item, true
		}
	}
	return AdminEventType{}, false
}

// requestApps 请求方限定的应用与密钥限定的应用取交集；nil 为不限。
func (s *AdminEventService) requestApps(ctx context.Context, access *admindomain.AccessContext, ref string) ([]int64, error) {
	var apps []int64
	if key := access.MCPKey; key.RestrictsApps() {
		apps = append([]int64{}, key.AppIDs...)
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return apps, nil
	}
	app, err := s.pg.GetAppByKey(ctx, ref)
	if err == nil && app == nil {
		if id, parseErr := strconv.ParseInt(ref, 10, 64); parseErr == nil && id > 0 {
			app, err = s.pg.GetAppByID(ctx, id)
		}
	}
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, apperrors.New(40402, http.StatusNotFound, "应用不存在："+ref)
	}
	if apps != nil && !slices.Contains(apps, app.ID) {
		return nil, apperrors.New(40165, http.StatusForbidden, "密钥没有授权这个应用")
	}
	return []int64{app.ID}, nil
}

// adminEventResolver 一次请求内算放行范围（生效权限集与工单范围各算一次）。
type adminEventResolver struct {
	ctx      context.Context
	service  *AdminEventService
	access   *admindomain.AccessContext
	snapshot admindomain.PermissionSnapshot

	ticketOnce  sync.Once
	ticketScope *pgrepo.AdminEventFilter
	ticketErr   error
}

func (s *AdminEventService) newResolver(ctx context.Context, access *admindomain.AccessContext) *adminEventResolver {
	resolver := &adminEventResolver{ctx: ctx, service: s, access: access}
	if s.admin != nil {
		resolver.snapshot = s.admin.EffectivePermissions(ctx, access)
	} else if access.IsSuperAdmin {
		resolver.snapshot.All = true
	}
	return resolver
}

// filter 一类事件的放行条件；没有处理权限时返回权限错误。
func (r *adminEventResolver) filter(item AdminEventType) (pgrepo.AdminEventFilter, error) {
	switch item.scope {
	case AdminEventScopeSelf:
		return pgrepo.AdminEventFilter{Name: item.Name, AdminID: r.access.AdminID}, nil
	case adminEventScopeTicket:
		base, err := r.tickets()
		if err != nil {
			return pgrepo.AdminEventFilter{}, err
		}
		filter := *base
		filter.Name = item.Name
		return filter, nil
	}
	kind := attentionScopeApp
	if item.scope == AdminEventScopePlatform {
		kind = attentionScopePlatform
	}
	scope, ok := attentionScopeFor(r.snapshot, item.Permission, kind, nil, false)
	if !ok {
		return pgrepo.AdminEventFilter{}, apperrors.New(40311, http.StatusForbidden,
			fmt.Sprintf("没有订阅事件 %s 所需的处理权限 %s", item.Name, item.Permission))
	}
	return pgrepo.AdminEventFilter{Name: item.Name, All: scope.All, AppIDs: scope.AppIDs}, nil
}

// tickets 工单与反馈的放行条件：全部、按应用、按处理组、本人相关（与工单列表同一口径）。
func (r *adminEventResolver) tickets() (*pgrepo.AdminEventFilter, error) {
	r.ticketOnce.Do(func() {
		service := r.service.tickets
		if service == nil {
			r.ticketErr = apperrors.New(40311, http.StatusForbidden, "工单模块未启用")
			return
		}
		if key := r.access.MCPKey; key != nil && !key.AllowsAll() && !key.AllowsPermission(PermTicketRead) {
			r.ticketErr = apperrors.New(40164, http.StatusForbidden, "密钥的权限范围不包含 "+PermTicketRead)
			return
		}
		scope, err := service.ResolveScope(r.ctx, r.access)
		if err != nil {
			r.ticketErr = err
			return
		}
		filter := &pgrepo.AdminEventFilter{All: scope.All, GroupIDs: scope.GroupIDs, AdminID: scope.AdminID}
		if !scope.All && !scope.PersonalOnly {
			filter.AppIDs = scope.AppIDs
		}
		r.ticketScope = filter
	})
	return r.ticketScope, r.ticketErr
}

func normalizeEventTypes(raw []string) []string {
	var names []string
	for _, item := range raw {
		for _, name := range strings.Split(item, ",") {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// adminEventSignal 新事件提交的广播：等待方拿到当前的通道，广播时关闭它并换一个新的。
type adminEventSignal struct {
	mu sync.Mutex
	ch chan struct{}
}

func newAdminEventSignal() *adminEventSignal {
	return &adminEventSignal{ch: make(chan struct{})}
}

func (s *adminEventSignal) wait() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ch
}

func (s *adminEventSignal) broadcast() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.ch)
	s.ch = make(chan struct{})
}
