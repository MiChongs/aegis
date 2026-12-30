package httptransport

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
	authdomain "aegis/internal/domain/auth"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 发布中心接口。
//
// 管理端：/api/admin/apps/:appkey/releases/*，权限 version:read / version:write。
// 网关：  /api/v1/apps/:appkey/releases/*，检测、最新版本、历史与事件上报免登录（带令牌则按用户定向），
//        渠道的自助加入与退出需要登录。
//
// 旧的 /versions、/version/check 与 /api/user/check-version 原样保留，后两者内部改走同一套检测引擎。

// AdminReleaseSaveRequest 新建 / 更新版本。字段缺省表示不修改；channelId 为 null 或 0 表示不限渠道。
type AdminReleaseSaveRequest struct {
	Version       *string `json:"version"`
	VersionCode   *int64  `json:"versionCode"`
	Title         *string `json:"title"`
	Notes         *string `json:"notes"`
	NotesFormat   *string `json:"notesFormat"`
	NotesMarkdown *string `json:"notesMarkdown"`
	// ToolChanges 按工具的变更，提交即整组替换；省略表示不修改。title 由服务端从工具目录补上，提交时可省略
	ToolChanges      []appdomain.ReleaseToolChange `json:"toolChanges"`
	Platform         *string                       `json:"platform"`
	MinOSVersion     *string                       `json:"minOsVersion"`
	UpdateType       *string                       `json:"updateType"`
	MinSupportedCode *int64                        `json:"minSupportedCode"`
	Visibility       *string                       `json:"visibility"`
	Targeting        *appdomain.ReleaseTargeting   `json:"targeting"`
	// RolloutBps 灰度比例（万分位，10000 = 全量），与旧字段 rolloutPct 同时给出时以它为准
	RolloutBps *int `json:"rolloutBps"`
	RolloutPct *int `json:"rolloutPct"`
	// RolloutPlan 分阶段放量计划与失败率熔断，省略表示不修改
	RolloutPlan *appdomain.ReleaseRolloutPlan `json:"rolloutPlan"`
	ChannelID   *int64                        `json:"channelId"`
	Assets      []appdomain.ReleaseAssetInput `json:"assets"`
}

// mutation 换成服务层的 ReleaseMutation。channelId 大于 0 才挂渠道；清空渠道（显式 null 或 0）由调用方按原始请求体判断。
func (req AdminReleaseSaveRequest) mutation(appID int64, releaseID int64, createdBy *int64) appdomain.ReleaseMutation {
	mutation := appdomain.ReleaseMutation{
		ID:               releaseID,
		AppID:            appID,
		Version:          req.Version,
		VersionCode:      req.VersionCode,
		Title:            req.Title,
		Notes:            req.Notes,
		NotesFormat:      req.NotesFormat,
		NotesMarkdown:    req.NotesMarkdown,
		ToolChanges:      req.ToolChanges,
		Platform:         req.Platform,
		MinOSVersion:     req.MinOSVersion,
		UpdateType:       req.UpdateType,
		MinSupportedCode: req.MinSupportedCode,
		Visibility:       req.Visibility,
		Targeting:        req.Targeting,
		RolloutBps:       req.RolloutBps,
		RolloutPct:       req.RolloutPct,
		RolloutPlan:      req.RolloutPlan,
		Assets:           req.Assets,
		CreatedBy:        createdBy,
	}
	if req.ChannelID != nil && *req.ChannelID > 0 {
		mutation.ChannelID = req.ChannelID
	}
	return mutation
}

// AdminReleaseImportItem 导入的一个历史版本：字段同新建，另带原始发布时间 publishedAt（必填，不能晚于现在）
// 与导入后的状态 status（published / paused / revoked，缺省 published）。
type AdminReleaseImportItem struct {
	AdminReleaseSaveRequest
	PublishedAt *time.Time `json:"publishedAt"`
	Status      string     `json:"status"`
}

// AdminReleaseImportRequest 导入历史版本：items 一次 1–200 个；skipExisting 为真时库里已有同平台同渠道同版本码的
// 略过（列在结果的 skipped 里），否则整批报错。
type AdminReleaseImportRequest struct {
	Items        []AdminReleaseImportItem `json:"items" binding:"required"`
	SkipExisting bool                     `json:"skipExisting"`
}

// AdminReleasePublishRequest publishAt 为空或已过去表示立即发布。
type AdminReleasePublishRequest struct {
	PublishAt *time.Time `json:"publishAt"`
}

// AdminReleaseRolloutRequest 手动调整灰度。rolloutBps 为万分位（50 = 0.5%）；只给旧字段 rolloutPct 时按百分比换算。
type AdminReleaseRolloutRequest struct {
	RolloutBps *int `json:"rolloutBps"`
	RolloutPct *int `json:"rolloutPct"`
}

// AdminReleaseTransitionRequest 暂停、恢复与撤回。reason 选填，显示在版本上并写进历史。
type AdminReleaseTransitionRequest struct {
	Reason string `json:"reason"`
}

// AdminReleaseNotesPreviewRequest 更新说明预览。format 为 markdown 时读 markdown，否则读 notes（HTML）。
type AdminReleaseNotesPreviewRequest struct {
	Format   string `json:"format"`
	Markdown string `json:"markdown"`
	Notes    string `json:"notes"`
	// ToolChanges 预览里同样接上由它生成的「工具更新」一节
	ToolChanges []appdomain.ReleaseToolChange `json:"toolChanges"`
}

// AdminToolCatalogSaveRequest 整份替换工具目录。source 记录这份目录从哪来（如提交号），只供控制台展示。
type AdminToolCatalogSaveRequest struct {
	Tools  []appdomain.ToolCatalogEntry `json:"tools" binding:"required"`
	Source string                       `json:"source"`
}

// AdminReleaseSimulateRequest 以某个客户端的身份模拟一次检测。
type AdminReleaseSimulateRequest struct {
	VersionCode int64    `json:"versionCode"`
	Platform    string   `json:"platform"`
	UserID      int64    `json:"userId"`
	DeviceID    string   `json:"deviceId"`
	Abis        []string `json:"abis"`
	OSVersion   int      `json:"osVersion"`
	DeviceModel string   `json:"deviceModel"`
	Locale      string   `json:"locale"`
	Region      string   `json:"region"`
	VersionName string   `json:"versionName"`
	OSName      string   `json:"osName"`
	// OSVersionName 系统版本号文字，如 17.2.1；Android 可以只给 osVersion（API level）
	OSVersionName string            `json:"osVersionName"`
	Brand         string            `json:"brand"`
	Country       string            `json:"country"`
	Province      string            `json:"province"`
	City          string            `json:"city"`
	ISP           string            `json:"isp"`
	Attributes    map[string]string `json:"attributes"`
}

// AppReleaseCheckQuery 检测更新的查询参数（仅用于接口文档）。abis 以逗号分隔、按偏好排序。
type AppReleaseCheckQuery struct {
	VersionCode int64  `json:"versionCode" form:"versionCode" binding:"required"`
	Platform    string `json:"platform" form:"platform"`
	Abis        string `json:"abis" form:"abis"`
	OSVersion   int    `json:"osVersion" form:"osVersion"`
	DeviceID    string `json:"deviceId" form:"deviceId"`
	Model       string `json:"model" form:"model"`
	Locale      string `json:"locale" form:"locale"`
	Region      string `json:"region" form:"region"`
	// VersionName 当前版本名
	VersionName string `json:"versionName" form:"versionName"`
	// OSName 系统名，如 iOS、HarmonyOS、Windows
	OSName string `json:"osName" form:"osName"`
	// OSVersionName 系统版本号文字，如 17.2.1
	OSVersionName string `json:"osVersionName" form:"osVersionName"`
	Brand         string `json:"brand" form:"brand"`
}

// AppReleaseLatestQuery 最新版本的查询参数（仅用于接口文档）。
type AppReleaseLatestQuery struct {
	Platform string `json:"platform" form:"platform"`
	DeviceID string `json:"deviceId" form:"deviceId"`
}

// AppReleaseHistoryQuery 版本历史的查询参数（仅用于接口文档）。
type AppReleaseHistoryQuery struct {
	Page     int    `json:"page" form:"page"`
	Limit    int    `json:"limit" form:"limit"`
	Platform string `json:"platform" form:"platform"`
	DeviceID string `json:"deviceId" form:"deviceId"`
}

// AppReleaseEventRequest 客户端漏斗上报。event：downloaded / installed / failed / dismissed。
type AppReleaseEventRequest struct {
	ReleaseID int64  `json:"releaseId" binding:"required"`
	Event     string `json:"event" binding:"required"`
	AssetID   int64  `json:"assetId"`
	DeviceID  string `json:"deviceId"`
	// 以下选填，供按来源版本、系统与品牌看漏斗；不带时用这台设备最近一次检测时的环境
	VersionCode   int64  `json:"versionCode"`
	OSName        string `json:"osName"`
	OSVersion     int    `json:"osVersion"`
	OSVersionName string `json:"osVersionName"`
	Brand         string `json:"brand"`
	// Install 安装现场，随 failed 与 install_issue 上报。
	Install *appdomain.ReleaseInstallDetail `json:"install"`
}

/* ───────────────────── 管理端 ───────────────────── */

func (h *Handler) releaseReady(c *gin.Context) bool {
	if h.release == nil {
		response.Error(c, http.StatusServiceUnavailable, 50390, "发布中心未启用")
		return false
	}
	return true
}

func releaseIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("rid"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "版本 ID 无效")
		return 0, false
	}
	return id, true
}

// AdminListReleases GET /api/admin/apps/:appkey/releases
func (h *Handler) AdminListReleases(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	channelID, _ := strconv.ParseInt(c.Query("channelId"), 10, 64)
	result, err := h.release.List(c.Request.Context(), appID, appdomain.ReleaseListQuery{
		Status:    c.Query("status"),
		Platform:  c.Query("platform"),
		ChannelID: channelID,
		Keyword:   c.Query("keyword"),
		Sort:      c.Query("sort"),
		Page:      queryInt(c, "page", 1),
		Limit:     queryInt(c, "limit", 20),
	}, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AdminReleaseOverview GET /api/admin/apps/:appkey/releases/overview
func (h *Handler) AdminReleaseOverview(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	result, err := h.release.Overview(c.Request.Context(), appID, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AdminCreateRelease POST /api/admin/apps/:appkey/releases
func (h *Handler) AdminCreateRelease(c *gin.Context) {
	h.saveRelease(c, 0)
}

// AdminUpdateRelease PUT /api/admin/apps/:appkey/releases/:rid
func (h *Handler) AdminUpdateRelease(c *gin.Context) {
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	h.saveRelease(c, id)
}

func (h *Handler) saveRelease(c *gin.Context, releaseID int64) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	raw, _ := snapshotRequestBody(c)
	var req AdminReleaseSaveRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	mutation := req.mutation(appID, releaseID, currentAdminID(c))
	if mutation.ChannelID == nil && (req.ChannelID != nil || explicitNullFields(raw, "channelId")["channelId"]) {
		mutation.ClearChannel = true
	}
	item, err := h.release.Save(releaseOperatorContext(c), mutation, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	status := http.StatusOK
	if releaseID == 0 {
		status = http.StatusCreated
	}
	response.Success(c, status, "保存成功", item)
}

// AdminImportReleases POST /api/admin/apps/:appkey/releases/import
//
// 导入历史版本，保留原始发布时间（见 docs/releases.md「导入历史版本」）。整批校验通过才写入，任何一项出错整批不写。
func (h *Handler) AdminImportReleases(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req AdminReleaseImportRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	createdBy := currentAdminID(c)
	items := make([]appdomain.ReleaseImportItem, 0, len(req.Items))
	for _, entry := range req.Items {
		item := appdomain.ReleaseImportItem{
			Mutation: entry.AdminReleaseSaveRequest.mutation(appID, 0, createdBy),
			Status:   strings.TrimSpace(entry.Status),
		}
		if entry.PublishedAt != nil {
			item.PublishedAt = *entry.PublishedAt
		}
		items = append(items, item)
	}
	result, err := h.release.Import(releaseOperatorContext(c), appID, items, req.SkipExisting, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "导入成功", result)
}

// AdminGetRelease GET /api/admin/apps/:appkey/releases/:rid
func (h *Handler) AdminGetRelease(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	item, err := h.release.Detail(c.Request.Context(), appID, id, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", item)
}

// AdminDeleteRelease DELETE /api/admin/apps/:appkey/releases/:rid
func (h *Handler) AdminDeleteRelease(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	if err := h.release.Delete(releaseOperatorContext(c), appID, id); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "删除成功", gin.H{"id": id})
}

// AdminPublishRelease POST /api/admin/apps/:appkey/releases/:rid/publish
func (h *Handler) AdminPublishRelease(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	var req AdminReleasePublishRequest
	if c.Request.ContentLength != 0 {
		if err := bind(c, &req); err != nil {
			response.Error(c, http.StatusBadRequest, 40000, err.Error())
			return
		}
	}
	item, err := h.release.Publish(releaseOperatorContext(c), appID, id, req.PublishAt, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	message := "已发布"
	if item.Status == appdomain.ReleaseStatusScheduled {
		message = "已设定定时发布"
	}
	response.Success(c, http.StatusOK, message, item)
}

func (h *Handler) transitionRelease(c *gin.Context, action string, message string) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	var req AdminReleaseTransitionRequest
	if c.Request.ContentLength != 0 {
		if err := bind(c, &req); err != nil {
			response.Error(c, http.StatusBadRequest, 40000, err.Error())
			return
		}
	}
	item, err := h.release.Transition(releaseOperatorContext(c), appID, id, action, req.Reason, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, message, item)
}

// AdminPauseRelease POST /api/admin/apps/:appkey/releases/:rid/pause
func (h *Handler) AdminPauseRelease(c *gin.Context) {
	h.transitionRelease(c, "pause", "已暂停下发")
}

// AdminResumeRelease POST /api/admin/apps/:appkey/releases/:rid/resume
func (h *Handler) AdminResumeRelease(c *gin.Context) {
	h.transitionRelease(c, "resume", "已恢复下发")
}

// AdminRevokeRelease POST /api/admin/apps/:appkey/releases/:rid/revoke
func (h *Handler) AdminRevokeRelease(c *gin.Context) { h.transitionRelease(c, "revoke", "已撤回") }

// AdminSetReleaseRollout PUT /api/admin/apps/:appkey/releases/:rid/rollout
func (h *Handler) AdminSetReleaseRollout(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	var req AdminReleaseRolloutRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	bps := 0
	switch {
	case req.RolloutBps != nil:
		bps = *req.RolloutBps
	case req.RolloutPct != nil:
		bps = *req.RolloutPct * 100
	default:
		response.Error(c, http.StatusBadRequest, 40000, "缺少 rolloutBps")
		return
	}
	item, err := h.release.SetRollout(releaseOperatorContext(c), appID, id, bps, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "灰度比例已更新", item)
}

// AdminReleaseStats GET /api/admin/apps/:appkey/releases/:rid/stats
func (h *Handler) AdminReleaseStats(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	id, ok := releaseIDParam(c)
	if !ok {
		return
	}
	stats, err := h.release.Stats(c.Request.Context(), appID, id, queryInt(c, "days", 14))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", stats)
}

// AdminSimulateRelease POST /api/admin/apps/:appkey/releases/simulate
func (h *Handler) AdminSimulateRelease(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req AdminReleaseSimulateRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.release.Simulate(c.Request.Context(), appID, appdomain.ReleaseClient{
		VersionCode: req.VersionCode, Platform: strings.ToLower(strings.TrimSpace(req.Platform)),
		UserID: req.UserID, DeviceID: req.DeviceID, Abis: req.Abis, OSVersion: req.OSVersion,
		DeviceModel: req.DeviceModel, Locale: req.Locale, Region: req.Region,
		VersionName: req.VersionName, OSName: req.OSName, OSVersionName: req.OSVersionName, Brand: req.Brand,
		Country: strings.ToUpper(strings.TrimSpace(req.Country)), Province: req.Province, City: req.City, ISP: req.ISP, Attributes: req.Attributes,
	}, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "模拟完成", result)
}

// AdminPreviewReleaseNotes POST /api/admin/apps/:appkey/releases/notes/preview
//
// 与保存走同一条渲染与净化，控制台的预览就是保存后客户端拿到的 HTML。
func (h *Handler) AdminPreviewReleaseNotes(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req AdminReleaseNotesPreviewRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	preview, err := h.release.PreviewReleaseNotes(c.Request.Context(), appID, req.Format, req.Markdown, req.Notes, req.ToolChanges)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", preview)
}

// AdminGetToolCatalog GET /api/admin/apps/:appkey/releases/tool-catalog
//
// 应用的工具目录：控制台选择工具用，保存工具变更时按它校验 toolId。还没推送过时 tools 为空。
func (h *Handler) AdminGetToolCatalog(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	catalog, err := h.release.ToolCatalog(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", catalog)
}

// AdminSaveToolCatalog PUT /api/admin/apps/:appkey/releases/tool-catalog
//
// 整份替换工具目录。由应用仓库的 CI 从源码推送（见 docs/releases.md「工具变更」）。
func (h *Handler) AdminSaveToolCatalog(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req AdminToolCatalogSaveRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	catalog, err := h.release.SaveToolCatalog(c.Request.Context(), appID, req.Tools, req.Source, currentAdminID(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "保存成功", catalog)
}

// AdminReleaseStorageTargets GET /api/admin/apps/:appkey/releases/storage-targets
// 上传安装包时可选的存储配置与存储池，以及不指定时的写入目标。
func (h *Handler) AdminReleaseStorageTargets(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	targets, err := h.release.StorageTargets(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", targets)
}

// AdminUploadReleaseAsset POST /api/admin/apps/:appkey/releases/assets（multipart，file 字段；config_name 选存储）
func (h *Handler) AdminUploadReleaseAsset(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "缺少上传文件")
		return
	}
	opened, err := file.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "读取上传文件失败")
		return
	}
	defer opened.Close()
	result, err := h.release.UploadAsset(c.Request.Context(), appID, requestBaseURL(c.Request), service.ReleaseAssetInput{
		ConfigName:    strings.TrimSpace(c.PostForm("config_name")),
		FileName:      file.Filename,
		ContentType:   strings.TrimSpace(file.Header.Get("Content-Type")),
		ContentLength: file.Size,
		Content:       opened,
		UploadedBy:    currentAdminID(c),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "上传成功", result)
}

type releaseAssetPresignRequest struct {
	FileName    string `json:"fileName" binding:"required"`
	FileSize    int64  `json:"fileSize" binding:"required"`
	ContentType string `json:"contentType"`
	ConfigName  string `json:"configName"`
}

// AdminPresignReleaseAsset POST /api/admin/apps/:appkey/releases/assets/presign
// 签发浏览器直传地址；存储不支持直传时 data.mode=server，控制台改走 multipart 上传。
func (h *Handler) AdminPresignReleaseAsset(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req releaseAssetPresignRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	ticket, err := h.release.PrepareAssetUpload(c.Request.Context(), appID, service.ReleaseAssetDirectInput{
		ConfigName: req.ConfigName, FileName: req.FileName, FileSize: req.FileSize,
		ContentType: req.ContentType, UploadedBy: currentAdminID(c),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", ticket)
}

type releaseAssetCompleteRequest struct {
	Token  string `json:"token" binding:"required"`
	SHA256 string `json:"sha256"`
}

// AdminCompleteReleaseAsset POST /api/admin/apps/:appkey/releases/assets/complete
func (h *Handler) AdminCompleteReleaseAsset(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req releaseAssetCompleteRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.release.CompleteAssetUpload(c.Request.Context(), appID, requestBaseURL(c.Request), req.Token, req.SHA256)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "上传成功", result)
}

/* ───────────────────── 网关 ───────────────────── */

// releaseClientFromQuery 从查询参数与（可选的）登录态拼出客户端身份。
func releaseClientFromQuery(c *gin.Context, appID int64) appdomain.ReleaseClient {
	client := appdomain.ReleaseClient{
		Platform:    strings.ToLower(strings.TrimSpace(c.DefaultQuery("platform", "android"))),
		DeviceID:    strings.TrimSpace(c.Query("deviceId")),
		DeviceModel: strings.TrimSpace(c.Query("model")),
		Locale:      strings.TrimSpace(c.Query("locale")),
		Region:      strings.TrimSpace(c.Query("region")),
		VersionName: c.Query("versionName"), OSName: c.Query("osName"), OSVersionName: c.Query("osVersionName"),
		Brand: c.Query("brand"), IP: c.ClientIP(), Attributes: releaseAttributesFromQuery(c),
	}
	client.VersionCode, _ = strconv.ParseInt(strings.TrimSpace(c.Query("versionCode")), 10, 64)
	client.OSVersion, _ = strconv.Atoi(strings.TrimSpace(c.Query("osVersion")))
	for _, abi := range strings.Split(c.Query("abis"), ",") {
		if abi = strings.TrimSpace(abi); abi != "" {
			client.Abis = append(client.Abis, abi)
		}
	}
	if session := gatewayReleaseSession(c); session != nil && session.AppID == appID {
		client.UserID = session.UserID
		if client.DeviceID == "" {
			client.DeviceID = session.DeviceID
		}
	}
	return client
}

// releaseAttributesFromQuery 接入方自定义属性：查询参数里 attr. 开头的那些，最多 20 个。
func releaseAttributesFromQuery(c *gin.Context) map[string]string {
	var out map[string]string
	for key, values := range c.Request.URL.Query() {
		name, ok := strings.CutPrefix(key, "attr.")
		if !ok || len(values) == 0 || len(values[0]) > 200 || !appdomain.ValidReleaseAttributeKey(name) || len(out) >= 20 {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = values[0]
	}
	return out
}

func gatewayReleaseSession(c *gin.Context) *authdomain.Session {
	value, ok := c.Get("auth.session")
	if !ok {
		return nil
	}
	session, _ := value.(*authdomain.Session)
	return session
}

// AppReleaseCheck GET /api/v1/apps/:appkey/releases/check
func (h *Handler) AppReleaseCheck(c *gin.Context) {
	app, _, ok := h.resolveGatewayApp(c)
	if !ok || !h.releaseReady(c) {
		return
	}
	if strings.TrimSpace(c.Query("versionCode")) == "" {
		response.Error(c, http.StatusBadRequest, 40000, "缺少 versionCode")
		return
	}
	result, err := h.release.Check(c.Request.Context(), app.ID, releaseClientFromQuery(c, app.ID), requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	message := "已是最新版本"
	if result.HasUpdate {
		message = "有新版本"
	}
	response.Success(c, http.StatusOK, message, result)
}

// AppReleaseLatest GET /api/v1/apps/:appkey/releases/latest
// 未登录时只返回公开且已全量的版本；登录后按该用户的渠道、定向与灰度返回。没有可用版本时 data 为 null。
func (h *Handler) AppReleaseLatest(c *gin.Context) {
	app, _, ok := h.resolveGatewayApp(c)
	if !ok || !h.releaseReady(c) {
		return
	}
	result, err := h.release.Latest(c.Request.Context(), app.ID, releaseClientFromQuery(c, app.ID), requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AppReleaseHistory GET /api/v1/apps/:appkey/releases
func (h *Handler) AppReleaseHistory(c *gin.Context) {
	app, _, ok := h.resolveGatewayApp(c)
	if !ok || !h.releaseReady(c) {
		return
	}
	result, err := h.release.History(c.Request.Context(), app.ID, releaseClientFromQuery(c, app.ID),
		queryInt(c, "page", 1), queryInt(c, "limit", 10), requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", result)
}

// AppReleaseEvent POST /api/v1/apps/:appkey/releases/events
func (h *Handler) AppReleaseEvent(c *gin.Context) {
	app, _, ok := h.resolveGatewayApp(c)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req AppReleaseEventRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	client := appdomain.ReleaseClient{
		DeviceID: strings.TrimSpace(req.DeviceID), IP: c.ClientIP(), VersionCode: max(req.VersionCode, 0),
		OSName: req.OSName, OSVersion: max(req.OSVersion, 0), OSVersionName: req.OSVersionName, Brand: req.Brand,
	}
	if session := gatewayReleaseSession(c); session != nil && session.AppID == app.ID {
		client.UserID = session.UserID
	}
	if err := h.release.RecordEvent(c.Request.Context(), app.ID, req.ReleaseID, strings.TrimSpace(req.Event), req.AssetID, client, req.Install); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已记录", gin.H{"recorded": true})
}

// AppReleaseChannels GET /api/v1/apps/:appkey/releases/channels（需登录）
func (h *Handler) AppReleaseChannels(c *gin.Context) {
	session, ok := h.releaseGatewayUser(c)
	if !ok {
		return
	}
	items, err := h.release.Channels(c.Request.Context(), session.AppID, session.UserID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", items)
}

// AppReleaseChannelJoin POST /api/v1/apps/:appkey/releases/channels/:code/join（需登录）
func (h *Handler) AppReleaseChannelJoin(c *gin.Context) { h.setReleaseChannel(c, true, "已加入") }

// AppReleaseChannelLeave POST /api/v1/apps/:appkey/releases/channels/:code/leave（需登录）
func (h *Handler) AppReleaseChannelLeave(c *gin.Context) { h.setReleaseChannel(c, false, "已退出") }

func (h *Handler) setReleaseChannel(c *gin.Context, join bool, message string) {
	session, ok := h.releaseGatewayUser(c)
	if !ok {
		return
	}
	items, err := h.release.SetChannelMembership(c.Request.Context(), session.AppID, session.UserID, c.Param("code"), join)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, message, items)
}

func (h *Handler) releaseGatewayUser(c *gin.Context) (*authdomain.Session, bool) {
	if !h.releaseReady(c) {
		return nil, false
	}
	session := gatewayReleaseSession(c)
	if session == nil {
		response.Error(c, http.StatusUnauthorized, 40100, "请先登录")
		return nil, false
	}
	return session, true
}

/* ───────────────────── 旧检测接口 ───────────────────── */

// checkVersionViaRelease 旧 /version/check 与 /api/user/check-version 的新实现：响应仍是 AppVersionCheckResult。
func (h *Handler) checkVersionViaRelease(c *gin.Context, query VersionCheckQuery, session *authdomain.Session) {
	client := appdomain.ReleaseClient{
		VersionCode: query.VersionCode,
		Platform:    strings.ToLower(strings.TrimSpace(query.Platform)),
		DeviceID:    strings.TrimSpace(c.Query("deviceId")),
		IP:          c.ClientIP(),
	}
	if client.Platform == "" || client.Platform == "all" {
		client.Platform = "android"
	}
	if session != nil && session.AppID == query.AppID {
		client.UserID = session.UserID
		if client.DeviceID == "" {
			client.DeviceID = session.DeviceID
		}
	}
	result, err := h.release.Check(c.Request.Context(), query.AppID, client, requestBaseURL(c.Request))
	if err != nil {
		h.writeError(c, err)
		return
	}
	if !result.HasUpdate || result.Release == nil {
		response.Error(c, http.StatusNotFound, 40430, "暂无新版本信息")
		return
	}
	rel := result.Release
	legacy := &appdomain.AppVersion{
		ID: rel.ID, AppID: query.AppID, Version: rel.Version, VersionCode: rel.VersionCode,
		Description: rel.Summary, ReleaseNotes: rel.Notes, ForceUpdate: result.UpdateType == appdomain.ReleaseUpdateForce,
		UpdateType: result.UpdateType, Platform: rel.Platform, MinOSVersion: rel.MinOSVersion, Status: appdomain.ReleaseStatusPublished,
	}
	if rel.Channel != nil {
		legacy.ChannelID = &rel.Channel.ID
		legacy.ChannelName = rel.Channel.Name
	}
	if rel.PublishedAt != nil {
		legacy.CreatedAt, legacy.UpdatedAt = *rel.PublishedAt, *rel.PublishedAt
	}
	if result.Asset != nil {
		legacy.DownloadURL, legacy.FileSize, legacy.FileHash = result.Asset.DownloadURL, result.Asset.FileSize, result.Asset.SHA256
		legacy.DownloadCount = result.Asset.DownloadCount
	}
	result2 := &appdomain.AppVersionCheckResult{Version: legacy}
	if rel.Channel != nil {
		result2.ChannelName = rel.Channel.Name
	}
	response.Success(c, http.StatusOK, "有新版本", result2)
}
