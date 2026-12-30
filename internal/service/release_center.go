package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

// 发布中心的管理能力：操作历史、复制、发布前检查、人群、受众预估、客户端分布。

type releaseOperatorKey struct{}

type releaseOperator struct {
	id   int64
	name string
}

// WithReleaseOperator 把操作人带进上下文，历史据此留名。没带的（后台任务）记为自动执行。
func WithReleaseOperator(ctx context.Context, adminID int64, name string) context.Context {
	return context.WithValue(ctx, releaseOperatorKey{}, releaseOperator{adminID, name})
}

// history 写一条操作历史。操作已经生效，写不进历史只记日志，不让操作看起来失败了。
func (s *ReleaseService) history(ctx context.Context, rel *appdomain.Release, action string, detail map[string]any) {
	entry := pgrepo.ReleaseHistoryOf(rel, action, detail)
	if op, ok := ctx.Value(releaseOperatorKey{}).(releaseOperator); ok {
		if op.id > 0 {
			entry.AdminID = &op.id
		}
		entry.AdminName = truncateRunes(op.name, 100)
	}
	if err := s.pg.AddReleaseHistory(ctx, entry); err != nil {
		s.log.Warn("record release history failed", zap.Int64("release_id", rel.ID), zap.String("action", action), zap.Error(err))
	}
}

// Timeline 操作历史，releaseID 为 0 时取整个应用。
func (s *ReleaseService) Timeline(ctx context.Context, appID, releaseID, cursor int64, limit int) (*appdomain.ReleaseHistoryPage, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	items, err := s.pg.ListReleaseHistory(ctx, appID, releaseID, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	page := &appdomain.ReleaseHistoryPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextCursor = items[limit-1].ID
	}
	return page, nil
}

// changedReleaseFields 两份版本之间改了哪些字段，写进历史。
func changedReleaseFields(before, after *appdomain.Release) []string {
	out := []string{}
	add := func(name string, changed bool) {
		if changed {
			out = append(out, name)
		}
	}
	channel := func(r *appdomain.Release) int64 {
		if r.Channel == nil {
			return 0
		}
		return r.Channel.ID
	}
	assets := func(r *appdomain.Release) string {
		var b strings.Builder
		for _, a := range r.Assets {
			fmt.Fprintf(&b, "%s|%s|%s|%s;", a.Abi, a.Label, a.URL, a.SHA256)
		}
		return b.String()
	}
	add("version", before.Version != after.Version)
	add("versionCode", before.VersionCode != after.VersionCode)
	add("title", before.Title != after.Title)
	add("notes", stripReleaseToolSection(before.Notes) != stripReleaseToolSection(after.Notes))
	add("toolChanges", fmt.Sprint(before.ToolChanges) != fmt.Sprint(after.ToolChanges))
	add("platform", before.Platform != after.Platform)
	add("channel", channel(before) != channel(after))
	add("minOsVersion", before.MinOSVersion != after.MinOSVersion)
	add("updateType", before.UpdateType != after.UpdateType)
	add("minSupportedCode", before.MinSupportedCode != after.MinSupportedCode)
	add("visibility", before.Visibility != after.Visibility)
	add("targeting", jsonText(before.Targeting) != jsonText(after.Targeting))
	add("rollout", before.RolloutBps != after.RolloutBps || jsonText(before.RolloutPlan) != jsonText(after.RolloutPlan))
	add("assets", assets(before) != assets(after))
	return out
}

// Duplicate 复制成草稿：同一套说明、定向与放量计划再发一个版本或另一个平台。安装包不带过去。
func (s *ReleaseService) Duplicate(ctx context.Context, appID, releaseID int64, input appdomain.ReleaseDuplicateInput, createdBy *int64, baseURL string) (*appdomain.Release, error) {
	source, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, releaseNotFound()
	}
	version, code, platform := cmp.Or(strings.TrimSpace(input.Version), source.Version), cmp.Or(input.VersionCode, source.VersionCode), cmp.Or(strings.TrimSpace(input.Platform), source.Platform)
	notes, full := stripReleaseToolSection(source.Notes), appdomain.ReleaseRolloutFull
	mutation := appdomain.ReleaseMutation{
		AppID: appID, Version: &version, VersionCode: &code, Title: &source.Title,
		Notes: &notes, NotesFormat: &source.NotesFormat, ToolChanges: source.ToolChanges,
		Platform: &platform, MinOSVersion: &source.MinOSVersion, UpdateType: &source.UpdateType,
		Visibility: &source.Visibility, Targeting: &source.Targeting, RolloutBps: &full, CreatedBy: createdBy,
	}
	if source.MinSupportedCode > 0 && source.MinSupportedCode <= code {
		mutation.MinSupportedCode = &source.MinSupportedCode
	}
	if source.NotesMarkdown != "" {
		mutation.NotesMarkdown = &source.NotesMarkdown
	}
	if source.Channel != nil {
		mutation.ChannelID = &source.Channel.ID
	}
	if source.RolloutPlan != nil {
		plan := *source.RolloutPlan
		mutation.RolloutPlan = &plan
	}
	return s.save(ctx, mutation, baseURL, appdomain.ReleaseActionDuplicated, map[string]any{"from": source.Version, "fromId": source.ID})
}

/* ───────────────────── 发布前检查 ───────────────────── */

// Checklist 发布前检查：安装包是否齐全、与以往版本的包名签名是否一致、放量与定向有没有明显的问题。
func (s *ReleaseService) Checklist(ctx context.Context, appID, releaseID int64) (*appdomain.ReleaseChecklist, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	previous, err := s.pg.PreviousReleaseWithMeta(ctx, appID, item.Platform, item.ID)
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return nil, err
	}
	audiences, err := s.audienceIndex(ctx, appID)
	if err != nil {
		return nil, err
	}
	return releaseChecklist(item, previous, snap.releases, audiences, time.Now()), nil
}

func releaseChecklist(item, previous *appdomain.Release, live []*compiledRelease, audiences map[int64]*appdomain.ReleaseAudience, now time.Time) *appdomain.ReleaseChecklist {
	list := &appdomain.ReleaseChecklist{Items: []appdomain.ReleaseCheckItem{}}
	add := func(key, title, level, message string) {
		list.Items = append(list.Items, appdomain.ReleaseCheckItem{Key: key, Title: title, Level: level, Message: message})
		switch level {
		case appdomain.ReleaseCheckError:
			list.Errors++
		case appdomain.ReleaseCheckWarning:
			list.Warnings++
		}
	}
	const ok, warn, bad = appdomain.ReleaseCheckOK, appdomain.ReleaseCheckWarning, appdomain.ReleaseCheckError

	switch {
	case len(item.Assets) > 0:
		add("assets", "安装包", ok, fmt.Sprintf("%d 个", len(item.Assets)))
	case item.Platform == "web":
		add("assets", "安装包", ok, "Web 平台无需安装包")
	default:
		add("assets", "安装包", bad, "还没有安装包")
	}
	var noHash, wrongCode, wrongName []string
	metas := []*appdomain.ReleaseAssetMeta{}
	for _, asset := range item.Assets {
		if asset.SHA256 == "" {
			noHash = append(noHash, asset.Abi)
		}
		if m := asset.Meta; m != nil {
			metas = append(metas, m)
			if m.VersionCode > 0 && m.VersionCode != item.VersionCode {
				wrongCode = append(wrongCode, fmt.Sprintf("%s 是 %d", asset.Abi, m.VersionCode))
			}
			if m.VersionName != "" && m.VersionName != item.Version {
				wrongName = append(wrongName, fmt.Sprintf("%s 是 %s", asset.Abi, m.VersionName))
			}
		}
	}
	if len(item.Assets) > 0 {
		if len(noHash) > 0 {
			add("sha256", "文件校验", warn, "缺少 SHA-256："+strings.Join(noHash, "、"))
		} else {
			add("sha256", "文件校验", ok, "")
		}
	}
	if len(metas) > 0 {
		switch {
		case len(wrongCode) > 0:
			add("version", "版本与安装包一致", bad, "版本码不符："+strings.Join(wrongCode, "、"))
		case len(wrongName) > 0:
			add("version", "版本与安装包一致", warn, "版本号不符："+strings.Join(wrongName, "、"))
		default:
			add("version", "版本与安装包一致", ok, "")
		}
		pick := func(rel *appdomain.Release, get func(*appdomain.ReleaseAssetMeta) string) []string {
			out := []string{}
			for _, asset := range rel.Assets {
				if asset.Meta != nil {
					if v := get(asset.Meta); v != "" && !slices.Contains(out, v) {
						out = append(out, v)
					}
				}
			}
			return out
		}
		compare := func(key, title string, get func(*appdomain.ReleaseAssetMeta) string, short func(string) string) {
			mine := pick(item, get)
			if len(mine) == 0 {
				return
			}
			if len(mine) > 1 {
				add(key, title, bad, "各安装包不一致")
				return
			}
			if previous != nil {
				if before := pick(previous, get); len(before) > 0 && !slices.Contains(before, mine[0]) {
					add(key, title, bad, fmt.Sprintf("与 %s 不同，无法覆盖安装：%s → %s", previous.Version, short(before[0]), short(mine[0])))
					return
				}
			}
			add(key, title, ok, short(mine[0]))
		}
		compare("package", "包名", func(m *appdomain.ReleaseAssetMeta) string { return m.PackageName }, func(v string) string { return v })
		compare("signer", "签名证书", func(m *appdomain.ReleaseAssetMeta) string { return strings.ToLower(m.SignerSHA256) }, func(v string) string {
			return v[:min(12, len(v))]
		})
	}
	if strings.TrimSpace(item.Notes) == "" && strings.TrimSpace(item.NotesMarkdown) == "" {
		add("notes", "更新说明", warn, "没有填写")
	} else {
		add("notes", "更新说明", ok, "")
	}
	if item.UpdateType == appdomain.ReleaseUpdateForce {
		add("force", "强制更新", warn, "收到的用户必须更新才能继续使用")
	}
	missing := []string{}
	for _, id := range slices.Concat(item.Targeting.AudienceIDs, item.Targeting.ExcludeAudienceIDs) {
		if audiences[id] == nil {
			missing = append(missing, fmt.Sprintf("#%d", id))
		}
	}
	if len(missing) > 0 {
		add("audience", "定向人群", bad, "人群已删除："+strings.Join(missing, "、"))
	}
	switch bps := item.RolloutBps; {
	case bps <= 0:
		add("rollout", "放量", warn, "比例为 0，发布后只有内测名单能收到")
	case item.RolloutPlan != nil && item.RolloutPlan.Enabled:
		add("rollout", "放量", ok, fmt.Sprintf("%d 个阶段，从 %s 开始", len(item.RolloutPlan.Stages), appdomain.FormatReleaseBps(item.RolloutPlan.Stages[0].Bps)))
	case bps >= appdomain.ReleaseRolloutFull && item.Visibility == appdomain.ReleaseVisibilityPublic && item.PublishedAt == nil:
		add("rollout", "放量", warn, "发布后立即对全部用户下发")
	default:
		add("rollout", "放量", ok, appdomain.FormatReleaseBps(bps))
	}
	for _, other := range live {
		rel := other.rel
		sameChannel := (rel.Channel == nil && item.Channel == nil) || (rel.Channel != nil && item.Channel != nil && rel.Channel.ID == item.Channel.ID)
		if rel.ID != item.ID && rel.Platform == item.Platform && sameChannel && rel.VersionCode > item.VersionCode && rel.IsLive(now) {
			add("superseded", "版本顺序", warn, fmt.Sprintf("已有更高的版本 %s 在下发", rel.Version))
			break
		}
	}
	return list
}

/* ───────────────────── 人群 ───────────────────── */

func (s *ReleaseService) Audiences(ctx context.Context, appID int64) ([]appdomain.ReleaseAudience, error) {
	items, err := s.pg.ListReleaseAudiences(ctx, appID)
	if items == nil {
		items = []appdomain.ReleaseAudience{}
	}
	return items, err
}

func (s *ReleaseService) SaveAudience(ctx context.Context, audience appdomain.ReleaseAudience) (*appdomain.ReleaseAudience, error) {
	audience.Name, audience.Description = strings.TrimSpace(audience.Name), strings.TrimSpace(audience.Description)
	if n := len([]rune(audience.Name)); n == 0 || n > 60 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "人群名称须为 1 到 60 个字符")
	}
	if len([]rune(audience.Description)) > 200 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "人群备注不超过 200 个字符")
	}
	if msg := appdomain.NormalizeReleaseRule(&audience.Rule); msg != "" {
		return nil, apperrors.New(40045, http.StatusBadRequest, msg)
	}
	if audience.Rule.IsEmpty() {
		return nil, apperrors.New(40045, http.StatusBadRequest, "人群至少要有一个条件")
	}
	id, err := s.pg.SaveReleaseAudience(ctx, audience)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, apperrors.New(40430, http.StatusNotFound, "人群不存在")
	case errors.Is(err, pgrepo.ErrReleaseAudienceName):
		return nil, apperrors.New(40936, http.StatusConflict, "已有同名人群")
	case err != nil:
		return nil, err
	}
	s.Invalidate(audience.AppID)
	items, err := s.pg.ListReleaseAudiences(ctx, audience.AppID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == id {
			return &items[i], nil
		}
	}
	return nil, apperrors.New(40430, http.StatusNotFound, "人群不存在")
}

// DeleteAudience 仍被未撤回的版本引用时不能删：删掉等于悄悄改了那些版本的下发范围。
func (s *ReleaseService) DeleteAudience(ctx context.Context, appID, id int64) error {
	items, err := s.pg.ListReleaseAudiences(ctx, appID)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(items, func(a appdomain.ReleaseAudience) bool { return a.ID == id })
	if index < 0 {
		return apperrors.New(40430, http.StatusNotFound, "人群不存在")
	}
	if used := items[index].UsedBy; used > 0 {
		return apperrors.New(40938, http.StatusConflict, fmt.Sprintf("还有 %d 个版本在使用这个人群", used))
	}
	if _, err := s.pg.DeleteReleaseAudience(ctx, appID, id); err != nil {
		return err
	}
	s.Invalidate(appID)
	return nil
}

/* ───────────────────── 受众预估与客户端分布 ───────────────────── */

const (
	releaseReachSampleMax = 20000
	// releaseReachTierMax 用到会员档位时逐个用户查，样本要小得多
	releaseReachTierMax = 500
)

// ReleaseReachInput 预估用的版本草稿；ReleaseID 只影响分桶，未保存的草稿传 0。
type ReleaseReachInput struct {
	ReleaseID   int64
	Platform    string
	VersionCode int64
	Visibility  string
	ChannelID   int64
	Targeting   appdomain.ReleaseTargeting
	RolloutBps  int
	Days        int
}

// EstimateReach 拿最近做过检测的客户端逐个走一遍真实判定，与下发同一段代码。
func (s *ReleaseService) EstimateReach(ctx context.Context, appID int64, input ReleaseReachInput) (*appdomain.ReleaseReachEstimate, error) {
	input.Days = cmp.Or(min(max(input.Days, 0), 90), 30)
	targeting, err := prepareTargeting(input.Targeting)
	if err != nil {
		return nil, err
	}
	audiences, err := s.audienceIndex(ctx, appID)
	if err != nil {
		return nil, err
	}
	rel := &appdomain.Release{
		ID: input.ReleaseID, AppID: appID, Platform: input.Platform, VersionCode: input.VersionCode, Status: appdomain.ReleaseStatusPublished,
		Visibility: input.Visibility, Targeting: targeting, RolloutBps: min(max(input.RolloutBps, 0), appdomain.ReleaseRolloutFull),
	}
	compiled := compileRelease(rel, audiences)
	needsFacts, needsTiers := targetingNeeds(&rel.Targeting, audiences)
	limit := releaseReachSampleMax
	if needsTiers {
		limit = releaseReachTierMax
	}
	s.flush(ctx)
	clients, total, err := s.pg.ListReleaseClients(ctx, appID, input.Platform, time.Now().AddDate(0, 0, -input.Days), limit)
	if err != nil {
		return nil, err
	}
	estimate := &appdomain.ReleaseReachEstimate{Days: input.Days, Total: total, Sampled: int64(len(clients)), Reasons: []appdomain.ReleaseReachReason{}}
	members, err := s.reachChannelMembers(ctx, appID, input.ChannelID, rel)
	if err != nil {
		return nil, err
	}
	facts := map[int64]*appdomain.ReleaseUserFacts{}
	if needsFacts {
		ids := []int64{}
		for i := range clients {
			if clients[i].UserID > 0 {
				ids = append(ids, clients[i].UserID)
			}
		}
		if facts, err = s.pg.ReleaseUserFacts(ctx, appID, ids); err != nil {
			return nil, err
		}
		if needsTiers {
			for id, f := range facts {
				if f.VipTierIDs, err = s.vipTierIDs(ctx, appID, id); err != nil {
					return nil, err
				}
			}
		}
	}
	reasons := map[string]int64{}
	now := time.Now()
	for i := range clients {
		client := &clients[i]
		viewer := releaseViewer{Client: *client, Facts: facts[client.UserID]}
		if rel.Channel != nil && has(members, client.UserID) {
			viewer.ChannelIDs = map[int64]bool{rel.Channel.ID: true}
		}
		ok, reason, _ := compiled.evaluate(&viewer, now, input.VersionCode <= 0)
		if ok {
			estimate.Targeted++
			estimate.Reached++
			continue
		}
		// 渠道与版本都过了、只是没进灰度的，算在定向范围内
		if rel.Channel == nil || viewer.ChannelIDs[rel.Channel.ID] {
			if input.VersionCode <= 0 || rel.VersionCode > client.VersionCode {
				if targeted, _, _ := compiled.target(&viewer, now, input.VersionCode <= 0); targeted {
					estimate.Targeted++
					reason = "未进入灰度"
				}
			}
		}
		reasons[reason]++
	}
	for reason, count := range reasons {
		estimate.Reasons = append(estimate.Reasons, appdomain.ReleaseReachReason{Reason: reason, Count: count})
	}
	slices.SortFunc(estimate.Reasons, func(a, b appdomain.ReleaseReachReason) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Reason, b.Reason))
	})
	return estimate, nil
}

// reachChannelMembers 版本放在非默认渠道时取成员名单；默认渠道与不限渠道对所有人开放。
func (s *ReleaseService) reachChannelMembers(ctx context.Context, appID, channelID int64, rel *appdomain.Release) (map[int64]struct{}, error) {
	if channelID <= 0 {
		return nil, nil
	}
	channel, err := s.pg.GetVersionChannelByID(ctx, channelID, appID)
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, apperrors.New(40431, http.StatusNotFound, "渠道不存在")
	}
	if channel.IsDefault {
		return nil, nil
	}
	rel.Channel = &appdomain.ReleaseChannelRef{ID: channel.ID, Code: channel.Code, Name: channel.Name}
	ids, err := s.pg.ReleaseChannelMemberIDs(ctx, appID, channelID)
	return idSet(ids), err
}

// ClientStats 近 N 天活跃客户端的版本、系统、品牌、地区与语言分布。
func (s *ReleaseService) ClientStats(ctx context.Context, appID int64, platform string, days int) (*appdomain.ReleaseClientStats, error) {
	days = cmp.Or(min(max(days, 0), 90), 30)
	if platform == "all" {
		platform = ""
	}
	s.flush(ctx)
	stats, err := s.pg.ReleaseClientStats(ctx, appID, platform, time.Now().AddDate(0, 0, -days))
	if err != nil {
		return nil, err
	}
	stats.Days = days
	return stats, nil
}

func jsonText(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
