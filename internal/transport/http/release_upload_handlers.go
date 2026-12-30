package httptransport

import (
	"net/http"
	"strconv"
	"strings"

	"aegis/internal/middleware"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 安装包分片上传，流程见 service/release_upload.go。

type releaseUploadOpenRequest struct {
	FileName    string `json:"fileName" binding:"required"`
	FileSize    int64  `json:"fileSize" binding:"required"`
	SHA256      string `json:"sha256" binding:"required"`
	ContentType string `json:"contentType"`
	ConfigName  string `json:"configName"`
}

// AdminOpenReleaseUpload POST /api/admin/apps/:appkey/releases/assets/uploads
func (h *Handler) AdminOpenReleaseUpload(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	var req releaseUploadOpenRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	view, err := h.release.OpenUpload(c.Request.Context(), appID, service.ReleaseUploadInput{
		ConfigName: req.ConfigName, FileName: req.FileName, FileSize: req.FileSize,
		ContentType: req.ContentType, SHA256: req.SHA256, UploadedBy: currentAdminID(c),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", view)
}

// AdminReleaseUploadStatus GET /api/admin/apps/:appkey/releases/assets/uploads/:uploadId
func (h *Handler) AdminReleaseUploadStatus(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	view, err := h.release.UploadStatus(c.Request.Context(), appID, c.Param("uploadId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", view)
}

// AdminSaveReleaseUploadPart PUT /api/admin/apps/:appkey/releases/assets/uploads/:uploadId?offset=&size=
// 请求体是分片原文，Content-Type 必须是 application/octet-stream（读超时与防火墙按它放宽）。
func (h *Handler) AdminSaveReleaseUploadPart(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	offset, offsetErr := strconv.ParseInt(c.Query("offset"), 10, 64)
	size, sizeErr := strconv.ParseInt(c.Query("size"), 10, 64)
	if offsetErr != nil || sizeErr != nil || !strings.HasPrefix(strings.ToLower(c.ContentType()), "application/octet-stream") {
		response.Error(c, http.StatusBadRequest, 40000, "分片参数无效")
		return
	}
	if err := h.release.SaveUploadPart(c.Request.Context(), appID, c.Param("uploadId"), offset, size, c.Request.Body); err != nil {
		h.writeError(c, err)
		return
	}
	// 一个安装包几十上百片，成功的不逐条记审计；开始与完成各有一条
	middleware.MarkAuditRecorded(c)
	response.Success(c, http.StatusOK, "ok", nil)
}

// AdminCompleteReleaseUpload POST /api/admin/apps/:appkey/releases/assets/uploads/:uploadId/complete
func (h *Handler) AdminCompleteReleaseUpload(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	view, err := h.release.CompleteUpload(c.Request.Context(), appID, requestBaseURL(c.Request), c.Param("uploadId"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", view)
}

// AdminCancelReleaseUpload DELETE /api/admin/apps/:appkey/releases/assets/uploads/:uploadId
func (h *Handler) AdminCancelReleaseUpload(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok || !h.releaseReady(c) {
		return
	}
	if err := h.release.CancelUpload(c.Request.Context(), appID, c.Param("uploadId")); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "已取消", nil)
}
