package service

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"

	realtimedomain "aegis/internal/domain/realtime"

	"go.uber.org/zap"
)

// 在线用户列表：可按应用、关键字、地图上的地点与任一分布维度筛选。

// liveUserFilterKeys 列表接受的筛选键：各分布维度，加上国家代码与地图地点。
var liveUserFilterKeys = append(slices.Clone(liveDimensions), "countryCode", "point")

func connFilterValue(conn realtimedomain.PresenceConnection, key string) string {
	switch key {
	case "countryCode":
		return conn.CountryCode
	case "point":
		if conn.Precision == "" {
			return ""
		}
		return geoPointKey(conn.Lat, conn.Lng)
	default:
		return dimensionValue(conn, key)
	}
}

func matchesFilter(conn realtimedomain.PresenceConnection, filter map[string]string) bool {
	for key, want := range filter {
		if connFilterValue(conn, key) != want {
			return false
		}
	}
	return true
}

func (s *liveSubscriber) handleUsers(ctx context.Context, req liveRequest) {
	if req.App < 0 || (req.App > 0 && !s.allowed(req.App)) {
		s.replyError(req, 40311, "无权查看该应用的在线用户")
		return
	}
	for key := range req.Filter {
		if !slices.Contains(liveUserFilterKeys, key) {
			s.replyError(req, 40000, "不支持的筛选条件")
			return
		}
	}
	page, limit := max(req.Page, 1), req.Limit
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	keyword := strings.TrimSpace(req.Query)

	var list *realtimedomain.AppOnlineUserList
	var err error
	if req.App > 0 && keyword == "" && len(req.Filter) == 0 {
		// 单个应用不带条件：索引直接分页，不必扫描
		if list, err = s.hub.repo.ListAppOnlineUsers(ctx, req.App, page, limit); err == nil {
			err = s.hub.realtime.FillOnlineUserIdentities(ctx, req.App, list.Items)
			if err != nil {
				s.hub.log.Debug("fill online identities failed", zap.Error(err))
				err = nil
			}
		}
	} else {
		list, err = s.queryOnlineUsers(ctx, req.App, keyword, req.Filter, page, limit)
	}
	if err != nil {
		s.hub.log.Debug("list online users failed", zap.Error(err))
		s.replyError(req, 50000, "读取在线用户失败")
		return
	}
	if list.Items == nil {
		list.Items = []realtimedomain.AppOnlineUser{}
	}
	s.reply(map[string]any{"t": "users", "re": req.ID, "q": keyword, "list": list})
}

// queryOnlineUsers 扫描在线记录筛人，按最近活跃排序后分页。
// 一次最多扫 scanLimit 条，超出时列表是最近活跃的那一部分（快照的 truncated 同时为真）。
func (s *liveSubscriber) queryOnlineUsers(ctx context.Context, appID int64, keyword string, filter map[string]string, page, limit int) (*realtimedomain.AppOnlineUserList, error) {
	repo := s.hub.repo
	type candidate struct {
		who  geoUser
		seen time.Time
		// direct 关键字已经在 IP 或设备标识上命中
		direct bool
	}
	found := map[geoUser]*candidate{}
	lower := strings.ToLower(keyword)
	byAddress := keyword != "" && looksLikeAddressOrID(keyword)
	visit := func(conn realtimedomain.PresenceConnection) {
		if !s.allowed(conn.AppID) {
			return
		}
		fillPresenceGeo(&conn)
		if !matchesFilter(conn, filter) {
			return
		}
		who := geoUser{conn.AppID, conn.UserID}
		c := found[who]
		if c == nil {
			c = &candidate{who: who}
			found[who] = c
		}
		if conn.LastSeenAt.After(c.seen) {
			c.seen = conn.LastSeenAt
		}
		if byAddress && (strings.HasPrefix(conn.IP, keyword) || (conn.DeviceID != "" && strings.Contains(strings.ToLower(conn.DeviceID), lower))) {
			c.direct = true
		}
	}
	var err error
	if appID > 0 {
		_, err = repo.ScanAppConnections(ctx, appID, s.hub.scanLimit, visit)
	} else {
		_, err = repo.ScanConnections(ctx, s.hub.scanLimit, visit)
	}
	if err != nil {
		return nil, err
	}
	if keyword != "" {
		idsByApp := map[int64][]int64{}
		for who := range found {
			idsByApp[who.app] = append(idsByApp[who.app], who.user)
		}
		named := map[geoUser]struct{}{}
		if s.hub.pg != nil {
			for app, ids := range idsByApp {
				hits, err := s.hub.pg.MatchOnlineUsers(ctx, app, ids, keyword)
				if err != nil {
					return nil, err
				}
				for id := range hits {
					named[geoUser{app, id}] = struct{}{}
				}
			}
		}
		for who, c := range found {
			if _, ok := named[who]; !ok && !c.direct {
				delete(found, who)
			}
		}
	}
	ordered := make([]*candidate, 0, len(found))
	for _, c := range found {
		ordered = append(ordered, c)
	}
	slices.SortFunc(ordered, func(a, b *candidate) int {
		if n := b.seen.Compare(a.seen); n != 0 {
			return n
		}
		if a.who.app != b.who.app {
			return int(a.who.app - b.who.app)
		}
		return int(a.who.user - b.who.user)
	})
	total := len(ordered)
	start := min((page-1)*limit, total)
	pageItems := ordered[start:min(start+limit, total)]

	// 按应用分组取行与身份，再放回原来的顺序
	byApp := map[int64][]int64{}
	for _, c := range pageItems {
		byApp[c.who.app] = append(byApp[c.who.app], c.who.user)
	}
	rows := make(map[geoUser]realtimedomain.AppOnlineUser, len(pageItems))
	for app, ids := range byApp {
		items, err := repo.BuildAppOnlineUsers(ctx, app, ids)
		if err != nil {
			return nil, err
		}
		if err := s.hub.realtime.FillOnlineUserIdentities(ctx, app, items); err != nil {
			s.hub.log.Debug("fill online identities failed", zap.Error(err))
		}
		for _, item := range items {
			rows[geoUser{app, item.UserID}] = item
		}
	}
	list := &realtimedomain.AppOnlineUserList{
		AppID: appID, Page: page, Limit: limit, Total: int64(total),
		TotalPages: max(1, (total+limit-1)/limit), RefreshedAt: time.Now().UTC(),
	}
	for _, c := range pageItems {
		if row, ok := rows[c.who]; ok {
			list.Items = append(list.Items, row)
		}
	}
	return list, nil
}

func looksLikeAddressOrID(keyword string) bool {
	if net.ParseIP(keyword) != nil || strings.Count(keyword, ".") >= 1 || strings.Contains(keyword, ":") {
		return true
	}
	return len(keyword) >= 6 && strings.Trim(strings.ToLower(keyword), "0123456789abcdef-") == ""
}
