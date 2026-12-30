package service

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
)

// 发布中心的检测引擎：纯函数，不碰数据库。
//
// 检测接口、官网「最新版本」、版本历史与控制台的「模拟检测」都走这一份判定 ——
// 让它们各写一遍，迟早会出现「控制台模拟说能收到、真机却收不到」的事。

const (
	releaseChangelogLimit   = 20
	releaseNextCheckDefault = 6 * 60 * 60
	releaseNextCheckForce   = 60 * 60
)

// releaseViewer 一次判定里「谁在看」：客户端环境加上他所在的渠道。
type releaseViewer struct {
	Client appdomain.ReleaseClient
	// ChannelIDs 显式加入的渠道（管理员分配或自助加入）
	ChannelIDs map[int64]bool
	// DefaultChannelID 默认渠道 = 所有人
	DefaultChannelID int64
	// Facts 登录用户的会员、等级、注册时间；未登录或没有规则用到时为 nil
	Facts *appdomain.ReleaseUserFacts
}

// releaseBucket 灰度分桶（0–9999）：同一个版本、同一个人永远落在同一个桶里，
// 放量从 10% 调到 30% 时，原来那 10% 的人仍然在里面。
// 以版本 ID 加盐：否则每次灰度都是同一批人先收到。
//
// 高两位沿用百分位时代的算法（hash % 100），低两位再细分：已经在灰度的版本换成万分位后，
// 进出名单的人一个都不变。
func releaseBucket(releaseID int64, subject string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strconv.FormatInt(releaseID, 10) + ":" + subject))
	sum := h.Sum32()
	return int(sum%100)*100 + int(sum/100%100)
}

func releaseSubject(client appdomain.ReleaseClient) string {
	if client.UserID > 0 {
		return "u:" + strconv.FormatInt(client.UserID, 10)
	}
	if device := strings.TrimSpace(client.DeviceID); device != "" {
		return "d:" + device
	}
	return ""
}

// compiledRelease 候选版本加上预处理过的定向条件。检测是热路径，名单动辄几千个，
// 编译成集合后每次判定都是常数次查找。
type compiledRelease struct {
	rel *appdomain.Release

	testerUsers, excludeUsers     map[int64]struct{}
	testerDevices, excludeDevices map[string]struct{}
	regions, brands, abis         map[string]struct{}
	locales, models               []string
	audiences, excludeAudiences   []releaseMatcher
	rule                          releaseMatcher
}

func compileRelease(rel *appdomain.Release, audiences map[int64]*appdomain.ReleaseAudience) *compiledRelease {
	t := &rel.Targeting
	c := &compiledRelease{
		rel:         rel,
		testerUsers: idSet(t.TesterUserIDs), excludeUsers: idSet(t.ExcludeUserIDs),
		testerDevices: textSet(t.TesterDeviceIDs, strings.TrimSpace), excludeDevices: textSet(t.ExcludeDeviceIDs, strings.TrimSpace),
		regions: textSet(t.Regions, foldKey), brands: textSet(t.Brands, foldKey), abis: textSet(t.Abis, foldKey),
		locales: localePrefixes(t.Locales),
	}
	for _, model := range t.DeviceModels {
		if key := foldKey(model); key != "" {
			c.models = append(c.models, key)
		}
	}
	if !t.Rule.IsEmpty() {
		c.rule = compileReleaseRule(*t.Rule)
	}
	// 引用的人群被删掉时按「谁都不在里面」处理：定向宁可少发，也不能因为删了人群就变成全量
	nobody := func(*releaseViewer, time.Time) bool { return false }
	compile := func(ids []int64) []releaseMatcher {
		out := make([]releaseMatcher, 0, len(ids))
		for _, id := range ids {
			if audience := audiences[id]; audience != nil {
				out = append(out, compileReleaseRule(audience.Rule))
			} else {
				out = append(out, nobody)
			}
		}
		return out
	}
	c.audiences, c.excludeAudiences = compile(t.AudienceIDs), compile(t.ExcludeAudienceIDs)
	return c
}

func compileReleases(items []appdomain.Release, audiences map[int64]*appdomain.ReleaseAudience) []*compiledRelease {
	out := make([]*compiledRelease, len(items))
	for i := range items {
		out[i] = compileRelease(&items[i], audiences)
	}
	return out
}

// evaluateRelease 判一个版本对这个人是否可下发。ignoreVersion 为真时不比较版本码（官网最新版本、历史）。
func evaluateRelease(rel *appdomain.Release, viewer releaseViewer, now time.Time, ignoreVersion bool) (bool, string, int) {
	return compileRelease(rel, nil).evaluate(&viewer, now, ignoreVersion)
}

func (c *compiledRelease) evaluate(viewer *releaseViewer, now time.Time, ignoreVersion bool) (bool, string, int) {
	rel, client := c.rel, &viewer.Client
	if !rel.IsLive(now) {
		if rel.Status == appdomain.ReleaseStatusScheduled {
			return false, "定时发布尚未到点", 0
		}
		return false, "未在下发状态", 0
	}
	if rel.Platform != "" && rel.Platform != "all" && !strings.EqualFold(rel.Platform, client.Platform) {
		return false, fmt.Sprintf("平台不符（版本为 %s）", rel.Platform), 0
	}
	if !ignoreVersion && rel.VersionCode <= client.VersionCode {
		return false, "不高于当前版本", 0
	}
	if rel.Channel != nil && rel.Channel.ID != viewer.DefaultChannelID && !viewer.ChannelIDs[rel.Channel.ID] {
		return false, fmt.Sprintf("不在渠道「%s」", rel.Channel.Name), 0
	}
	ok, tester, reason := c.target(viewer, now, ignoreVersion)
	if !ok || tester {
		return ok, reason, 0
	}
	return c.rollout(client)
}

// target 名单、可见范围与定向条件（不含灰度）。tester 为真表示命中内测名单，跳过灰度。
func (c *compiledRelease) target(viewer *releaseViewer, now time.Time, ignoreVersion bool) (ok, tester bool, reason string) {
	rel, client := c.rel, &viewer.Client
	t := &rel.Targeting
	device := strings.TrimSpace(client.DeviceID)
	if client.UserID > 0 && has(c.excludeUsers, client.UserID) {
		return false, false, "用户在排除名单"
	}
	if device != "" && has(c.excludeDevices, device) {
		return false, false, "设备在排除名单"
	}
	if (client.UserID > 0 && has(c.testerUsers, client.UserID)) || (device != "" && has(c.testerDevices, device)) {
		return true, true, "内测名单"
	}
	switch rel.Visibility {
	case appdomain.ReleaseVisibilityTesters:
		return false, false, "仅内测名单可见"
	case appdomain.ReleaseVisibilitySignedIn:
		if client.UserID <= 0 {
			return false, false, "仅登录用户可见"
		}
	}

	if len(c.regions) > 0 && !has(c.regions, foldKey(client.Region)) {
		return false, false, "地区不在定向范围"
	}
	if len(c.locales) > 0 && !localeHasPrefix(c.locales, client.Locale) {
		return false, false, "语言不在定向范围"
	}
	if len(c.brands) > 0 && !has(c.brands, foldKey(client.Brand)) {
		return false, false, "品牌不在定向范围"
	}
	if len(c.models) > 0 && !containsAny(foldKey(client.DeviceModel), c.models) {
		return false, false, "机型不在定向范围"
	}
	if len(c.abis) > 0 && !slices.ContainsFunc(client.Abis, func(abi string) bool { return has(c.abis, foldKey(abi)) }) {
		return false, false, "ABI 不在定向范围"
	}
	if t.MinOSVersion > 0 && client.OSVersion > 0 && client.OSVersion < t.MinOSVersion {
		return false, false, fmt.Sprintf("系统版本低于 %d", t.MinOSVersion)
	}
	if t.MaxOSVersion > 0 && client.OSVersion > t.MaxOSVersion {
		return false, false, fmt.Sprintf("系统版本高于 %d", t.MaxOSVersion)
	}
	if t.MinOSVersionName != "" || t.MaxOSVersionName != "" {
		current := clientOSVersion(client)
		switch {
		case current == "":
			return false, false, "没有上报系统版本"
		case t.MinOSVersionName != "" && appdomain.CompareVersionText(current, t.MinOSVersionName) < 0:
			return false, false, "系统版本低于 " + t.MinOSVersionName
		case t.MaxOSVersionName != "" && appdomain.CompareVersionText(current, t.MaxOSVersionName) > 0:
			return false, false, "系统版本高于 " + t.MaxOSVersionName
		}
	}
	if !ignoreVersion {
		if t.MinSourceVersionCode > 0 && client.VersionCode < t.MinSourceVersionCode {
			return false, false, "当前版本低于来源版本范围"
		}
		if t.MaxSourceVersionCode > 0 && client.VersionCode > t.MaxSourceVersionCode {
			return false, false, "当前版本高于来源版本范围"
		}
	}
	for _, match := range c.excludeAudiences {
		if match(viewer, now) {
			return false, false, "在排除人群"
		}
	}
	if len(c.audiences) > 0 && !slices.ContainsFunc(c.audiences, func(m releaseMatcher) bool { return m(viewer, now) }) {
		return false, false, "不在定向人群"
	}
	if c.rule != nil && !c.rule(viewer, now) {
		return false, false, "不符合自定义规则"
	}
	return true, false, ""
}

func (c *compiledRelease) rollout(client *appdomain.ReleaseClient) (bool, string, int) {
	bps := releaseBps(c.rel)
	if bps >= appdomain.ReleaseRolloutFull {
		return true, "全量下发", 0
	}
	if bps <= 0 {
		return false, "灰度比例为 0", 0
	}
	subject := releaseSubject(*client)
	if subject == "" {
		return false, "未登录且无设备标识，不参与灰度", 0
	}
	bucket := releaseBucket(c.rel.ID, subject)
	if bucket >= bps {
		return false, fmt.Sprintf("未进入灰度（位于 %s，放量 %s）", bucketText(bucket), appdomain.FormatReleaseBps(bps)), bucket
	}
	return true, fmt.Sprintf("进入灰度（位于 %s，放量 %s）", bucketText(bucket), appdomain.FormatReleaseBps(bps)), bucket
}

func bucketText(bucket int) string { return strconv.FormatFloat(float64(bucket)/100, 'f', 2, 64) + "%" }

// releaseBps 灰度比例。内存里只写了旧字段的（导入、测试）按百分比换算。
func releaseBps(rel *appdomain.Release) int {
	if rel.RolloutBps == 0 && rel.RolloutPct > 0 {
		return rel.RolloutPct * 100
	}
	return rel.RolloutBps
}

// checkReleases 从候选集（按版本码倒序）里挑出该下发的版本，合并跨越版本的说明与更新类型。
func checkReleases(candidates []appdomain.Release, viewer releaseViewer, now time.Time) (appdomain.ReleaseCheckResult, []appdomain.ReleaseDecision) {
	return checkCompiled(compileReleases(candidates, nil), &viewer, now)
}

func checkCompiled(candidates []*compiledRelease, viewer *releaseViewer, now time.Time) (appdomain.ReleaseCheckResult, []appdomain.ReleaseDecision) {
	result := appdomain.ReleaseCheckResult{
		CurrentVersionCode: viewer.Client.VersionCode,
		CheckedAt:          now,
		NextCheckAfter:     releaseNextCheckDefault,
	}
	decisions := make([]appdomain.ReleaseDecision, 0, len(candidates))
	eligible := make([]*appdomain.Release, 0, 4)
	for i := range candidates {
		rel := candidates[i].rel
		ok, reason, bucket := candidates[i].evaluate(viewer, now, false)
		decisions = append(decisions, appdomain.ReleaseDecision{
			ReleaseID: rel.ID, Version: rel.Version, VersionCode: rel.VersionCode,
			Eligible: ok, Reason: reason, Bucket: bucket,
		})
		if ok {
			eligible = append(eligible, rel)
		}
	}
	slices.SortStableFunc(eligible, func(a, b *appdomain.Release) int {
		switch {
		case a.VersionCode > b.VersionCode:
			return -1
		case a.VersionCode < b.VersionCode:
			return 1
		default:
			return 0
		}
	})
	if len(eligible) == 0 {
		return result, decisions
	}

	target := eligible[0]
	result.HasUpdate = true
	result.UpdateType = normalizeUpdateType(target.UpdateType)
	if result.UpdateType == appdomain.ReleaseUpdateForce {
		result.ForceReason = "release"
	}
	for i, rel := range eligible {
		if i < releaseChangelogLimit {
			result.Changelog = append(result.Changelog, appdomain.ReleaseChangelogEntry{
				Version: rel.Version, VersionCode: rel.VersionCode, Title: rel.Title,
				Summary: rel.Summary, Notes: rel.Notes,
				NotesFormat: releaseNotesFormatOf(rel.NotesFormat), NotesMarkdown: releaseNotesMarkdownOf(rel),
				ToolChanges: releaseToolChangesOf(rel),
				UpdateType:  normalizeUpdateType(rel.UpdateType), PublishedAt: rel.PublishedAt,
			})
		}
		if appdomain.ReleaseUpdateRank(rel.UpdateType) > appdomain.ReleaseUpdateRank(result.UpdateType) {
			result.UpdateType = normalizeUpdateType(rel.UpdateType)
			if result.UpdateType == appdomain.ReleaseUpdateForce {
				result.ForceReason = "skipped"
			}
		}
		if rel.MinSupportedCode > 0 && viewer.Client.VersionCode < rel.MinSupportedCode &&
			result.UpdateType != appdomain.ReleaseUpdateForce {
			result.UpdateType = appdomain.ReleaseUpdateForce
			result.ForceReason = "unsupported"
		}
	}
	if result.UpdateType == appdomain.ReleaseUpdateForce {
		result.NextCheckAfter = releaseNextCheckForce
	}
	public := publicRelease(target)
	result.Release = &public
	result.Asset = pickReleaseAsset(public.Assets, viewer.Client.Abis)
	return result, decisions
}

// visibleReleases 对这个人可见的版本（不比较版本码）：官网最新版本与版本历史用。
func visibleReleases(candidates []appdomain.Release, viewer releaseViewer, now time.Time) []appdomain.Release {
	return visibleCompiled(compileReleases(candidates, nil), &viewer, now)
}

func visibleCompiled(candidates []*compiledRelease, viewer *releaseViewer, now time.Time) []appdomain.Release {
	out := make([]appdomain.Release, 0, len(candidates))
	for i := range candidates {
		if ok, _, _ := candidates[i].evaluate(viewer, now, true); ok {
			out = append(out, *candidates[i].rel)
		}
	}
	return out
}

// pickReleaseAsset 按客户端 ABI 的偏好顺序挑包，没有匹配的退回通用包，再退回第一个。
func pickReleaseAsset(assets []appdomain.ReleaseAsset, abis []string) *appdomain.ReleaseAsset {
	if len(assets) == 0 {
		return nil
	}
	for _, abi := range abis {
		for i := range assets {
			if strings.EqualFold(assets[i].Abi, strings.TrimSpace(abi)) {
				return &assets[i]
			}
		}
	}
	for i := range assets {
		if assets[i].Abi == appdomain.ReleaseAssetUniversal {
			return &assets[i]
		}
	}
	return &assets[0]
}

func publicRelease(rel *appdomain.Release) appdomain.PublicRelease {
	// 副本里暂留落库地址：解析下载链接要用，出网前由 stripAssetSources 清掉
	assets := slices.Clone(rel.Assets)
	if assets == nil {
		assets = []appdomain.ReleaseAsset{}
	}
	return appdomain.PublicRelease{
		ID: rel.ID, Version: rel.Version, VersionCode: rel.VersionCode, Title: rel.Title,
		Notes: rel.Notes, NotesFormat: releaseNotesFormatOf(rel.NotesFormat), NotesMarkdown: releaseNotesMarkdownOf(rel),
		Summary: rel.Summary, ToolChanges: releaseToolChangesOf(rel), Platform: rel.Platform, MinOSVersion: rel.MinOSVersion,
		UpdateType: normalizeUpdateType(rel.UpdateType), Channel: rel.Channel, Assets: assets, PublishedAt: rel.PublishedAt,
	}
}

// stripAssetSources 清掉落库值（外链原文或 storage:// 引用）与安装包元信息，客户端只拿解析后的 downloadUrl。
func stripAssetSources(assets []appdomain.ReleaseAsset) {
	for i := range assets {
		assets[i].URL, assets[i].Meta = "", nil
	}
}

func normalizeUpdateType(value string) string {
	if _, ok := appdomain.ValidReleaseUpdateTypes[value]; ok {
		return value
	}
	return appdomain.ReleaseUpdateOptional
}
