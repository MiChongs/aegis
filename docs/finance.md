# 财务报表与对账

交易中心（控制台 `/commerce`）的报表、导出与对账。按应用隔离，按币种分开算，不同币种从不相加。

## 接口

均在 `/api/admin/apps/:appkey/commerce/` 下。

| 接口 | 权限 | 说明 |
|---|---|---|
| `GET finance` | `app:commerce:read` | 一份完整报表。`start` / `end`（`YYYY-MM-DD` 或 RFC3339，含首尾两天）必填，`tz`、`granularity`、`currency`、`compare` 可选 |
| `GET finance/export` | `app:commerce:export` | 同一份报表的文件。`format=xlsx / csv / pdf`，`sections=orders,refunds,wallet,vip,reconcile` 附带明细（仅 xlsx） |
| `GET export?dataset=` | `app:commerce:export` | 单张明细：`orders / refunds / wallet / vip`，筛选参数与列表接口一致 |
| `GET / PUT finance/settings` | 读 `app:commerce:read`，写 `app:commerce:write` | 渠道费率、综合税率、月度目标 |
| `GET reconciliation?days=` | `app:commerce:read` | 账务自查，默认 90 天，最多 366 天 |
| `POST reconciliation/statement` | `app:commerce:export` | 上传渠道账单比对（multipart：`file`、`method`、`tz`、`start`、`end`；`format=xlsx` 直接返回结果文件），文件不超过 32 MB |

## 口径

- **收款**：走支付渠道的订单按到账时刻归日，含多付的部分。余额支付的订单不算：那笔钱在充值时已经收过一次。
- **退款**：按退款成功时刻归日，不含退回余额的。
- **净收入** = 收款 − 退款 − 渠道手续费 − 税费。
- **手续费**是估算：渠道结算单不经过平台，按设置里的费率加每笔固定额算；渠道退还手续费的只退按比例部分。
- **税费**按价内税反算：税 = 含税额 × r ÷ (1 + r)。
- **收支表**是现金口径；**收入确认表**是权责口径：充值是预收款，用户花掉余额本金时才确认收入，赠送余额花掉不产生收入。
- **日历日**按请求的 `tz`。预测、趋势只用已经过完的天，今天不参与。
- 金额在服务端以「分」的整数计算，对外是两位小数字符串。

## 报表内容

关键指标与对比期、收支表、收入确认表、按日 / 周 / 月明细、支付渠道（退款率、成功率、付款耗时）、用途与商品、优惠效果、
付费用户（首次与再次、分层、集中度、排行）、付款时段、单笔金额分布、余额变动、净收入预测、月度目标、值得注意的波动。

预测是线性趋势 × 星期因子，斜率按拟合优度收缩，给出 80% 区间与近 7 天回测误差；不足 21 天的数据不预测。

## 代码

| 位置 | 职责 |
|---|---|
| `internal/domain/finance` | 类型、金额（`Cents`）、设置与校验、中文叫法 |
| `internal/repository/postgres/finance_repository.go` | 取数与对账检查的 SQL |
| `internal/service/financeengine` | 纯计算，不碰数据库 |
| `internal/service/financebook` | Excel 工作簿（excelize）：公式、原生图表、条件格式、冻结表头与打印设置 |
| `internal/service/finance_service.go` | 装配报表、导出与自查 |
| `internal/service/finance_pdf.go`、`pkg/receipt/report.go` | PDF 报告，与支付凭证共用排版引擎和内嵌字体 |
| `internal/service/finance_statement.go` | 渠道账单解析与比对 |

页面、Excel、CSV 与 PDF 用的是同一个 `Report`，数字不会对不上。

## 对账

**账务自查**只读不改：充值未入账、已付款未发放、余额与流水不符、流水前后不连续、已退金额与退款单不符、
退款后回收失败、退款卡住或失败、实付待核对、多付未转余额、疑似重复付款。每项给数量、金额和样本。

**渠道账单比对**接受 CSV（UTF-8 / GBK）与 xlsx，自动跳过表头前的说明行，按常见列名认出单号、金额、手续费、状态与时间。
先按商户订单号匹配，再按渠道单号。结果分五种：一致、金额不符、平台未收款、平台没有、账单没有。文件只在内存里比对，不保存。

## 安全

- 导出与账单比对有单独的权限点 `app:commerce:export`，能看不等于能带走整份明细。
- 导出写入审计；审计不保留文件正文。
- CSV / Excel 里以 `=`、`+`、`-`、`@` 开头的用户文本按文本写入，不会被当成公式执行。
