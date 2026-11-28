package httptransport

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	remote "aegis/internal/domain/remote"
	"aegis/internal/service"
	"aegis/pkg/remoteticket"
	"aegis/pkg/response"
)

// 远程控制（docs/remote-control.md，契约 Voyage 仓库 remote/docs/protocol.md）。业务规则全在 RemoteService。
//
// 「当前设备」一律取会话签发时的设备号，其次 X-Device-Id；请求体里的设备号不被采信（同云服务）。
// 节点接口与 JWKS 回原样 JSON、不套响应信封：会合服务与中继节点按契约读顶层字段，验签库按 RFC 7517 读 JWKS。

// ── DTO ──

// remoteFlexString 接受 JSON 字符串或数字（设备码、号码有的客户端按数字发）。
type remoteFlexString string

// UnmarshalJSON 字符串原样收，数字转成十进制文本。
func (s *remoteFlexString) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*s = ""
		return nil
	}
	if data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*s = remoteFlexString(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return err
	}
	*s = remoteFlexString(number.String())
	return nil
}

// RemoteDeviceSettingsRequest 4.1 settings：没带的字段保留原值。
type RemoteDeviceSettingsRequest struct {
	Enabled            *bool     `json:"enabled"`
	AllowSameAccount   *bool     `json:"allowSameAccount"`
	SameAccountConfirm *bool     `json:"sameAccountConfirm"`
	AllowOtherAccounts *bool     `json:"allowOtherAccounts"`
	ApproveMode        *string   `json:"approveMode"`
	AllowRelay         *bool     `json:"allowRelay"`
	NumberTarget       *bool     `json:"numberTarget"`
	Permissions        *[]string `json:"permissions"`
}

// RemoteDeviceProofRequest 设备持钥证明：ts 毫秒，sig 为设备私钥对约定串的 Ed25519 签名（base64）。
type RemoteDeviceProofRequest struct {
	TS  int64  `json:"ts"`
	Sig string `json:"sig"`
}

// RemoteDeviceRequest 4.1 登记本机。
type RemoteDeviceRequest struct {
	Name          string                       `json:"name"`
	Platform      string                       `json:"platform" binding:"required"`
	OS            string                       `json:"os"`
	OSVersion     string                       `json:"osVersion"`
	AppVersion    string                       `json:"appVersion"`
	EngineVersion string                       `json:"engineVersion"`
	PK            string                       `json:"pk" binding:"required"`
	Capabilities  map[string]any               `json:"capabilities"`
	Settings      *RemoteDeviceSettingsRequest `json:"settings"`
	Proof         *RemoteDeviceProofRequest    `json:"proof"`
}

// RemoteRenameRequest 给设备改名。
type RemoteRenameRequest struct {
	Name string `json:"name" binding:"required"`
}

// RemoteConnectTargetRequest 连接目标：deviceId / remoteId / number 三选一。
type RemoteConnectTargetRequest struct {
	DeviceID string           `json:"deviceId"`
	RemoteID remoteFlexString `json:"remoteId"`
	Number   remoteFlexString `json:"number"`
}

// RemoteConnectRequest 4.3 发起连接。
type RemoteConnectRequest struct {
	Target RemoteConnectTargetRequest `json:"target"`
	Route  string                     `json:"route"`
	Kind   string                     `json:"kind"`
}

// RemoteSessionReportRequest 4.4 会话报告（时间为毫秒时间戳）。
type RemoteSessionReportRequest struct {
	Role         string `json:"role" binding:"required"`
	Path         string `json:"path"`
	StartedAt    int64  `json:"startedAt"`
	EndedAt      int64  `json:"endedAt"`
	EndReason    string `json:"endReason"`
	AuthFailures int    `json:"authFailures"`
	BytesIn      int64  `json:"bytesIn"`
	BytesOut     int64  `json:"bytesOut"`
	AvgRTTMs     int    `json:"avgRttMs"`
	Codec        string `json:"codec"`
}

// RemoteAbuseRequest 被控端举报。
type RemoteAbuseRequest struct {
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

// RemoteSessionsQuery 我的会话记录。
type RemoteSessionsQuery struct {
	Role     string `json:"role" form:"role"`
	Page     int    `json:"page" form:"page"`
	PageSize int    `json:"pageSize" form:"pageSize"`
}

// ── 公共 ──

func (h *Handler) remoteReady(c *gin.Context) bool {
	if h.remote == nil {
		response.Error(c, http.StatusServiceUnavailable, 42339, "远程控制服务暂不可用")
		return false
	}
	return true
}

// remoteCaller 登录时按账号，没登录时按设备号（会话设备号，其次 X-Device-Id）。
func remoteCaller(c *gin.Context) service.RemoteCaller {
	caller := service.RemoteCaller{}
	sessionDevice := ""
	if session, ok := authSession(c); ok {
		caller.UserID = session.UserID
		sessionDevice = session.DeviceID
	}
	caller.DeviceID = syncDeviceID(c, sessionDevice)
	return caller
}

func (h *Handler) remoteAvatar(c *gin.Context, appID int64) service.AvatarResolver {
	if h.avatar == nil {
		return nil
	}
	return h.giftAvatarResolver(c, appID)
}

// ── 用户端 ──

// AppRemoteRegisterDevice PUT /remote/device 登记本机（可不登录）：回设备码、主人、号码目标、设备票据、会合服务与 JWKS。
func (h *Handler) AppRemoteRegisterDevice(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req RemoteDeviceRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	caller := remoteCaller(c)
	in := service.RemoteRegisterInput{
		App: app, UserID: caller.UserID, DeviceID: caller.DeviceID, IP: c.ClientIP(), Name: req.Name, Platform: req.Platform,
		OS: req.OS, OSVersion: req.OSVersion, AppVersion: req.AppVersion, EngineVersion: req.EngineVersion, PK: req.PK,
		Capabilities: req.Capabilities,
	}
	if s := req.Settings; s != nil {
		in.Settings = remote.SettingsPatch{Enabled: s.Enabled, AllowSameAccount: s.AllowSameAccount, SameAccountConfirm: s.SameAccountConfirm,
			AllowOtherAccounts: s.AllowOtherAccounts, ApproveMode: s.ApproveMode, AllowRelay: s.AllowRelay, NumberTarget: s.NumberTarget,
			Permissions: s.Permissions}
	}
	if req.Proof != nil {
		in.ProofTS, in.ProofSig = req.Proof.TS, req.Proof.Sig
	}
	out, err := h.remote.RegisterDevice(c.Request.Context(), in)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "ok", out)
}

// AppRemoteDevices GET /remote/devices 我的设备（含我的远航号码）。
func (h *Handler) AppRemoteDevices(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	caller := remoteCaller(c)
	out, err := h.remote.MyDevices(c.Request.Context(), app, caller.UserID, caller.DeviceID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AppRemoteRenameDevice PUT /remote/devices/{deviceId} 改名。
func (h *Handler) AppRemoteRenameDevice(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req RemoteRenameRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	out, err := h.remote.RenameDevice(c.Request.Context(), app, remoteCaller(c).UserID, c.Param("deviceId"), req.Name)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "设备已改名", out)
}

// AppRemoteUnbindDevice DELETE /remote/devices/{deviceId} 解绑（设备仍可凭设备码 + 密码被连）。
func (h *Handler) AppRemoteUnbindDevice(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	if err := h.remote.UnbindDevice(c.Request.Context(), app, remoteCaller(c).UserID, c.Param("deviceId")); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "设备已解绑", gin.H{"deviceId": c.Param("deviceId")})
}

// AppRemoteSetNumberTarget PUT /remote/devices/{deviceId}/number-target 设为号码连接的目标。
func (h *Handler) AppRemoteSetNumberTarget(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	caller := remoteCaller(c)
	out, err := h.remote.SetNumberTarget(c.Request.Context(), app, caller.UserID, c.Param("deviceId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range out.Items {
		out.Items[i].Current = caller.DeviceID != "" && out.Items[i].DeviceID == caller.DeviceID
	}
	response.Success(c, http.StatusOK, "已设为号码连接的设备", out)
}

// AppRemoteConnect POST /remote/connect 发起连接：签连接票据（及中继放行凭证、TURN 凭据）。
func (h *Handler) AppRemoteConnect(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	session, ok := authSession(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, 40100, "未登录")
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req RemoteConnectRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	out, err := h.remote.Connect(c.Request.Context(), service.RemoteConnectInput{
		App: app, Session: session, DeviceID: syncDeviceID(c, session.DeviceID), IP: c.ClientIP(), UserAgent: c.Request.UserAgent(),
		Target: service.RemoteConnectTarget{DeviceID: strings.TrimSpace(req.Target.DeviceID), RemoteID: strings.TrimSpace(string(req.Target.RemoteID)),
			Number: strings.TrimSpace(string(req.Target.Number))},
		Route: req.Route, Kind: req.Kind, Avatar: h.remoteAvatar(c, app.ID),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "ok", out)
}

// AppRemoteReportSession POST /remote/sessions/{sid}/report 一方的会话报告（登录或仅设备）。
func (h *Handler) AppRemoteReportSession(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req RemoteSessionReportRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	out, err := h.remote.ReportSession(c.Request.Context(), app, remoteCaller(c), c.Param("sid"), service.RemoteReportInput{
		Role: req.Role, Path: req.Path, StartedAt: req.StartedAt, EndedAt: req.EndedAt, EndReason: req.EndReason,
		AuthFailures: req.AuthFailures, BytesIn: req.BytesIn, BytesOut: req.BytesOut, AvgRTTMs: req.AvgRTTMs, Codec: req.Codec,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AppRemoteSessions GET /remote/sessions 我发起的与连入我设备的会话记录。
func (h *Handler) AppRemoteSessions(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var q RemoteSessionsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	items, total, err := h.remote.MySessions(c.Request.Context(), app, remoteCaller(c).UserID, q.Role, q.Page, q.PageSize,
		h.remoteAvatar(c, app.ID))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items, "total": total})
}

// AppRemoteReportAbuse POST /remote/sessions/{sid}/abuse 被控端举报（登录或仅设备）。
func (h *Handler) AppRemoteReportAbuse(c *gin.Context) {
	if !h.remoteReady(c) {
		return
	}
	app, _, ok := h.resolveGatewayApp(c)
	if !ok {
		return
	}
	var req RemoteAbuseRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	out, err := h.remote.ReportAbuse(c.Request.Context(), app, remoteCaller(c), c.Param("sid"),
		service.RemoteAbuseInput{Reason: req.Reason, Detail: req.Detail})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已举报", out)
}

// ── 公开：票据公钥 ──

// RemoteJWKS GET /api/remote/jwks.json 远控票据公钥（RFC 7517 原样格式，不套响应信封）。公开、可缓存。
func (h *Handler) RemoteJWKS(c *gin.Context) {
	if h.remote == nil {
		c.JSON(http.StatusNotFound, gin.H{"keys": []any{}})
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.JSON(http.StatusOK, h.remote.JWKS())
}

// ── 节点接口 ──

const remoteNodeBodyLimit = 2 << 20

// remoteNode 读请求体并认证节点；失败时已经写好 401 / 413。
func (h *Handler) remoteNode(c *gin.Context) (*remote.Node, []byte, bool) {
	if h.remote == nil {
		response.Error(c, http.StatusServiceUnavailable, 42339, "远程控制服务暂不可用")
		return nil, nil, false
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, remoteNodeBodyLimit+1))
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "读取请求体失败")
		return nil, nil, false
	}
	if len(body) > remoteNodeBodyLimit {
		response.Error(c, http.StatusRequestEntityTooLarge, 41300, "请求体过大")
		return nil, nil, false
	}
	node, err := h.remote.AuthenticateNode(c.Request.Context(), service.RemoteNodeAuth{
		NodeID: c.GetHeader(remoteticket.HeaderNode), Timestamp: c.GetHeader(remoteticket.HeaderTimestamp),
		Nonce: c.GetHeader(remoteticket.HeaderNonce), Signature: c.GetHeader(remoteticket.HeaderSignature),
		// 签名串里的 PATH 是接口路径本身（/api/remote/node/heartbeat），不含部署前缀与查询串：取注册的路由模式
		Method: c.Request.Method, Path: c.FullPath(), Body: body,
	})
	if err != nil {
		h.writeError(c, err)
		return nil, nil, false
	}
	return node, body, true
}

// RemoteNodeHeartbeat POST /api/remote/node/heartbeat 节点心跳（每 15 秒）：回 JWKS、节点配置与待执行的命令。
func (h *Handler) RemoteNodeHeartbeat(c *gin.Context) {
	node, body, ok := h.remoteNode(c)
	if !ok {
		return
	}
	var hb remote.Heartbeat
	if err := json.Unmarshal(body, &hb); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "心跳不是合法的 JSON")
		return
	}
	reply, err := h.remote.Heartbeat(c.Request.Context(), node, hb, c.ClientIP())
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, reply)
}

// RemoteNodeEvents POST /api/remote/node/events 节点事件（攒批）：按去重键只入库一次。
func (h *Handler) RemoteNodeEvents(c *gin.Context) {
	node, body, ok := h.remoteNode(c)
	if !ok {
		return
	}
	reply, err := h.remote.Events(c.Request.Context(), node, body)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, reply)
}

// ── 管理端（/api/admin/apps/:appkey/remote/*）──

// AdminRemoteBanRequest 封禁设备码。
type AdminRemoteBanRequest struct {
	Minutes int    `json:"minutes" binding:"required"`
	Reason  string `json:"reason"`
}

// AdminRemoteNodeCreateRequest 登记节点（nodeId 不填时自动生成）。
type AdminRemoteNodeCreateRequest struct {
	Kind    string `json:"kind" binding:"required"`
	NodeID  string `json:"nodeId"`
	Name    string `json:"name"`
	Region  string `json:"region"`
	Note    string `json:"note"`
	Enabled *bool  `json:"enabled"`
}

// AdminRemoteNodeUpdateRequest 修改节点（没带的字段不动）。
type AdminRemoteNodeUpdateRequest struct {
	Name    *string `json:"name"`
	Region  *string `json:"region"`
	Enabled *bool   `json:"enabled"`
	Note    *string `json:"note"`
}

func (h *Handler) remoteAdminApp(c *gin.Context) (int64, bool) {
	if !h.remoteReady(c) {
		return 0, false
	}
	return resolveAppID(c, h.app)
}

func remoteQueryBool(c *gin.Context, key string) *bool {
	if value, ok := parseOptionalBool(c.Query(key)); ok {
		return &value
	}
	return nil
}

// remoteQueryTime RFC 3339 或毫秒时间戳。
func remoteQueryTime(c *gin.Context, key string) *time.Time {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil
	}
	if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 {
		t := time.UnixMilli(ms)
		return &t
	}
	return queryTime(c, key)
}

// AdminRemoteOverview GET /api/admin/apps/:appkey/remote/overview
func (h *Handler) AdminRemoteOverview(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminOverview(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AdminRemoteDevices GET /api/admin/apps/:appkey/remote/devices?keyword=&ownerId=&online=&banned=&platform=&page=&pageSize=
func (h *Handler) AdminRemoteDevices(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	ownerID, _ := strconv.ParseInt(c.Query("ownerId"), 10, 64)
	items, total, err := h.remote.AdminDevices(c.Request.Context(), appID, service.RemoteAdminDeviceQuery{
		Keyword: c.Query("keyword"), OwnerID: ownerID, Online: remoteQueryBool(c, "online"), Banned: remoteQueryBool(c, "banned"),
		Platform: c.Query("platform"), Page: queryInt(c, "page", 1), PageSize: queryInt(c, "pageSize", 20),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items, "total": total})
}

// AdminRemoteDevice GET /api/admin/apps/:appkey/remote/devices/:remoteId
func (h *Handler) AdminRemoteDevice(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminDevice(c.Request.Context(), appID, c.Param("remoteId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AdminRemoteUnbindDevice POST /api/admin/apps/:appkey/remote/devices/:remoteId/unbind
func (h *Handler) AdminRemoteUnbindDevice(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	if err := h.remote.AdminUnbindDevice(c.Request.Context(), appID, c.Param("remoteId")); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "设备已解绑", gin.H{"remoteId": c.Param("remoteId")})
}

// AdminRemoteBanDevice POST /api/admin/apps/:appkey/remote/devices/:remoteId/ban {minutes, reason}
func (h *Handler) AdminRemoteBanDevice(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	var req AdminRemoteBanRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	_, operator := adminAccount(c)
	out, err := h.remote.AdminBanDevice(c.Request.Context(), appID, c.Param("remoteId"), req.Minutes, req.Reason, operator)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "设备码已封禁", out)
}

// AdminRemoteUnbanDevice POST /api/admin/apps/:appkey/remote/devices/:remoteId/unban
func (h *Handler) AdminRemoteUnbanDevice(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminUnbanDevice(c.Request.Context(), appID, c.Param("remoteId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已解除封禁", out)
}

// AdminRemoteSessions GET /api/admin/apps/:appkey/remote/sessions?remoteId=&userId=&from=&to=&route=&state=&page=&pageSize=
func (h *Handler) AdminRemoteSessions(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	userID, _ := strconv.ParseInt(c.Query("userId"), 10, 64)
	items, total, err := h.remote.AdminSessions(c.Request.Context(), appID, service.RemoteAdminSessionQuery{
		RemoteID: c.Query("remoteId"), UserID: userID, Route: c.Query("route"), State: c.Query("state"),
		From: remoteQueryTime(c, "from"), To: remoteQueryTime(c, "to"), Page: queryInt(c, "page", 1), PageSize: queryInt(c, "pageSize", 20),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items, "total": total})
}

// AdminRemoteSession GET /api/admin/apps/:appkey/remote/sessions/:sid
func (h *Handler) AdminRemoteSession(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminSession(c.Request.Context(), appID, c.Param("sid"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AdminRemoteTerminateSession POST /api/admin/apps/:appkey/remote/sessions/:sid/terminate
func (h *Handler) AdminRemoteTerminateSession(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminTerminateSession(c.Request.Context(), appID, c.Param("sid"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已强制断开", out)
}

// AdminRemoteNodes GET /api/admin/apps/:appkey/remote/nodes
func (h *Handler) AdminRemoteNodes(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	items, err := h.remote.AdminNodes(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items})
}

// AdminRemoteNode GET /api/admin/apps/:appkey/remote/nodes/:nodeId
func (h *Handler) AdminRemoteNode(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminNode(c.Request.Context(), appID, c.Param("nodeId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AdminRemoteCreateNode POST /api/admin/apps/:appkey/remote/nodes：回节点与只显示这一次的节点密钥。
func (h *Handler) AdminRemoteCreateNode(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	var req AdminRemoteNodeCreateRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	_, operator := adminAccount(c)
	out, err := h.remote.AdminCreateNode(c.Request.Context(), appID, service.RemoteNodeInput{Kind: req.Kind, NodeID: req.NodeID,
		Name: req.Name, Region: req.Region, Note: req.Note, Enabled: req.Enabled}, operator)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusCreated, "节点已登记，密钥只显示这一次", out)
}

// AdminRemoteUpdateNode PUT /api/admin/apps/:appkey/remote/nodes/:nodeId（enabled=false 即停用）
func (h *Handler) AdminRemoteUpdateNode(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	var req AdminRemoteNodeUpdateRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	out, err := h.remote.AdminUpdateNode(c.Request.Context(), appID, c.Param("nodeId"), service.RemoteNodeUpdate{
		Name: req.Name, Region: req.Region, Enabled: req.Enabled, Note: req.Note})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "节点已更新", out)
}

// AdminRemoteResetNodeKey POST /api/admin/apps/:appkey/remote/nodes/:nodeId/reset-key：旧密钥立即失效，新密钥只显示这一次。
func (h *Handler) AdminRemoteResetNodeKey(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminResetNodeKey(c.Request.Context(), appID, c.Param("nodeId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, http.StatusOK, "节点密钥已重置，新密钥只显示这一次", out)
}

// AdminRemoteDeleteNode DELETE /api/admin/apps/:appkey/remote/nodes/:nodeId
func (h *Handler) AdminRemoteDeleteNode(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	if err := h.remote.AdminDeleteNode(c.Request.Context(), appID, c.Param("nodeId")); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "节点已删除", gin.H{"nodeId": c.Param("nodeId")})
}

// AdminRemoteConfig GET /api/admin/apps/:appkey/remote/config
func (h *Handler) AdminRemoteConfig(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	out, err := h.remote.AdminConfig(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", out)
}

// AdminRemoteSaveConfig PUT /api/admin/apps/:appkey/remote/config：没带的字段保留原值。
func (h *Handler) AdminRemoteSaveConfig(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	var req remote.ConfigPatch
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	_, operator := adminAccount(c)
	out, err := h.remote.AdminSaveConfig(c.Request.Context(), appID, req, operator)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "远程控制配置已保存", out)
}

// AdminRemoteBlocks GET /api/admin/apps/:appkey/remote/blocks?page=&pageSize=
func (h *Handler) AdminRemoteBlocks(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	items, total, err := h.remote.AdminBlocks(c.Request.Context(), appID, queryInt(c, "page", 1), queryInt(c, "pageSize", 20))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items, "total": total})
}

// AdminRemoteDeleteBlock DELETE /api/admin/apps/:appkey/remote/blocks/:blockId
func (h *Handler) AdminRemoteDeleteBlock(c *gin.Context) {
	appID, ok := h.remoteAdminApp(c)
	if !ok {
		return
	}
	blockID, err := strconv.ParseInt(c.Param("blockId"), 10, 64)
	if err != nil || blockID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "禁令 ID 无效")
		return
	}
	if err := h.remote.AdminDeleteBlock(c.Request.Context(), appID, blockID); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "禁令已解除", gin.H{"blockId": blockID})
}
