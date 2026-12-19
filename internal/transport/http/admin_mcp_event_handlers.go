package httptransport

import (
	"net/http"
	"strings"
	"time"

	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 管理端事件出口（docs/mcp-events.md）：MCP 服务端据此实现 MCP Events 扩展。

type mcpEventQuery struct {
	// Types 逗号分隔的事件类型
	Types string `form:"types"`
	// App appKey 或数字应用 ID
	App string `form:"app"`
	// Cursor 上次返回的游标；不给且不给 since 时只返回当前位置
	Cursor string `form:"cursor"`
	// Since 只要这个时间之后发生的事件（RFC 3339）
	Since string `form:"since"`
	Limit int    `form:"limit"`
	// Wait 没有新事件时最多等几秒（长轮询，上限 30）
	Wait int `form:"wait"`
}

// AdminMCPEventCatalog GET /api/admin/mcp/events/catalog 当前凭证能订阅的事件类型。
func (h *Handler) AdminMCPEventCatalog(c *gin.Context) {
	access, ok := h.mustAdminAccess(c)
	if !ok {
		return
	}
	if h.adminEvents == nil {
		response.Error(c, http.StatusServiceUnavailable, 50300, "事件出口未启用")
		return
	}
	items, err := h.adminEvents.Catalog(c.Request.Context(), access)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", gin.H{"items": items})
}

// AdminMCPEvents GET /api/admin/mcp/events 按游标取事件，可长轮询。
func (h *Handler) AdminMCPEvents(c *gin.Context) {
	access, ok := h.mustAdminAccess(c)
	if !ok {
		return
	}
	if h.adminEvents == nil {
		response.Error(c, http.StatusServiceUnavailable, 50300, "事件出口未启用")
		return
	}
	var query mcpEventQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "参数不合法："+err.Error())
		return
	}
	req := service.AdminEventRequest{
		Types:  strings.Split(query.Types, ","),
		App:    query.App,
		Cursor: query.Cursor,
		Limit:  query.Limit,
		Wait:   time.Duration(query.Wait) * time.Second,
	}
	if raw := strings.TrimSpace(query.Since); raw != "" {
		since, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, 40000, "since 须为 RFC 3339 时间")
			return
		}
		req.Since = &since
	}
	page, err := h.adminEvents.Fetch(c.Request.Context(), access, req)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "ok", page)
}
