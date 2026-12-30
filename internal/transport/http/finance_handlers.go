package httptransport

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"
	"aegis/internal/service"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

// 交易中心的财务报表、导出与对账（docs/finance.md）

func (h *Handler) financeParams(c *gin.Context, q FinanceQueryParams) (service.FinanceParams, bool) {
	p, ok := parseReportParams(c, ReportQueryParams{Start: q.Start, End: q.End, TZ: q.TZ, Granularity: q.Granularity})
	return service.FinanceParams{ReportParams: p, Currency: q.Currency, Compare: q.Compare}, ok
}

// AdminFinanceReport 财务报表：收支表、收入确认表、趋势、渠道、商品、付费用户、用户余额变动与预测
func (h *Handler) AdminFinanceReport(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var q FinanceQueryParams
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "缺少必要的时间参数 start/end")
		return
	}
	p, ok := h.financeParams(c, q)
	if !ok {
		return
	}
	report, err := h.finance.Report(c.Request.Context(), appID, p)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "ok", report)
}

// AdminFinanceReportExport 导出财务报表（Excel / CSV / PDF）
func (h *Handler) AdminFinanceReportExport(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var q FinanceExportParams
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "缺少必要的时间参数 start/end")
		return
	}
	p, ok := h.financeParams(c, q.FinanceQueryParams)
	if !ok {
		return
	}
	var sections []string
	for s := range strings.SplitSeq(q.Sections, ",") {
		if s = strings.TrimSpace(s); s != "" {
			sections = append(sections, s)
		}
	}
	file, err := h.finance.ExportReport(c.Request.Context(), appID, p, strings.TrimSpace(q.Format), sections)
	h.serveFinanceFile(c, file, err)
}

// AdminFinanceListExport 按筛选条件导出订单、退款、钱包流水或会员记录
func (h *Handler) AdminFinanceListExport(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var q FinanceListExportParams
	if err := c.ShouldBindQuery(&q); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "缺少必要参数 dataset")
		return
	}
	start, err1 := parseOptionalRFC3339(q.Start)
	end, err2 := parseOptionalRFC3339(q.End)
	if err1 != nil || err2 != nil {
		response.Error(c, http.StatusBadRequest, 40000, "start / end 需要 RFC3339 格式")
		return
	}
	file, err := h.finance.ExportList(c.Request.Context(), appID, service.FinanceListQuery{
		Dataset: strings.TrimSpace(q.Dataset), Format: strings.TrimSpace(q.Format), TimeZone: strings.TrimSpace(q.TZ), Status: q.Status, Method: q.Method,
		Keyword: q.Keyword, Type: q.Type, Direction: q.Direction, UserID: q.UserID, Start: start, End: end,
	})
	h.serveFinanceFile(c, file, err)
}

// serveFinanceFile 先写进临时文件再下发：生成到一半出错时仍能返回正常的错误响应，而不是一份残缺的文件
func (h *Handler) serveFinanceFile(c *gin.Context, file *service.FinanceFile, err error) {
	if err != nil {
		h.writeError(c, err)
		return
	}
	// 大文件的生成与下载会超过服务器默认的写超时
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	tmp, err := os.CreateTemp("", "aegis-finance-*")
	if err != nil {
		h.writeError(c, err)
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := file.Write(tmp); err != nil {
		h.writeError(c, err)
		return
	}
	size, err := tmp.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Content-Type", file.ContentType)
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(file.Name))
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, tmp)
}

// AdminFinanceSettings 财务设置：渠道费率、税率与月度目标
func (h *Handler) AdminFinanceSettings(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	view, err := h.finance.GetSettings(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "ok", view)
}

// UpdateAdminFinanceSettings 保存财务设置
func (h *Handler) UpdateAdminFinanceSettings(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req FinanceSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "请求内容格式错误")
		return
	}
	view, err := h.finance.UpdateSettings(c.Request.Context(), appID, financedomain.Settings{Fees: req.Fees, TaxRate: req.TaxRate, MonthlyTarget: req.MonthlyTarget})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "保存成功", view)
}

// AdminFinanceReconcile 对账检查：核对订单、退款与钱包流水
func (h *Handler) AdminFinanceReconcile(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var q FinanceReconcileParams
	_ = c.ShouldBindQuery(&q)
	result, err := h.finance.Reconcile(c.Request.Context(), appID, q.Days)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "ok", result)
}

const financeStatementMaxBytes = 32 << 20

// AdminFinanceStatement 上传渠道账单（CSV / xlsx）逐笔比对，账单不保存。
// 表单字段：file、method、tz、start、end（RFC3339，可选）、format=xlsx 时直接返回比对结果文件
func (h *Handler) AdminFinanceStatement(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	// 多留 1 MB 给表单的其余部分
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, financeStatementMaxBytes+1<<20)
	header, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Error(c, http.StatusRequestEntityTooLarge, 41300, "账单不能超过 32 MB")
			return
		}
		response.Error(c, http.StatusBadRequest, 40000, "请选择账单文件")
		return
	}
	if header.Size > financeStatementMaxBytes {
		response.Error(c, http.StatusRequestEntityTooLarge, 41300, "账单不能超过 32 MB")
		return
	}
	src, err := header.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "读取账单失败")
		return
	}
	defer src.Close()
	data, err := io.ReadAll(src)
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "读取账单失败")
		return
	}
	start, err1 := parseOptionalRFC3339(c.PostForm("start"))
	end, err2 := parseOptionalRFC3339(c.PostForm("end"))
	if err1 != nil || err2 != nil {
		response.Error(c, http.StatusBadRequest, 40000, "start / end 需要 RFC3339 格式")
		return
	}
	tz := strings.TrimSpace(c.PostForm("tz"))
	result, err := h.finance.ReconcileStatement(c.Request.Context(), appID, service.StatementInput{
		Method: c.PostForm("method"), FileName: header.Filename, Data: data, TimeZone: tz, Start: start, End: end})
	if err != nil {
		h.writeError(c, err)
		return
	}
	if c.PostForm("format") == service.FinanceXLSX {
		file, err := h.finance.ExportStatement(c.Request.Context(), appID, result, tz)
		h.serveFinanceFile(c, file, err)
		return
	}
	service.TrimStatement(result)
	response.Success(c, 200, "ok", result)
}
