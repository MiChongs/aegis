package service

import (
	"context"
	"sort"

	"aegis/internal/service/reportengine"
	"aegis/services/risk/netgeo"
)

// 地区报表：登录记录只存地址，属地按 netgeo 离线查（与风控平台、防火墙地理规则同一份数据）。
// 同一个地址在窗口内只查一次；人数按（属地, 用户）去重，不是各地址人数相加。

// regionGroups 四个维度的归并结果
type regionGroups struct {
	countries, provinces, cities, isps []reportengine.Group
}

// 城市与运营商只列人数最多的若干项，其余在 ToSlices 里归为「其他」之前就截掉（与以前的 SQL 口径一致）
const (
	regionCityLimit = 50
	regionISPLimit  = 30
)

type regionAgg struct {
	label string
	count int64
	users map[int64]struct{}
}

type regionAccumulator map[string]*regionAgg

func (a regionAccumulator) add(key, label string, userID, n int64) {
	g := a[key]
	if g == nil {
		g = &regionAgg{label: label, users: map[int64]struct{}{}}
		a[key] = g
	}
	g.count += n
	g.users[userID] = struct{}{}
}

func (a regionAccumulator) groups(limit int) []reportengine.Group {
	out := make([]reportengine.Group, 0, len(a))
	for k, g := range a {
		out = append(out, reportengine.Group{Key: k, Label: g.label, Count: g.count, Users: int64(len(g.users))})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Users != out[j].Users {
			return out[i].Users > out[j].Users
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *ReportService) loginRegions(ctx context.Context, appID int64, w *reportengine.Window) (*regionGroups, error) {
	countries, provinces, cities, isps := regionAccumulator{}, regionAccumulator{}, regionAccumulator{}, regionAccumulator{}
	places := map[string]netgeo.Info{}
	err := s.pg.ReportLoginIPs(ctx, appID, w.Start, w.End(), func(ip string, userID, n int64) error {
		info, ok := places[ip]
		if !ok {
			info = netgeo.LookupIP(ip)
			places[ip] = info
		}
		countries.add(info.Country, info.Country, userID, n)
		provinces.add(info.Province, info.Country, userID, n)
		cities.add(info.City, info.Province, userID, n)
		isps.add(info.ISP, "", userID, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &regionGroups{
		countries: countries.groups(0),
		provinces: provinces.groups(0),
		cities:    cities.groups(regionCityLimit),
		isps:      isps.groups(regionISPLimit),
	}, nil
}
