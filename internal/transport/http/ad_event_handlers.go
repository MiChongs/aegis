package httptransport

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"aegis/internal/domain/adevent"
	"aegis/internal/service"
	"aegis/pkg/response"
)

// 广告事件（docs/ad-metrics.md）：用户端上报每一次广告尝试，管理端看指标看板、分组、明细与单个用户。

// ── DTO ──

// AdEventRequest 一次广告尝试的事实。eventId 由客户端生成（8–64 位字母数字 _ -），重传不会重复记录。
//
// 结局（completed / skipped / clicked / load_failed …）由服务端按这些事实判定，客户端不报。
// adUserId 是这次广告发生时登录账号的广告用户标识（/ads/policy、/ads/rewarded 下发的那一个），
// 记录按它挂到账号上，换账号或退出登录后补报也不会记错人；未登录时不带。
type AdEventRequest struct {
	EventID     string `json:"eventId"`
	Format      string `json:"format"`
	Scene       string `json:"scene"`
	PlacementID string `json:"placementId"`
	AdUserID    string `json:"adUserId"`
	Anonymous   bool   `json:"anonymous"`
	// Result ok / failed / timeout / cancelled / unavailable
	Result string `json:"result"`
	// Stage 失败或中止在哪一步：init / load / show
	Stage     string `json:"stage"`
	Loaded    bool   `json:"loaded"`
	Cached    bool   `json:"cached"`
	Shown     bool   `json:"shown"`
	Clicked   bool   `json:"clicked"`
	Completed bool   `json:"completed"`
	Rewarded  bool   `json:"rewarded"`
	Verified  *bool  `json:"verified"`
	TransID   string `json:"transId"`
	ErrorCode string `json:"errorCode"`
	ErrorMsg  string `json:"errorMessage"`
	LoadMs    int    `json:"loadMs"`
	ShowMs    int    `json:"showMs"`
	// 聚合平台给出的实际填充网络与 eCPM 原值
	NetworkID          string     `json:"networkId"`
	NetworkName        string     `json:"networkName"`
	NetworkPlacementID string     `json:"networkPlacementId"`
	ECPM               string     `json:"ecpm"`
	Currency           string     `json:"currency"`
	AppVersion         string     `json:"appVersion"`
	OccurredAt         *time.Time `json:"occurredAt"`
}

// AdEventReportRequest 一批广告事件（最多 50 条）。
type AdEventReportRequest struct {
	Events   []AdEventRequest `json:"events" binding:"required"`
	DeviceID string           `json:"deviceId"`
}

// ── 用户端 ──

// AppReportAdEvents 上报一批广告事件。免登录可用：记录按自带的广告用户标识挂账号，
// 没带时用上报令牌的账号（除非声明了 anonymous），都没有时只有设备标识。
func (h *Handler) AppReportAdEvents(c *gin.Context) {
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req AdEventReportRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	var userID int64
	if session := gatewayReleaseSession(c); session != nil && session.AppID == app.ID {
		userID = session.UserID
	}
	deviceID, _ := h.resolveGatewayDevice(c, req.DeviceID, "")
	events := make([]adevent.Input, 0, len(req.Events))
	for _, item := range req.Events {
		events = append(events, adevent.Input{
			EventID: item.EventID, Format: item.Format, Scene: item.Scene, PlacementID: item.PlacementID,
			AdUserID: item.AdUserID, Anonymous: item.Anonymous, Result: item.Result, Stage: item.Stage,
			Loaded: item.Loaded, Cached: item.Cached, Shown: item.Shown, Clicked: item.Clicked,
			Completed: item.Completed, Rewarded: item.Rewarded, Verified: item.Verified, TransID: item.TransID,
			ErrorCode: item.ErrorCode, ErrorMsg: item.ErrorMsg, LoadMs: item.LoadMs, ShowMs: item.ShowMs,
			NetworkID: item.NetworkID, NetworkName: item.NetworkName, NetworkPID: item.NetworkPlacementID,
			ECPM: item.ECPM, Currency: item.Currency, AppVersion: item.AppVersion, OccurredAt: item.OccurredAt,
		})
	}
	extra := deviceExtraFromHeaders(c)
	result, err := h.adPolicy.Events().Report(c.Request.Context(), adevent.ReportInput{
		AppID:       app.ID,
		TokenUserID: userID,
		Client: adevent.Client{
			DeviceID:   deviceID,
			ClientIP:   c.ClientIP(),
			AppVersion: extra.AppVersion,
			Platform:   resolveDevicePlatform(c),
			OSVersion:  extra.OSVersion,
			Brand:      firstNonEmpty(extra.Brand, extra.Manufacturer),
		},
		Events: events,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已记录", result)
}

// ── 管理端 ──

// adMetricsQuery 读取看板、分组与明细共用的筛选参数。
func adMetricsQuery(c *gin.Context, appID int64) service.MetricsQuery {
	query := service.MetricsQuery{
		Filter: adevent.Filter{
			AppID:       appID,
			Format:      strings.TrimSpace(c.Query("format")),
			Scene:       strings.TrimSpace(c.Query("scene")),
			PlacementID: strings.TrimSpace(c.Query("placementId")),
			NetworkName: strings.TrimSpace(c.Query("network")),
			AppVersion:  strings.TrimSpace(c.Query("appVersion")),
			Platform:    strings.TrimSpace(c.Query("platform")),
			Outcome:     strings.TrimSpace(c.Query("outcome")),
		},
		Days:     parsePositiveInt(c.Query("days"), 0),
		Interval: strings.TrimSpace(c.Query("interval")),
		Timezone: strings.TrimSpace(c.Query("tz")),
	}
	query.UserID, _ = strconv.ParseInt(c.Query("userId"), 10, 64)
	if signedIn, set := parseOptionalBool(c.Query("signedIn")); set {
		query.SignedIn = &signedIn
	}
	if start, end := parseRewardedAdRange(c.Query("start"), c.Query("end")); start != nil && end != nil {
		query.Start, query.End = *start, *end
	}
	return query
}

// AdminAdMetrics 广告数据看板：汇总与环比、趋势、各结局、时长分布、失败原因。
func (h *Handler) AdminAdMetrics(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	report, err := h.adPolicy.Events().Metrics(c.Request.Context(), adMetricsQuery(c, appID))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", report)
}

// AdminAdMetricsBreakdown 按一个维度（dimension）分组的指标。
func (h *Handler) AdminAdMetricsBreakdown(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	breakdown, err := h.adPolicy.Events().Breakdown(c.Request.Context(), adMetricsQuery(c, appID),
		strings.TrimSpace(c.Query("dimension")))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", breakdown)
}

// AdminListAdEvents 广告事件明细（筛选同看板，另有 keyword / page / limit；不给时间时不限）。
func (h *Handler) AdminListAdEvents(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	metrics := adMetricsQuery(c, appID)
	page, err := h.adPolicy.Events().ListEvents(c.Request.Context(), adevent.Query{
		Filter:  metrics.Filter,
		Keyword: strings.TrimSpace(c.Query("keyword")),
		Page:    parsePositiveInt(c.Query("page"), 1),
		Limit:   parsePositiveInt(c.Query("limit"), 20),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", page)
}

// AdminUserAdMetrics 一个用户的广告情况：全部 / 开屏 / 激励视频的指标、最近记录与用过的设备。
func (h *Handler) AdminUserAdMetrics(c *gin.Context) {
	appID, userID, ok := cloudUserParams(c, h)
	if !ok {
		return
	}
	metrics, err := h.adPolicy.Events().UserMetrics(c.Request.Context(), appID, userID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", metrics)
}
