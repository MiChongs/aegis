package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	appdomain "aegis/internal/domain/app"
	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"

	"github.com/inbucket/html2text"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

// ReleaseService 发布中心：版本的定向、灰度、定时发布、多安装包与漏斗统计。
//
// 状态流转：draft →（发布）→ published 或 scheduled（到点即视为 published，无需定时任务）
// published ⇄ paused（暂停下发，已收到的人不受影响）；任何状态 → revoked（撤回）。
// 检测接口只认「此刻在下发」的版本，判定见 release_engine.go。
type ReleaseService struct {
	log      *zap.Logger
	pg       *pgrepo.Repository
	redis    *redis.Client
	storage  *StorageService
	events   AppEventPublisher
	location *time.Location

	// 检测快照（release_snapshot.go）
	cacheMu     sync.RWMutex
	cache       map[int64]*releaseSnapshot
	generations map[int64]uint64
	loads       singleflight.Group

	// 漏斗计数与活跃客户端（release_counter.go）
	counter    *releaseCounter
	background sync.WaitGroup
	stop       context.CancelFunc
	// lifetime Start 到 Stop 之间有效，安装包入库（release_upload.go）随它取消
	lifetime context.Context

	// assetFetcher 读取外部下载地址（release_asset_inspect.go）
	assetFetcher releaseAssetFetcher
}

const (
	releaseAssetMaxSize   = 2 << 30 // 2 GB
	releaseAssetMaxCount  = 12
	releaseEventDedupeTTL = 36 * time.Hour
	releaseStatsDays      = 14
)

var (
	releaseSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	releaseAbiPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,31}$`)
	// android_tv 与 android 分开：电视版是另一个安装包（包名、清单、原生库都不同），检测时报 platform=android_tv，
	// 只收平台为 android_tv（或 all）的版本，手机版的升级包不会发到电视上，反之亦然。
	releasePlatforms = map[string]struct{}{"all": {}, "android": {}, "android_tv": {}, "ios": {}, "harmony": {}, "windows": {}, "macos": {}, "linux": {}, "web": {}}
)

func NewReleaseService(log *zap.Logger, pg *pgrepo.Repository, redisClient *redis.Client, location *time.Location) *ReleaseService {
	if log == nil {
		log = zap.NewNop()
	}
	if location == nil {
		location = timeutil.DefaultLocation()
	}
	return &ReleaseService{log: log, pg: pg, redis: redisClient, location: location,
		cache: map[int64]*releaseSnapshot{}, generations: map[int64]uint64{}, counter: newReleaseCounter()}
}

func (s *ReleaseService) SetStorageService(st *StorageService)     { s.storage = st }
func (s *ReleaseService) SetAppEventPublisher(p AppEventPublisher) { s.events = p }

func releaseNotFound() error { return apperrors.New(40430, http.StatusNotFound, "版本不存在") }

/* ───────────────────── 管理端 ───────────────────── */

func (s *ReleaseService) List(ctx context.Context, appID int64, query appdomain.ReleaseListQuery, baseURL string) (*appdomain.ReleaseListResult, error) {
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.Limit <= 0 || query.Limit > 100 {
		query.Limit = 20
	}
	items, total, err := s.pg.ListReleases(ctx, appID, query)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for i := range items {
		s.decorate(ctx, &items[i], baseURL, now)
	}
	pages := int((total + int64(query.Limit) - 1) / int64(query.Limit))
	return &appdomain.ReleaseListResult{Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: pages}, nil
}

func (s *ReleaseService) Detail(ctx context.Context, appID int64, releaseID int64, baseURL string) (*appdomain.Release, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	s.decorate(ctx, item, baseURL, time.Now())
	return item, nil
}

// Save 新建或更新。新建一律落在草稿，发布走 Publish。
func (s *ReleaseService) Save(ctx context.Context, mutation appdomain.ReleaseMutation, baseURL string) (*appdomain.Release, error) {
	return s.save(ctx, mutation, baseURL, "", nil)
}

// save action 为空时按新建或更新留历史。
func (s *ReleaseService) save(ctx context.Context, mutation appdomain.ReleaseMutation, baseURL, action string, detail map[string]any) (*appdomain.Release, error) {
	var before *appdomain.Release
	if mutation.ID > 0 {
		var err error
		if before, err = s.pg.GetRelease(ctx, mutation.AppID, mutation.ID); err != nil {
			return nil, err
		}
	}
	var item appdomain.Release
	var id int64
	// 与后台推进或熔断撞上时按最新的行重做一遍，不把旧的状态与进度写回去
	for attempt := 1; ; attempt++ {
		prepared, err := s.prepareRelease(ctx, mutation)
		if err != nil {
			return nil, err
		}
		item = prepared.item
		taken, err := s.pg.ReleaseVersionCodeTaken(ctx, item.AppID, item.Platform, releaseChannelID(item), item.VersionCode, item.ID)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, apperrors.New(40936, http.StatusConflict, fmt.Sprintf("同平台同渠道下已有版本码 %d 的版本", item.VersionCode))
		}
		id, err = s.pg.SaveRelease(ctx, item, prepared.assets)
		if err == nil {
			break
		}
		if !errors.Is(err, pgrepo.ErrReleaseChanged) {
			return nil, err
		}
		if attempt == 3 {
			return nil, apperrors.New(40938, http.StatusConflict, "版本刚被更新，请重试")
		}
	}
	s.Invalidate(item.AppID)
	saved, err := s.Detail(ctx, item.AppID, id, baseURL)
	if err == nil {
		switch {
		case action != "":
			s.history(ctx, saved, action, detail)
		case before == nil:
			s.history(ctx, saved, appdomain.ReleaseActionCreated, nil)
		default:
			if fields := changedReleaseFields(before, saved); len(fields) > 0 {
				s.history(ctx, saved, appdomain.ReleaseActionUpdated, map[string]any{"fields": fields})
			}
		}
	}
	if err == nil && saved.IsLive(time.Now()) {
		s.publishEvent(ctx, saved, "updated")
	}
	return saved, err
}

// releaseImportMax 一次导入的版本数上限。
const releaseImportMax = 200

// Import 导入历史版本，保留原始发布时间。每一项的字段与新建相同（同一套校验），另带原始发布时间 publishedAt
// （必填、不能晚于现在）与导入后的状态 published / paused / revoked（缺省 published）；
// 版本的发布时间与创建时间都记成 publishedAt。
//
// 整批先逐项校验（批内同平台同渠道同版本码不能重复），全部通过才在一个事务里写入，任何一项出错整批不写；
// 错误文案前面写「第 N 个版本」。库里已有同平台同渠道同版本码时，[skipExisting] 为真就略过它，否则报错。
// 下发中、已暂停的版本要有安装包（同 Publish；web 平台除外），没有安装包的只能以 revoked 导入。
// 导入的是历史，不推送 release.changed 实时事件，免得在线客户端据此弹更新。
func (s *ReleaseService) Import(ctx context.Context, appID int64, items []appdomain.ReleaseImportItem, skipExisting bool, baseURL string) (*appdomain.ReleaseImportResult, error) {
	if len(items) == 0 || len(items) > releaseImportMax {
		return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("一次导入 1 到 %d 个版本", releaseImportMax))
	}
	now := time.Now()
	result := &appdomain.ReleaseImportResult{Imported: []appdomain.Release{}, Skipped: []appdomain.ReleaseImportSkip{}}
	rows := make([]pgrepo.ReleaseImportRow, 0, len(items))
	seen := make(map[string]int, len(items))
	for index, entry := range items {
		mutation := entry.Mutation
		mutation.ID = 0
		mutation.AppID = appID
		prepared, err := s.prepareRelease(ctx, mutation)
		if err != nil {
			return nil, releaseImportError(index, err)
		}
		item, assets := prepared.item, prepared.assets
		status := strings.TrimSpace(entry.Status)
		if status == "" {
			status = appdomain.ReleaseStatusPublished
		}
		switch status {
		case appdomain.ReleaseStatusPublished, appdomain.ReleaseStatusPaused, appdomain.ReleaseStatusRevoked:
		default:
			return nil, releaseImportError(index, apperrors.New(40045, http.StatusBadRequest, "导入后的状态只能是 published、paused 或 revoked"))
		}
		if entry.PublishedAt.IsZero() {
			return nil, releaseImportError(index, apperrors.New(40045, http.StatusBadRequest, "缺少原始发布时间 publishedAt"))
		}
		if entry.PublishedAt.After(now.Add(time.Minute)) {
			return nil, releaseImportError(index, apperrors.New(40045, http.StatusBadRequest, "原始发布时间不能晚于现在，要定时发布请新建后发布"))
		}
		if status != appdomain.ReleaseStatusRevoked && len(assets) == 0 && item.Platform != "web" {
			return nil, releaseImportError(index, apperrors.New(40937, http.StatusConflict, "没有安装包的版本只能以 revoked 状态导入"))
		}
		channelID := releaseChannelID(item)
		key := fmt.Sprintf("%s|%d|%d", item.Platform, derefInt64(channelID), item.VersionCode)
		if first, ok := seen[key]; ok {
			return nil, releaseImportError(index, apperrors.New(40936, http.StatusConflict, fmt.Sprintf("与第 %d 个版本的平台、渠道和版本码相同", first+1)))
		}
		seen[key] = index
		taken, err := s.pg.ReleaseVersionCodeTaken(ctx, appID, item.Platform, channelID, item.VersionCode, 0)
		if err != nil {
			return nil, err
		}
		if taken {
			reason := fmt.Sprintf("同平台同渠道下已有版本码 %d 的版本", item.VersionCode)
			if !skipExisting {
				return nil, releaseImportError(index, apperrors.New(40936, http.StatusConflict, reason))
			}
			result.Skipped = append(result.Skipped, appdomain.ReleaseImportSkip{
				Index: index, Version: item.Version, VersionCode: item.VersionCode, Platform: item.Platform, Reason: reason,
			})
			continue
		}
		publishedAt := entry.PublishedAt
		item.Status = status
		item.PublishAt = nil
		item.PublishedAt = &publishedAt
		rows = append(rows, pgrepo.ReleaseImportRow{Item: item, Assets: assets})
	}
	if len(rows) == 0 {
		return result, nil
	}
	ids, err := s.pg.ImportReleases(ctx, rows)
	if err != nil {
		return nil, err
	}
	s.Invalidate(appID)
	for _, id := range ids {
		saved, err := s.Detail(ctx, appID, id, baseURL)
		if err != nil {
			return nil, err
		}
		s.history(ctx, saved, appdomain.ReleaseActionImported, map[string]any{"status": saved.Status})
		result.Imported = append(result.Imported, *saved)
	}
	return result, nil
}

// releaseImportError 在错误文案前写明是第几个版本（从 1 起），错误码不变。
func releaseImportError(index int, err error) error {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return apperrors.New(appErr.Code, appErr.HTTPStatus, fmt.Sprintf("第 %d 个版本：%s", index+1, appErr.Message))
	}
	return err
}

func releaseChannelID(item appdomain.Release) *int64 {
	if item.Channel == nil {
		return nil
	}
	return &item.Channel.ID
}

func derefInt64(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

// prepareRelease 按 [mutation] 得出要保存的版本与安装包：新建从默认值起（草稿、android、可选更新、公开、全量），
// 更新从库里的版本起；字段逐项校验。不查版本码冲突，也不落库。
func (s *ReleaseService) prepareRelease(ctx context.Context, mutation appdomain.ReleaseMutation) (*preparedRelease, error) {
	item := appdomain.Release{
		AppID:      mutation.AppID,
		Platform:   "android",
		UpdateType: appdomain.ReleaseUpdateOptional,
		Status:     appdomain.ReleaseStatusDraft,
		Visibility: appdomain.ReleaseVisibilityPublic,
		RolloutPct: 100,
		RolloutBps: appdomain.ReleaseRolloutFull,
		CreatedBy:  mutation.CreatedBy,
	}
	if mutation.ID > 0 {
		current, err := s.pg.GetRelease(ctx, mutation.AppID, mutation.ID)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, releaseNotFound()
		}
		item = *current
	}

	if mutation.Version != nil {
		item.Version = strings.TrimSpace(*mutation.Version)
	}
	if item.Version == "" || len([]rune(item.Version)) > 64 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "版本名不能为空且不超过 64 个字符")
	}
	if mutation.VersionCode != nil {
		item.VersionCode = *mutation.VersionCode
	}
	if item.VersionCode <= 0 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "版本码必须为正整数")
	}
	if mutation.Title != nil {
		item.Title = strings.TrimSpace(*mutation.Title)
	}
	if len([]rune(item.Title)) > 120 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "版本标题不超过 120 个字符")
	}
	// 工具变更先定下来：说明正文末尾的「工具更新」一节由它生成
	if mutation.ToolChanges != nil {
		changes, err := s.resolveReleaseToolChanges(ctx, mutation.AppID, mutation.ToolChanges)
		if err != nil {
			return nil, err
		}
		item.ToolChanges = changes
	}
	if item.ToolChanges == nil {
		item.ToolChanges = []appdomain.ReleaseToolChange{}
	}
	if err := applyReleaseNotes(&item, mutation); err != nil {
		return nil, err
	}
	if mutation.Platform != nil {
		item.Platform = strings.ToLower(strings.TrimSpace(*mutation.Platform))
	}
	if _, ok := releasePlatforms[item.Platform]; !ok {
		return nil, apperrors.New(40045, http.StatusBadRequest, "不支持的平台")
	}
	if mutation.MinOSVersion != nil {
		item.MinOSVersion = strings.TrimSpace(*mutation.MinOSVersion)
	}
	if mutation.UpdateType != nil {
		item.UpdateType = strings.TrimSpace(*mutation.UpdateType)
	}
	if _, ok := appdomain.ValidReleaseUpdateTypes[item.UpdateType]; !ok {
		return nil, apperrors.New(40045, http.StatusBadRequest, "更新类型只能是 optional、recommended 或 force")
	}
	if mutation.MinSupportedCode != nil {
		item.MinSupportedCode = *mutation.MinSupportedCode
	}
	if item.MinSupportedCode < 0 || item.MinSupportedCode > item.VersionCode {
		return nil, apperrors.New(40045, http.StatusBadRequest, "最低支持版本码不能高于本版本")
	}
	if mutation.Visibility != nil {
		item.Visibility = strings.TrimSpace(*mutation.Visibility)
	}
	if _, ok := appdomain.ValidReleaseVisibilities[item.Visibility]; !ok {
		return nil, apperrors.New(40045, http.StatusBadRequest, "可见范围只能是 public、signed_in 或 testers")
	}
	if mutation.Targeting != nil {
		targeting, err := prepareTargeting(*mutation.Targeting)
		if err != nil {
			return nil, err
		}
		item.Targeting = targeting
	}
	switch {
	case mutation.RolloutBps != nil:
		if *mutation.RolloutBps < 0 || *mutation.RolloutBps > appdomain.ReleaseRolloutFull {
			return nil, apperrors.New(40045, http.StatusBadRequest, "灰度比例应在 0% 到 100% 之间")
		}
		if *mutation.RolloutBps != item.RolloutBps {
			setManualBps(&item, *mutation.RolloutBps)
		}
	case mutation.RolloutPct != nil:
		if *mutation.RolloutPct < 0 || *mutation.RolloutPct > 100 {
			return nil, apperrors.New(40045, http.StatusBadRequest, "灰度比例应在 0 到 100 之间")
		}
		// 旧调用方整份回传的百分比是取整后的值，没改就不动，免得把 0.5% 变成 1%
		if *mutation.RolloutPct != item.RolloutPct {
			setManualBps(&item, *mutation.RolloutPct*100)
		}
	}
	if mutation.RolloutPlan != nil {
		if err := applyReleasePlan(&item, *mutation.RolloutPlan, time.Now()); err != nil {
			return nil, err
		}
	}

	switch {
	case mutation.ClearChannel:
		item.Channel = nil
	case mutation.ChannelID != nil && *mutation.ChannelID > 0:
		channel, err := s.pg.GetVersionChannelByID(ctx, *mutation.ChannelID, mutation.AppID)
		if err != nil {
			return nil, err
		}
		if channel == nil {
			return nil, apperrors.New(40431, http.StatusNotFound, "渠道不存在")
		}
		item.Channel = &appdomain.ReleaseChannelRef{ID: channel.ID, Code: channel.Code, Name: channel.Name, Level: channel.Level, Color: channel.Color}
	}

	var assets []appdomain.ReleaseAssetInput
	if mutation.Assets != nil {
		normalized, err := normalizeReleaseAssets(mutation.Assets)
		if err != nil {
			return nil, err
		}
		assets = normalized
	}
	return &preparedRelease{item: item, assets: assets}, nil
}

// preparedRelease 校验过、待落库的版本与它的安装包（安装包为 nil 表示不动）。
type preparedRelease struct {
	item   appdomain.Release
	assets []appdomain.ReleaseAssetInput
}

// Publish 立即发布，或在 publishAt 定时发布。
func (s *ReleaseService) Publish(ctx context.Context, appID int64, releaseID int64, publishAt *time.Time, baseURL string) (*appdomain.Release, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	if len(item.Assets) == 0 && item.Platform != "web" {
		return nil, apperrors.New(40937, http.StatusConflict, "请先添加安装包再发布")
	}
	now := time.Now()
	status := appdomain.ReleaseStatusPublished
	publishedAt := &now
	var at *time.Time
	if publishAt != nil && publishAt.After(now.Add(30*time.Second)) {
		status = appdomain.ReleaseStatusScheduled
		at = publishAt
		publishedAt = publishAt
	}
	if _, err := s.pg.SetReleaseStatus(ctx, appID, releaseID, status, "", at, publishedAt); err != nil {
		return nil, err
	}
	action, detail := appdomain.ReleaseActionPublished, map[string]any{"bps": item.RolloutBps}
	if status == appdomain.ReleaseStatusScheduled {
		action, detail["publishAt"] = appdomain.ReleaseActionScheduled, at.Format(time.RFC3339)
		err = s.scheduleRollout(ctx, item, now)
	} else {
		err = s.resumeRollout(ctx, item, now)
	}
	if err != nil {
		return nil, err
	}
	s.history(ctx, item, action, detail)
	s.Invalidate(appID)
	saved, err := s.Detail(ctx, appID, releaseID, baseURL)
	if err == nil && status == appdomain.ReleaseStatusPublished {
		s.publishEvent(ctx, saved, "published")
	}
	return saved, err
}

// Transition 暂停 / 恢复 / 撤回。reason 选填，写进历史并显示在版本上。
func (s *ReleaseService) Transition(ctx context.Context, appID int64, releaseID int64, action, reason, baseURL string) (*appdomain.Release, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	now := time.Now()
	var status string
	switch action {
	case "pause":
		if !item.IsLive(now) && item.Status != appdomain.ReleaseStatusScheduled {
			return nil, apperrors.New(40938, http.StatusConflict, "只有下发中或待发布的版本可以暂停")
		}
		status = appdomain.ReleaseStatusPaused
	case "resume":
		if item.Status != appdomain.ReleaseStatusPaused {
			return nil, apperrors.New(40938, http.StatusConflict, "只有已暂停的版本可以恢复")
		}
		status = appdomain.ReleaseStatusPublished
	case "revoke":
		status = appdomain.ReleaseStatusRevoked
	default:
		return nil, apperrors.New(40000, http.StatusBadRequest, "未知操作")
	}
	var publishedAt *time.Time
	if status == appdomain.ReleaseStatusPublished {
		publishedAt = &now
	}
	reason = truncateRunes(strings.TrimSpace(reason), 200)
	if status == appdomain.ReleaseStatusPublished {
		reason = ""
	}
	if _, err := s.pg.SetReleaseStatus(ctx, appID, releaseID, status, reason, nil, publishedAt); err != nil {
		return nil, err
	}
	if status == appdomain.ReleaseStatusPublished {
		err = s.resumeRollout(ctx, item, now)
	} else {
		err = s.holdRollout(ctx, item)
	}
	if err != nil {
		return nil, err
	}
	detail := map[string]any{}
	if reason != "" {
		detail["reason"] = reason
	}
	s.history(ctx, item, map[string]string{"pause": appdomain.ReleaseActionPaused, "resume": appdomain.ReleaseActionResumed, "revoke": appdomain.ReleaseActionRevoked}[action], detail)
	s.Invalidate(appID)
	saved, err := s.Detail(ctx, appID, releaseID, baseURL)
	if err == nil {
		eventAction := map[string]string{"pause": "paused", "resume": "published", "revoke": "revoked"}[action]
		s.publishEvent(ctx, saved, eventAction)
	}
	return saved, err
}

func (s *ReleaseService) Delete(ctx context.Context, appID int64, releaseID int64) error {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return err
	}
	if item == nil {
		return releaseNotFound()
	}
	if item.IsLive(time.Now()) {
		return apperrors.New(40938, http.StatusConflict, "下发中的版本不能删除，请先撤回")
	}
	if _, err := s.pg.DeleteRelease(ctx, appID, releaseID); err != nil {
		return err
	}
	s.history(ctx, item, appdomain.ReleaseActionDeleted, map[string]any{"status": item.Status})
	s.Invalidate(appID)
	return nil
}

// Stats 漏斗统计；days 为 0 取默认窗口。
func (s *ReleaseService) Stats(ctx context.Context, appID int64, releaseID int64, days int) (*appdomain.ReleaseStats, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	if days <= 0 || days > 180 {
		days = releaseStatsDays
	}
	s.flush(ctx)
	stats, err := s.pg.ReleaseStats(ctx, releaseID, time.Now().In(s.location).AddDate(0, 0, 1-days))
	if err != nil {
		return nil, err
	}
	stats.Days = days
	for _, day := range stats.Daily {
		stats.Window.Offered += day.Offered
		stats.Window.Downloaded += day.Downloaded
		stats.Window.Installed += day.Installed
		stats.Window.Failed += day.Failed
		stats.Window.Dismissed += day.Dismissed
	}
	return stats, nil
}

func (s *ReleaseService) Overview(ctx context.Context, appID int64, baseURL string) (*appdomain.ReleaseOverview, error) {
	now := time.Now()
	s.flush(ctx)
	overview, err := s.pg.ReleaseOverviewCounts(ctx, appID, now.In(s.location))
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, candidate := range snap.releases {
		rel := *candidate.rel
		if !rel.IsLive(now) {
			continue
		}
		key := rel.Platform + "|"
		if rel.Channel != nil {
			key += rel.Channel.Code
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		// 快照是共享的，补下载地址前先复制安装包
		rel.Assets = slices.Clone(rel.Assets)
		s.decorate(ctx, &rel, baseURL, now)
		overview.Latest = append(overview.Latest, rel)
	}
	return overview, nil
}

// Simulate 以给定的客户端身份跑一遍检测，并给出每个候选版本的判定理由。
func (s *ReleaseService) Simulate(ctx context.Context, appID int64, client appdomain.ReleaseClient, baseURL string) (*appdomain.ReleaseSimulation, error) {
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return nil, err
	}
	viewer, err := s.viewer(ctx, appID, client, snap)
	if err != nil {
		return nil, err
	}
	result, decisions := checkCompiled(snap.releases, viewer, time.Now())
	s.resolvePublic(ctx, &result, baseURL)
	return &appdomain.ReleaseSimulation{Result: result, Decisions: decisions}, nil
}

// UploadAsset 把安装包推到所选存储（ConfigName 为存储配置名或存储池名，留空用应用默认存储）。
func (s *ReleaseService) UploadAsset(ctx context.Context, appID int64, baseURL string, input ReleaseAssetInput) (*ReleaseAssetUploadResult, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	if input.ContentLength <= 0 || input.ContentLength > releaseAssetMaxSize {
		return nil, apperrors.New(40045, http.StatusBadRequest, "安装包大小应在 2 GB 以内")
	}
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(input.FileName), "\\", "/"))
	ext := strings.ToLower(path.Ext(name))
	contentType := strings.TrimSpace(input.ContentType)
	if ext == ".apk" || contentType == "" || contentType == "application/octet-stream" {
		contentType = releaseContentType(ext)
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("apps/%d/releases/%s/%s-%s", appID, time.Now().UTC().Format("200601"), hex.EncodeToString(buf), safeObjectName(name))
	// 先算好再从头上传：上传失败会重读内容重试，边传边算得到的就不是文件的校验值了。
	sum := input.SHA256
	if sum == "" {
		hasher := sha256.New()
		if size, err := io.Copy(hasher, input.Content); err != nil {
			return nil, err
		} else if size != input.ContentLength {
			return nil, apperrors.New(40045, http.StatusBadRequest, "安装包内容不完整，请重新上传")
		}
		if _, err := input.Content.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		sum = hex.EncodeToString(hasher.Sum(nil))
	}
	stored, err := s.storage.UploadForApp(ctx, appID, storagedomain.UploadInput{
		AppID:         appID,
		ConfigName:    strings.TrimSpace(input.ConfigName),
		ObjectKey:     key,
		FileName:      name,
		ContentType:   contentType,
		ContentLength: input.ContentLength,
		CacheControl:  "public, max-age=31536000, immutable",
		Metadata:      map[string]string{"module": "app-release"},
		Content:       input.Content,
		UploadedBy:    input.UploadedBy,
		UploaderType:  "admin",
	})
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.ConfigID <= 0 || strings.TrimSpace(stored.Key) == "" {
		return nil, apperrors.New(50381, http.StatusServiceUnavailable, "存储返回结果异常")
	}
	reference := buildStorageReference(stored.ConfigID, stored.Key)
	return s.describeStorage(ctx, &ReleaseAssetUploadResult{
		Reference:   reference,
		DownloadURL: s.resolveAssetURL(ctx, appID, reference, baseURL),
		FileName:    name,
		FileSize:    input.ContentLength,
		SHA256:      sum,
		Abi:         guessAbi(name),
	}, stored.ConfigID), nil
}

// ReleaseAssetInput 经服务器上传的安装包。
type ReleaseAssetInput struct {
	ConfigName    string
	FileName      string
	ContentType   string
	ContentLength int64
	Content       io.ReadSeeker
	// SHA256 调用方已按 Content 算好的校验值，留空时这里算
	SHA256     string
	UploadedBy *int64
}

// ReleaseAssetDirectInput 准备直传安装包的参数。
type ReleaseAssetDirectInput struct {
	ConfigName  string
	FileName    string
	FileSize    int64
	ContentType string
	UploadedBy  *int64
}

// releaseAssetObjectKey 安装包的对象键：按月分目录，随机前缀防覆盖。
func releaseAssetObjectKey(appID int64, name string) (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("apps/%d/releases/%s/%s-%s", appID, time.Now().UTC().Format("200601"), hex.EncodeToString(buf), safeObjectName(name)), nil
}

// PrepareAssetUpload 为安装包签发浏览器直传地址。存储不支持直传时返回 mode=server，
// 控制台改走分片上传（release_upload.go）。
func (s *ReleaseService) PrepareAssetUpload(ctx context.Context, appID int64, input ReleaseAssetDirectInput) (*DirectUploadTicket, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	if input.FileSize <= 0 || input.FileSize > releaseAssetMaxSize {
		return nil, apperrors.New(40045, http.StatusBadRequest, "安装包大小应在 2 GB 以内")
	}
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(input.FileName), "\\", "/"))
	if name == "" || name == "." || name == "/" {
		return nil, apperrors.New(40000, http.StatusBadRequest, "缺少文件名")
	}
	ext := strings.ToLower(path.Ext(name))
	contentType := strings.TrimSpace(input.ContentType)
	if ext == ".apk" || contentType == "" || contentType == "application/octet-stream" {
		contentType = releaseContentType(ext)
	}
	key, err := releaseAssetObjectKey(appID, name)
	if err != nil {
		return nil, err
	}
	return s.storage.PrepareDirectUpload(ctx, appID, DirectUploadInput{
		ConfigName:  strings.TrimSpace(input.ConfigName),
		ObjectKey:   key,
		FileName:    name,
		ContentType: contentType,
		Size:        input.FileSize,
		UploadedBy:  input.UploadedBy,
		Metadata:    map[string]string{"module": "app-release"},
		// 大文件在慢网络上要传很久，给足一小时
		Expires: time.Hour,
	})
}

// CompleteAssetUpload 确认直传完成，返回与 UploadAsset 相同形状的结果。
//
// SHA-256 由浏览器在本地算好随请求带上：服务器没有经手文件内容，算不了；
// 对象存储只保证收到的字节数对得上。这与手填外链时的 SHA-256 一样属于发布者自述，
// 客户端下载后按它校验，填错只会让客户端拒绝安装，不会装上错误的包。
func (s *ReleaseService) CompleteAssetUpload(ctx context.Context, appID int64, baseURL string, token string, sha256Hex string) (*ReleaseAssetUploadResult, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	sha256Hex = strings.ToLower(strings.TrimSpace(sha256Hex))
	if sha256Hex != "" && !releaseSHA256Pattern.MatchString(sha256Hex) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "SHA-256 应为 64 位十六进制")
	}
	stored, err := s.storage.CompleteDirectUpload(ctx, appID, token)
	if err != nil {
		return nil, err
	}
	reference := buildStorageReference(stored.ConfigID, stored.Key)
	return s.describeStorage(ctx, &ReleaseAssetUploadResult{
		Reference:   reference,
		DownloadURL: s.resolveAssetURL(ctx, appID, reference, baseURL),
		FileName:    stored.FileName,
		FileSize:    stored.Size,
		SHA256:      sha256Hex,
		Abi:         guessAbi(stored.FileName),
	}, stored.ConfigID), nil
}

// ReleaseAssetUploadResult Reference 填进安装包的 url 字段。
type ReleaseAssetUploadResult struct {
	Reference   string `json:"reference"`
	DownloadURL string `json:"downloadUrl"`
	FileName    string `json:"fileName"`
	FileSize    int64  `json:"fileSize"`
	SHA256      string `json:"sha256"`
	Abi         string `json:"abi"`
	// StorageName / StorageProvider 实际写入的存储配置；指定存储池时是池里选中的那个成员
	StorageName     string `json:"storageName,omitempty"`
	StorageProvider string `json:"storageProvider,omitempty"`
}

// describeStorage 补上实际写入的存储。文件已经传好，查不到只是少一条说明。
func (s *ReleaseService) describeStorage(ctx context.Context, result *ReleaseAssetUploadResult, configID int64) *ReleaseAssetUploadResult {
	if cfg, err := s.pg.GetStorageConfigByID(ctx, configID); err == nil && cfg != nil {
		result.StorageName, result.StorageProvider = cfg.ConfigName, cfg.Provider
	}
	return result
}

// ReleaseStorageTargets 上传安装包时可选的存储，以及不指定时会写到哪里。
type ReleaseStorageTargets struct {
	Options []StorageWriteOption `json:"options"`
	// Default 不指定存储时的写入目标；没有可用存储时为空，原因在 DefaultError
	Default      *storagedomain.WriteTargetInfo `json:"default,omitempty"`
	DefaultError string                         `json:"defaultError,omitempty"`
}

// StorageTargets 上传安装包时可选的存储配置与存储池。
func (s *ReleaseService) StorageTargets(ctx context.Context, appID int64) (*ReleaseStorageTargets, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	options, err := s.storage.ListWriteOptions(ctx, appID)
	if err != nil {
		return nil, err
	}
	targets := &ReleaseStorageTargets{Options: options}
	if targets.Default, err = s.storage.DescribeWriteTarget(ctx, appID, ""); err != nil {
		appErr, ok := errors.AsType[*apperrors.AppError](err)
		if !ok {
			return nil, err
		}
		targets.DefaultError = appErr.Message
	}
	return targets, nil
}

/* ───────────────────── 客户端 ───────────────────── */

// Check 检测更新。下发时计一次曝光（同一个人一天只计一次）。
func (s *ReleaseService) Check(ctx context.Context, appID int64, client appdomain.ReleaseClient, baseURL string) (*appdomain.ReleaseCheckResult, error) {
	if client.VersionCode < 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "versionCode 无效")
	}
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return nil, err
	}
	viewer, err := s.viewer(ctx, appID, client, snap)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	result, _ := checkCompiled(snap.releases, viewer, now)
	s.counter.sight(appID, viewer.Client, now)
	if result.HasUpdate {
		s.resolvePublic(ctx, &result, baseURL)
		s.record(ctx, result.Release.ID, appdomain.ReleaseEventOffered, 0, releaseSubject(client), releaseDimensionsOf(viewer.Client, result.Release.VersionCode))
	}
	s.flushWhenFull(ctx)
	return &result, nil
}

// Latest 这个人此刻能拿到的最新版本（不比较版本码）。官网下载区用；没有返回 nil。
func (s *ReleaseService) Latest(ctx context.Context, appID int64, client appdomain.ReleaseClient, baseURL string) (*appdomain.PublicRelease, error) {
	items, err := s.visible(ctx, appID, client)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	public := publicRelease(&items[0])
	s.resolveAssets(ctx, appID, public.Assets, baseURL)
	stripAssetSources(public.Assets)
	return &public, nil
}

// History 这个人可见的版本历史，按版本码倒序分页。
func (s *ReleaseService) History(ctx context.Context, appID int64, client appdomain.ReleaseClient, page int, limit int, baseURL string) (map[string]any, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	items, err := s.visible(ctx, appID, client)
	if err != nil {
		return nil, err
	}
	total := len(items)
	start := min((page-1)*limit, total)
	end := min(start+limit, total)
	out := make([]appdomain.PublicRelease, 0, end-start)
	for i := start; i < end; i++ {
		public := publicRelease(&items[i])
		s.resolveAssets(ctx, appID, public.Assets, baseURL)
		stripAssetSources(public.Assets)
		out = append(out, public)
	}
	return map[string]any{
		"items": out, "page": page, "limit": limit, "total": total,
		"totalPages": (total + limit - 1) / limit,
	}, nil
}

// RecordEvent 客户端上报漏斗事件。版本必须是该应用下的，否则静默忽略 —— 上报不该成为探测版本存在与否的口子。
//
// detail 只对 failed 与 install_issue 有意义，其余事件带了也忽略；install_issue 必须带 detail。
func (s *ReleaseService) RecordEvent(ctx context.Context, appID int64, releaseID int64, event string, assetID int64, client appdomain.ReleaseClient, detail *appdomain.ReleaseInstallDetail) error {
	if _, ok := appdomain.ValidReleaseEvents[event]; !ok {
		return apperrors.New(40045, http.StatusBadRequest, "event 只能是 downloaded、installed、failed、dismissed 或 install_issue")
	}
	if event != appdomain.ReleaseEventFailed && event != appdomain.ReleaseEventInstallIssue {
		detail = nil
	}
	if detail != nil {
		normalized, err := normalizeInstallDetail(*detail)
		if err != nil {
			return err
		}
		detail = &normalized
	} else if event == appdomain.ReleaseEventInstallIssue {
		return apperrors.New(40045, http.StatusBadRequest, "install_issue 必须附带 install")
	}
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return err
	}
	var targetCode int64
	if index := slices.IndexFunc(snap.releases, func(c *compiledRelease) bool { return c.rel.ID == releaseID }); index >= 0 {
		targetCode = snap.releases[index].rel.VersionCode
	} else {
		item, err := s.pg.GetRelease(ctx, appID, releaseID)
		if err != nil || item == nil {
			return err
		}
		targetCode = item.VersionCode
	}
	subject := releaseSubject(client)
	if event != appdomain.ReleaseEventInstallIssue {
		s.record(ctx, releaseID, event, assetID, subject, s.eventDimensions(ctx, appID, client, detail, targetCode))
	}
	if detail != nil {
		s.recordInstallIssue(ctx, releaseID, event, *detail, subject)
	}
	return nil
}

const releaseInstallMessageMax = 120

// normalizeInstallDetail 校验安装方式与步骤，截断与归一自由文本，避免明细表的分组无限膨胀。
func normalizeInstallDetail(detail appdomain.ReleaseInstallDetail) (appdomain.ReleaseInstallDetail, error) {
	detail.Method = strings.ToLower(strings.TrimSpace(detail.Method))
	detail.Stage = strings.ToLower(strings.TrimSpace(detail.Stage))
	if _, ok := appdomain.ValidReleaseInstallMethods[detail.Method]; !ok {
		return detail, apperrors.New(40045, http.StatusBadRequest, "install.method 只能是 session、system、chooser 或 download")
	}
	if _, ok := appdomain.ValidReleaseInstallStages[detail.Stage]; !ok {
		return detail, apperrors.New(40045, http.StatusBadRequest, "install.stage 取值无效")
	}
	detail.Message = truncateRunes(strings.TrimSpace(detail.Message), releaseInstallMessageMax)
	detail.Brand = truncateRunes(strings.ToLower(strings.TrimSpace(detail.Brand)), 32)
	if detail.SDK < 0 || detail.SDK > 1000 {
		detail.SDK = 0
	}
	return detail, nil
}

// recordInstallIssue 计一次安装问题明细；同一主体同一天同一事件、同一步骤只计一次。
func (s *ReleaseService) recordInstallIssue(ctx context.Context, releaseID int64, event string, detail appdomain.ReleaseInstallDetail, subject string) {
	day := time.Now().In(s.location)
	if subject != "" && s.redis != nil {
		key := fmt.Sprintf("release:issue:%d:%s:%s:%s:%s:%s", releaseID, event, detail.Method, detail.Stage, day.Format("20060102"), subject)
		fresh, err := s.redis.SetNX(ctx, key, 1, releaseEventDedupeTTL).Result()
		if err == nil && !fresh {
			return
		}
	}
	s.counter.issue(releaseID, event, day.Format(time.DateOnly), detail)
}

// eventDimensions 上报里没带环境的（老客户端只报版本与事件），用这个主体最近一次检测时的环境补齐。
func (s *ReleaseService) eventDimensions(ctx context.Context, appID int64, client appdomain.ReleaseClient, detail *appdomain.ReleaseInstallDetail, targetCode int64) map[string]string {
	client = enrichReleaseClient(client)
	if detail != nil {
		client.Brand = cmp.Or(client.Brand, detail.Brand)
		client.OSVersion = cmp.Or(client.OSVersion, detail.SDK)
	}
	subject := releaseSubject(client)
	if subject != "" && (client.VersionCode == 0 || client.Brand == "" || clientOSVersion(&client) == "") {
		known, ok := s.counter.pending(appID, subject)
		if !ok {
			row, err := s.pg.ReleaseClientBySubject(ctx, appID, subject)
			if err == nil && row != nil {
				known = *row
			}
		}
		client.VersionCode = cmp.Or(client.VersionCode, known.VersionCode)
		client.Brand = cmp.Or(client.Brand, known.Brand)
		client.OSName = cmp.Or(client.OSName, known.OSName)
		if clientOSVersion(&client) == "" || client.OSVersionName == "" {
			client.OSVersionName, client.OSVersion = known.OSVersionName, cmp.Or(client.OSVersion, known.OSVersion)
		}
		client.Region = cmp.Or(known.Region, client.Region)
	}
	return releaseDimensionsOf(client, targetCode)
}

// Channels 客户端可见的渠道：开放自助加入的，以及他已经在的。
func (s *ReleaseService) Channels(ctx context.Context, appID int64, userID int64) ([]appdomain.ReleaseChannelView, error) {
	channels, err := s.pg.ListVersionChannels(ctx, appID)
	if err != nil {
		return nil, err
	}
	joined := map[int64]bool{}
	if userID > 0 {
		ids, err := s.pg.ReleaseUserChannelIDs(ctx, appID, userID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			joined[id] = true
		}
	}
	out := make([]appdomain.ReleaseChannelView, 0, len(channels))
	for _, channel := range channels {
		if !channel.Status || (!channel.SelfJoin && !channel.IsDefault && !joined[channel.ID]) {
			continue
		}
		out = append(out, appdomain.ReleaseChannelView{
			Code: channel.Code, Name: channel.Name, Description: channel.Description, Level: channel.Level,
			Color: channel.Color, IsDefault: channel.IsDefault, SelfJoin: channel.SelfJoin,
			Joined: channel.IsDefault || joined[channel.ID],
		})
	}
	return out, nil
}

// SetChannelMembership 自助加入或退出渠道。只对开放自助加入的渠道有效。
func (s *ReleaseService) SetChannelMembership(ctx context.Context, appID int64, userID int64, code string, join bool) ([]appdomain.ReleaseChannelView, error) {
	channel, err := s.pg.GetVersionChannelByCode(ctx, appID, strings.TrimSpace(code))
	if err != nil {
		return nil, err
	}
	if channel == nil || !channel.Status {
		return nil, apperrors.New(40431, http.StatusNotFound, "渠道不存在")
	}
	if !channel.SelfJoin || channel.IsDefault {
		return nil, apperrors.New(40338, http.StatusForbidden, "该渠道不支持自助加入或退出")
	}
	if join {
		err = s.pg.JoinVersionChannel(ctx, appID, channel.ID, userID)
	} else {
		err = s.pg.LeaveVersionChannel(ctx, appID, channel.ID, userID)
	}
	if err != nil {
		return nil, err
	}
	return s.Channels(ctx, appID, userID)
}

/* ───────────────────── 内部 ───────────────────── */

func (s *ReleaseService) visible(ctx context.Context, appID int64, client appdomain.ReleaseClient) ([]appdomain.Release, error) {
	snap, err := s.snapshot(ctx, appID)
	if err != nil {
		return nil, err
	}
	viewer, err := s.viewer(ctx, appID, client, snap)
	if err != nil {
		return nil, err
	}
	return visibleCompiled(snap.releases, viewer, time.Now()), nil
}

// flushWhenFull 积压过多时不等定时器，由后台立刻落库；没有后台循环（测试）时当场写。
func (s *ReleaseService) flushWhenFull(ctx context.Context) {
	if !s.counter.full() {
		return
	}
	if s.counter.flushMu.TryLock() {
		s.counter.flushMu.Unlock()
		go s.flush(context.WithoutCancel(ctx))
	}
}

// record 计一次漏斗事件；有主体时同一主体同一天同一事件只计一次。
func (s *ReleaseService) record(ctx context.Context, releaseID int64, event string, assetID int64, subject string, dimensions map[string]string) {
	day := time.Now().In(s.location)
	if subject != "" && s.redis != nil {
		key := fmt.Sprintf("release:event:%d:%s:%s:%s", releaseID, event, day.Format("20060102"), subject)
		fresh, err := s.redis.SetNX(ctx, key, 1, releaseEventDedupeTTL).Result()
		if err == nil && !fresh {
			return
		}
	}
	s.counter.event(releaseID, assetID, event, day.Format(time.DateOnly), dimensions)
}

func (s *ReleaseService) publishEvent(ctx context.Context, rel *appdomain.Release, action string) {
	if s.events == nil || rel == nil {
		return
	}
	if err := s.events.PublishAppEvent(ctx, rel.AppID, "release.changed", map[string]any{
		"action": action, "releaseId": rel.ID, "version": rel.Version,
		"versionCode": rel.VersionCode, "updateType": rel.UpdateType, "platform": rel.Platform,
	}); err != nil {
		s.log.Warn("publish release event failed", zap.Int64("appid", rel.AppID), zap.Error(err))
	}
}

// decorate 管理端视图：补实际状态与下载地址。Notes 只留作者正文，生成的「工具更新」一节去掉 ——
// 控制台的富文本编辑器会把注释标记丢掉，带着那一节回存就会叠两遍；工具变更另在 ToolChanges 里给出。
func (s *ReleaseService) decorate(ctx context.Context, rel *appdomain.Release, baseURL string, now time.Time) {
	rel.Notes = stripReleaseToolSection(rel.Notes)
	rel.EffectiveStatus = rel.Status
	if rel.IsLive(now) {
		rel.EffectiveStatus = appdomain.ReleaseStatusPublished
	}
	s.resolveAssets(ctx, rel.AppID, rel.Assets, baseURL)
}

// resolvePublic 解析检测结果里的下载地址并清掉落库值。result.Asset 指向 Release.Assets 内部，随之更新。
func (s *ReleaseService) resolvePublic(ctx context.Context, result *appdomain.ReleaseCheckResult, baseURL string) {
	if result.Release == nil {
		return
	}
	s.resolveAssets(ctx, 0, result.Release.Assets, baseURL)
	stripAssetSources(result.Release.Assets)
}

// resolveAssets 由落库值（外链或 storage:// 引用）填充可访问地址。
func (s *ReleaseService) resolveAssets(ctx context.Context, appID int64, assets []appdomain.ReleaseAsset, baseURL string) {
	for i := range assets {
		assets[i].DownloadURL = s.resolveAssetURL(ctx, appID, assets[i].URL, baseURL)
	}
}

func (s *ReleaseService) resolveAssetURL(ctx context.Context, appID int64, stored string, baseURL string) string {
	configID, objectKey, ok := parseStorageReference(stored)
	if !ok {
		return strings.TrimSpace(stored)
	}
	if s.storage == nil {
		return ""
	}
	link, err := s.storage.PermanentObjectLink(ctx, appID, configID, objectKey, true, path.Base(objectKey))
	if err != nil {
		s.log.Warn("resolve release asset url failed", zap.Int64("config_id", configID), zap.Error(err))
		return ""
	}
	if strings.HasPrefix(link, "/") {
		return strings.TrimRight(baseURL, "/") + link
	}
	return link
}

// prepareTargeting 归一并校验一份定向条件。
func prepareTargeting(t appdomain.ReleaseTargeting) (appdomain.ReleaseTargeting, error) {
	t = normalizeTargeting(t)
	if msg := appdomain.NormalizeReleaseRule(t.Rule); msg != "" {
		return t, apperrors.New(40045, http.StatusBadRequest, msg)
	}
	if t.Rule.IsEmpty() {
		t.Rule = nil
	}
	return t, validateTargeting(t)
}

func normalizeTargeting(t appdomain.ReleaseTargeting) appdomain.ReleaseTargeting {
	clean := func(values []string, upper bool) []string {
		out := make([]string, 0, len(values))
		for _, value := range values {
			value = strings.TrimSpace(value)
			if upper {
				value = strings.ToUpper(value)
			}
			if value != "" && !slices.Contains(out, value) {
				out = append(out, value)
			}
		}
		return out
	}
	ids := func(values []int64) []int64 {
		out := make([]int64, 0, len(values))
		for _, value := range values {
			if value > 0 && !slices.Contains(out, value) {
				out = append(out, value)
			}
		}
		return out
	}
	t.TesterUserIDs = ids(t.TesterUserIDs)
	t.ExcludeUserIDs = ids(t.ExcludeUserIDs)
	t.TesterDeviceIDs = clean(t.TesterDeviceIDs, false)
	t.ExcludeDeviceIDs = clean(t.ExcludeDeviceIDs, false)
	t.Regions = clean(t.Regions, true)
	t.Locales = clean(t.Locales, false)
	t.DeviceModels = clean(t.DeviceModels, false)
	t.Brands = clean(t.Brands, false)
	t.AudienceIDs = ids(t.AudienceIDs)
	t.ExcludeAudienceIDs = ids(t.ExcludeAudienceIDs)
	t.MinOSVersionName = strings.TrimSpace(t.MinOSVersionName)
	t.MaxOSVersionName = strings.TrimSpace(t.MaxOSVersionName)
	t.Abis = clean(t.Abis, false)
	for i := range t.Abis {
		t.Abis[i] = strings.ToLower(t.Abis[i])
	}
	return t
}

func validateTargeting(t appdomain.ReleaseTargeting) error {
	if t.MinOSVersion < 0 || t.MaxOSVersion < 0 || (t.MaxOSVersion > 0 && t.MinOSVersion > t.MaxOSVersion) {
		return apperrors.New(40045, http.StatusBadRequest, "系统版本范围无效")
	}
	for _, version := range []string{t.MinOSVersionName, t.MaxOSVersionName} {
		if version != "" && !appdomain.ValidVersionText(version) {
			return apperrors.New(40045, http.StatusBadRequest, "系统版本格式不正确："+version)
		}
	}
	if t.MinOSVersionName != "" && t.MaxOSVersionName != "" && appdomain.CompareVersionText(t.MinOSVersionName, t.MaxOSVersionName) > 0 {
		return apperrors.New(40045, http.StatusBadRequest, "系统版本范围无效")
	}
	if len(t.AudienceIDs)+len(t.ExcludeAudienceIDs) > 20 {
		return apperrors.New(40045, http.StatusBadRequest, "引用的人群不超过 20 个")
	}
	if t.MinSourceVersionCode < 0 || t.MaxSourceVersionCode < 0 ||
		(t.MaxSourceVersionCode > 0 && t.MinSourceVersionCode > t.MaxSourceVersionCode) {
		return apperrors.New(40045, http.StatusBadRequest, "来源版本范围无效")
	}
	if len(t.TesterUserIDs)+len(t.TesterDeviceIDs)+len(t.ExcludeUserIDs)+len(t.ExcludeDeviceIDs) > 5000 {
		return apperrors.New(40045, http.StatusBadRequest, "名单总数不超过 5000 条")
	}
	return nil
}

func normalizeReleaseAssets(inputs []appdomain.ReleaseAssetInput) ([]appdomain.ReleaseAssetInput, error) {
	if len(inputs) > releaseAssetMaxCount {
		return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("一个版本最多 %d 个安装包", releaseAssetMaxCount))
	}
	out := make([]appdomain.ReleaseAssetInput, 0, len(inputs))
	seen := map[string]bool{}
	for _, asset := range inputs {
		asset.Abi = strings.ToLower(strings.TrimSpace(asset.Abi))
		if asset.Abi == "" {
			asset.Abi = appdomain.ReleaseAssetUniversal
		}
		if !releaseAbiPattern.MatchString(asset.Abi) {
			return nil, apperrors.New(40045, http.StatusBadRequest, "安装包类型只能由小写字母、数字、- _ . 组成")
		}
		if seen[asset.Abi] {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("安装包类型 %s 重复", asset.Abi))
		}
		seen[asset.Abi] = true
		asset.Label = strings.TrimSpace(asset.Label)
		asset.URL = strings.TrimSpace(asset.URL)
		if _, _, isRef := parseStorageReference(asset.URL); !isRef {
			parsed, err := url.Parse(asset.URL)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
				return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("安装包 %s 的下载地址无效", asset.Abi))
			}
		}
		asset.SHA256 = strings.ToLower(strings.TrimSpace(asset.SHA256))
		if asset.SHA256 != "" && !releaseSHA256Pattern.MatchString(asset.SHA256) {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("安装包 %s 的 SHA-256 格式不正确", asset.Abi))
		}
		if asset.FileSize < 0 {
			asset.FileSize = 0
		}
		normalizeAssetMeta(asset.Meta)
		out = append(out, asset)
	}
	return out, nil
}

// normalizeAssetMeta 元信息来自安装包本身，长度不可控，逐项截断。
func normalizeAssetMeta(meta *appdomain.ReleaseAssetMeta) {
	if meta == nil {
		return
	}
	for value, limit := range map[*string]int{&meta.Kind: 20, &meta.FileName: 200, &meta.AppName: 120, &meta.PackageName: 200,
		&meta.VersionName: 64, &meta.MinOSLabel: 60, &meta.SignerSHA256: 64} {
		*value = truncateRunes(strings.TrimSpace(*value), limit)
	}
	if len(meta.NativeAbis) > 16 {
		meta.NativeAbis = meta.NativeAbis[:16]
	}
	for i := range meta.NativeAbis {
		meta.NativeAbis[i] = truncateRunes(meta.NativeAbis[i], 32)
	}
}

// releaseSummary 更新说明的纯文本摘要：客户端通知栏与列表用，不带 html2text 默认的 * 与 --- 修饰。
func releaseSummary(notes string) string {
	if strings.TrimSpace(notes) == "" {
		return ""
	}
	text, err := html2text.FromString(notes, html2text.Options{OmitLinks: true, TextOnly: true})
	if err != nil {
		text = notes
	}
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= noticeSummaryMaxRunes {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:noticeSummaryMaxRunes])) + "…"
}

func releaseContentType(ext string) string {
	switch ext {
	case ".apk":
		return "application/vnd.android.package-archive"
	case ".ipa":
		return "application/octet-stream"
	case ".exe", ".msi":
		return "application/x-msdownload"
	case ".dmg":
		return "application/x-apple-diskimage"
	case ".zip":
		return "application/zip"
	default:
		return "application/octet-stream"
	}
}

var unsafeObjectChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safeObjectName(name string) string {
	cleaned := strings.Trim(unsafeObjectChars.ReplaceAllString(name, "-"), "-.")
	if cleaned == "" {
		return "package"
	}
	if len(cleaned) > 96 {
		cleaned = cleaned[len(cleaned)-96:]
	}
	return cleaned
}

// guessAbi 从文件名猜安装包类型：voyage-release-1.0.0-arm64-v8a.apk → arm64-v8a。
func guessAbi(name string) string {
	lower := strings.ToLower(name)
	for _, abi := range []string{"arm64-v8a", "armeabi-v7a", "x86_64", "x86", "universal"} {
		if strings.Contains(lower, abi) {
			return abi
		}
	}
	return appdomain.ReleaseAssetUniversal
}
