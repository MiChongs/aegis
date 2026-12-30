package httptransport

import financedomain "aegis/internal/domain/finance"

// FinanceQueryParams 财务报表查询参数。start / end 为 YYYY-MM-DD 或 RFC3339，按 tz 取日历日，含首尾两天
type FinanceQueryParams struct {
	Start       string `form:"start" binding:"required"`
	End         string `form:"end" binding:"required"`
	TZ          string `form:"tz"`
	Granularity string `form:"granularity"`
	// Currency 币种，留空自动选；不同币种不会相加
	Currency string `form:"currency"`
	// Compare previous 环比（默认）/ year 同比
	Compare string `form:"compare"`
}

// FinanceExportParams 财务报表导出参数
type FinanceExportParams struct {
	FinanceQueryParams
	// Format xlsx（默认）/ csv / pdf
	Format string `form:"format"`
	// Sections 附带内容，逗号分隔：orders,refunds,wallet,vip,reconcile（明细只写进 xlsx）
	Sections string `form:"sections"`
}

// FinanceListExportParams 明细导出参数，筛选项与各列表接口相同
type FinanceListExportParams struct {
	// Dataset orders / refunds / wallet / vip
	Dataset   string `form:"dataset" binding:"required"`
	Format    string `form:"format"` // xlsx（默认）/ csv
	TZ        string `form:"tz"`
	Status    string `form:"status"`
	Method    string `form:"method"`
	Keyword   string `form:"keyword"`
	Type      string `form:"type"`
	Direction string `form:"direction"`
	UserID    int64  `form:"userId"`
	// Start / End 时间窗 [start, end)，RFC3339
	Start string `form:"start"`
	End   string `form:"end"`
}

// FinanceReconcileParams 对账检查参数
type FinanceReconcileParams struct {
	// Days 回看天数，默认 90，最多 366
	Days int `form:"days"`
}

// FinanceSettingsRequest 保存财务设置
type FinanceSettingsRequest struct {
	// Fees 按支付方式的手续费规则：rate 为百分数（0.6 即 0.6%），fixed 为每笔固定金额
	Fees map[string]financedomain.FeeRule `json:"fees"`
	// TaxRate 综合税率（百分数），按价内税反算
	TaxRate float64 `json:"taxRate"`
	// MonthlyTarget 月度净收入目标，0 为不设
	MonthlyTarget float64 `json:"monthlyTarget"`
}
