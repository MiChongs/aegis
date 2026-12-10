package httptransport

import (
	"net/http"
	"strings"

	functiondomain "aegis/internal/domain/appfunction"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// AdminListAppFunctionFiles 一个函数下的文件（docs/app-functions.md「函数文件」）。
func (h *Handler) AdminListAppFunctionFiles(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	items, err := h.appFunction.ListFiles(c.Request.Context(), appID, c.Param("functionName"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "ok", gin.H{
		"items":        items,
		"maxFileBytes": functiondomain.MaxFileBytes,
		"maxFiles":     functiondomain.MaxFilesPerFunction,
	})
}

// AdminUploadAppFunctionFile 上传或替换一个函数文件：multipart 字段 file，可选 name（缺省取文件名）。
func (h *Handler) AdminUploadAppFunctionFile(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, functiondomain.MaxFileBytes+(1<<20))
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
	saved, err := h.appFunction.UploadFile(c.Request.Context(), appID, c.Param("functionName"), service.FunctionFileUploadInput{
		Name:          strings.TrimSpace(c.PostForm("name")),
		FileName:      file.Filename,
		ContentType:   strings.TrimSpace(file.Header.Get("Content-Type")),
		ContentLength: file.Size,
		Content:       opened,
		UploadedBy:    currentAdminID(c),
		BaseURL:       requestBaseURL(c.Request),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "上传成功", saved)
}

// AdminDeleteAppFunctionFile 删除一个函数文件与它在对象存储里的对象。
func (h *Handler) AdminDeleteAppFunctionFile(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	if err := h.appFunction.DeleteFile(c.Request.Context(), appID, c.Param("functionName"), c.Param("fileName")); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "删除成功", nil)
}
