package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	storagedomain "aegis/internal/domain/storage"
	"aegis/pkg/response"
)

// 应用自有存储源的增删改查（/api/admin/apps/:appkey/storage/configs）。
// 应用取自路径，请求体里的 appid 与 config_id 不参与判定。

// AdminAppStorageConfigs 应用自有的存储源。
func (h *Handler) AdminAppStorageConfigs(c *gin.Context) {
	appID, ok := h.storageScope(c)
	if !ok {
		return
	}
	items, err := h.storage.ListConfigs(c.Request.Context(), storagedomain.ScopeApp, appID, c.Query("provider"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range items {
		items[i] = storagedomain.RedactConfig(items[i])
	}
	response.Success(c, http.StatusOK, "获取成功", items)
}

// AdminAppStorageConfig 一个存储源。
func (h *Handler) AdminAppStorageConfig(c *gin.Context) {
	appID, id, ok := h.appStorageConfigPath(c)
	if !ok {
		return
	}
	item, err := h.storage.Detail(c.Request.Context(), storagedomain.ScopeApp, appID, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "获取成功", storagedomain.RedactConfig(*item))
}

// AdminCreateAppStorageConfig 新建存储源。
func (h *Handler) AdminCreateAppStorageConfig(c *gin.Context) {
	appID, ok := h.storageScope(c)
	if !ok {
		return
	}
	h.saveAppStorageConfig(c, *appID, 0)
}

// AdminUpdateAppStorageConfig 修改存储源，没给的字段保持原值。
func (h *Handler) AdminUpdateAppStorageConfig(c *gin.Context) {
	appID, id, ok := h.appStorageConfigPath(c)
	if !ok {
		return
	}
	h.saveAppStorageConfig(c, *appID, id)
}

func (h *Handler) saveAppStorageConfig(c *gin.Context, appID, id int64) {
	var req AdminStorageConfigSaveRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	req.AppID = appID
	h.adminStorageConfigSaveWithReq(c, storagedomain.ScopeApp, req, id)
}

// AdminDeleteAppStorageConfig 删除存储源。
func (h *Handler) AdminDeleteAppStorageConfig(c *gin.Context) {
	appID, id, ok := h.appStorageConfigPath(c)
	if !ok {
		return
	}
	if err := h.storage.Delete(c.Request.Context(), storagedomain.ScopeApp, appID, id); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "删除成功", nil)
}

// AdminTestAppStorageConfig 检查连通与凭据。
func (h *Handler) AdminTestAppStorageConfig(c *gin.Context) {
	appID, id, ok := h.appStorageConfigPath(c)
	if !ok {
		return
	}
	result, err := h.storage.TestConfig(c.Request.Context(), storagedomain.ScopeApp, appID, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "测试完成", result)
}

func (h *Handler) appStorageConfigPath(c *gin.Context) (*int64, int64, bool) {
	appID, ok := h.storageScope(c)
	if !ok {
		return nil, 0, false
	}
	id, ok := storagePathID(c, "configId")
	return appID, id, ok
}
