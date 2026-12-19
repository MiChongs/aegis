//! 支付与交易：订单、退款、支付凭证、支付渠道配置、应用交易设置与交易概览。
//!
//! /api/admin/app/payment-config/* 是旧式接口：一律 POST、应用 ID 放在请求体 appid 里。
//! 其中的查询接口（列表、详情、可退额度）同样是 POST；规则表按 payment:read 判定，只读 MCP 密钥可以调用。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use rust_decimal::Decimal;
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, app_id_of, kind, non_empty};
use crate::{body, path, q, routes};

routes! {
    METHODS = POST "/api/admin/app/payment-config/methods";
    CONFIG_LIST = POST "/api/admin/app/payment-config/list";
    CONFIG_DETAIL = POST "/api/admin/app/payment-config/detail";
    CONFIG_CREATE = POST "/api/admin/app/payment-config/create";
    CONFIG_UPDATE = POST "/api/admin/app/payment-config/update";
    CONFIG_DELETE = POST "/api/admin/app/payment-config/delete";
    CONFIG_TEST = POST "/api/admin/app/payment-config/test";
    EPAY_INIT = POST "/api/admin/app/payment-config/epay/init";
    ORDER_LIST = POST "/api/admin/app/payment-config/orders/list";
    ORDER_DETAIL = POST "/api/admin/app/payment-config/orders/detail";
    ORDER_RECEIPT_EMAIL = POST "/api/admin/app/payment-config/orders/receipt/email";
    RECEIPT_OPTIONS = POST "/api/admin/app/payment-config/receipt/options";
    REFUND_CREATE = POST "/api/admin/app/payment-config/refunds/create";
    REFUND_LIST = POST "/api/admin/app/payment-config/refunds/list";
    REFUND_ORDER = POST "/api/admin/app/payment-config/refunds/order";
    REFUNDABLE = POST "/api/admin/app/payment-config/refunds/refundable";
    REFUND_SYNC = POST "/api/admin/app/payment-config/refunds/sync";
    COMMERCE = GET "/api/admin/apps/:appkey/commerce";
    COMMERCE_UPDATE = PUT "/api/admin/apps/:appkey/commerce";
    COMMERCE_OVERVIEW = GET "/api/admin/apps/:appkey/commerce/overview";
}

/// 退款金额：十进制数字字符串，必须大于 0。
fn money(value: &str) -> Result<&str, ToolError> {
    let text = value.trim();
    let amount = match text.parse::<Decimal>().or_else(|_| Decimal::from_scientific(text)) {
        Ok(amount) => amount,
        Err(_) => {
            // NaN / Infinity 是合法的十进制写法，但不是有限正数
            let word = text.trim_start_matches(['+', '-']).to_ascii_lowercase();
            if matches!(word.as_str(), "nan" | "snan" | "inf" | "infinity") {
                return Err(ToolError::new("退款金额必须大于 0（全额退款请留空）"));
            }
            return Err(ToolError::new("金额格式无效，请用十进制数字字符串，如 9.90"));
        }
    };
    if amount <= Decimal::ZERO {
        return Err(ToolError::new("退款金额必须大于 0（全额退款请留空）"));
    }
    Ok(text)
}

/// 按 Python 的真假规则判断一个 JSON 值（null、false、0、空串、空数组、空对象为假）。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64() != Some(0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

// ── 渠道与配置 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConfigsParams {
    pub app: AppRef,
    /// 只看某个渠道（如 epay），留空看全部
    #[serde(default)]
    pub payment_method: String,
    /// 只看启用中的配置
    #[serde(default)]
    pub enabled_only: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConfigParams {
    pub app: AppRef,
    /// 支付配置 ID（payment_configs 结果里的 id）
    #[schemars(range(min = 1))]
    pub config_id: i64,
}

pub type DeleteConfigParams = ConfigParams;
pub type TestConfigParams = ConfigParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateConfigParams {
    pub app: AppRef,
    /// 支付渠道标识：epay / rainbow_epay / xunhupay / payjs / qrpay / vmqpay / alipay_native / wechat_native / douyinpay / stripe / paypal / paddle / lemonsqueezy / razorpay / coinbase / square / afdian / balance（以 payment_methods 为准）
    pub payment_method: String,
    /// 配置名称（同一渠道下区分多套商户，下单时与渠道一起定位配置）
    #[schemars(length(min = 1))]
    pub config_name: String,
    /// 渠道配置（商户号、密钥、网关地址等），字段见 payment_methods 里该渠道的说明；保存时由渠道校验
    pub config_data: Map<String, Value>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 是否设为默认配置，不传按后端默认
    #[serde(default)]
    pub is_default: Option<bool>,
    /// 备注
    #[serde(default)]
    pub description: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateConfigParams {
    pub app: AppRef,
    /// 支付配置 ID（payment_configs 结果里的 id）
    #[schemars(range(min = 1))]
    pub config_id: i64,
    /// 新名称，不改留空
    #[serde(default)]
    pub config_name: Option<String>,
    /// 要修改的渠道配置字段，不改留空
    #[serde(default)]
    pub config_data: Option<Map<String, Value>>,
    /// true：config_data 与现有配置逐键合并（只改给出的键）；false：用 config_data 整体替换
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub merge_config_data: bool,
    /// 启用 / 停用（停用后不能再用它下单）
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 是否设为默认配置
    #[serde(default)]
    pub is_default: Option<bool>,
    /// 新备注（后端不支持清空，传空串视为不改）
    #[serde(default)]
    pub description: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InitEpayParams {
    pub app: AppRef,
    /// 易支付配置：pid、key、apiUrl、sitename、notifyUrl、returnUrl、signType、supportedTypes、expireMinutes、minAmount、maxAmount、allowedIPs、verifyIP
    pub epay_config: Map<String, Value>,
}

// ── 订单与凭证 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OrdersParams {
    pub app: AppRef,
    /// 订单状态：pending 待支付 / paid 已支付 / expired 已过期 等，留空不限
    #[serde(default)]
    pub status: String,
    /// 支付渠道（如 epay、balance），留空不限
    #[serde(default)]
    pub payment_method: String,
    /// 按订单号 / 渠道单号 / 标题搜索
    #[serde(default)]
    pub keyword: String,
    /// 只看某个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OrderParams {
    pub app: AppRef,
    /// 订单号（P 开头）
    #[schemars(length(min = 1))]
    pub order_no: String,
    /// 同时取这笔订单的退款记录
    #[serde(default)]
    pub include_refunds: bool,
    /// 同时取可退金额与渠道退款能力（发起退款前先看）
    #[serde(default)]
    pub include_refundable: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EmailReceiptParams {
    pub app: AppRef,
    /// 订单号（P 开头）
    #[schemars(length(min = 1))]
    pub order_no: String,
    /// 收件邮箱（可以是任意地址，操作记入审计）
    #[schemars(length(min = 3))]
    pub email: String,
    /// 凭证语言（BCP 47，如 zh-Hans / en / ja），留空用平台默认
    #[serde(default)]
    pub locale: String,
    /// 凭证类型：receipt 收据 / invoice 发票 / credit_note 退款凭证；留空按订单状态推导
    #[serde(default)]
    #[schemars(extend("enum" = ["", "receipt", "invoice", "credit_note"]))]
    pub document_type: String,
    /// 凭证上时间的时区（IANA），留空为 UTC
    #[serde(default)]
    pub timezone: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReceiptOptionsParams {
    pub app: AppRef,
}

// ── 退款 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RefundsParams {
    pub app: AppRef,
    /// 退款状态：pending 待提交 / processing 渠道处理中 / success 成功 / failed 失败 / closed 关闭；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pending", "processing", "success", "failed", "closed"]))]
    pub status: String,
    /// 支付渠道，留空不限
    #[serde(default)]
    pub payment_method: String,
    /// 按退款单号 / 订单号搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RefundParams {
    pub app: AppRef,
    /// 订单号（P 开头）
    #[schemars(length(min = 1))]
    pub order_no: String,
    /// 退款金额（十进制字符串，如 "9.90"），留空按剩余可退额度全额退款
    #[serde(default)]
    pub amount: String,
    /// 退款原因
    #[serde(default)]
    pub reason: String,
    /// 是否回收已发放的权益（余额 / 积分 / 会员时长），默认回收；不回收等于退钱又留货
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub reverse_fulfillment: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SyncRefundParams {
    pub app: AppRef,
    /// 退款单号
    #[schemars(length(min = 1))]
    pub refund_no: String,
}

// ── 交易设置与概览 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CommerceParams {
    pub app: AppRef,
    /// 同时取交易概览：订单、钱包、趋势三口径与凭证能力
    #[serde(default)]
    pub include_overview: bool,
    #[serde(default)]
    pub start: IsoTime,
    #[serde(default)]
    pub end: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateCommerceParams {
    pub app: AppRef,
    /// 每 1 单位金额兑换的积分数（积分充值订单用）
    #[serde(default)]
    #[schemars(range(min = 1, max = 1_000_000))]
    pub integral_per_currency: Option<i64>,
    /// 支付成功后自动把凭证寄到用户绑定的邮箱
    #[serde(default)]
    pub receipt_email_on_paid: Option<bool>,
    /// 自动寄送凭证的语言（BCP 47），传空串改为按用户设置协商
    #[serde(default)]
    pub receipt_locale: Option<String>,
    /// 钱包记账币种（ISO 4217，如 CNY / USD），印在钱包凭证上
    #[serde(default)]
    #[schemars(length(min = 3, max = 3))]
    pub wallet_currency: Option<String>,
}

#[tool_router(router = payment_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 渠道与配置 ──

    /// 平台支持的支付渠道目录：每个渠道的标识、名称、子支付类型、配置字段说明与能力（是否支持退款等）。新建配置前先看它。
    #[tool(meta = kind::write_idempotent())]
    async fn payment_methods(&self) -> ToolResult {
        Ok(Reply(METHODS.call().body(json!({})).await?))
    }

    /// 应用的支付配置列表。注意：返回里含渠道密钥等敏感配置，不要原样转述给无关的人。需要 payment:read。
    #[tool(meta = kind::read())]
    async fn payment_configs(&self, Parameters(p): Parameters<ConfigsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            CONFIG_LIST
                .call()
                .body(body! {
                    "appid" => app_id, "payment_method" => non_empty(&p.payment_method),
                    "enabled_only" => p.enabled_only.then_some(true),
                })
                .await?,
        ))
    }

    /// 一份支付配置的详情（含 config_data 原文，内有商户密钥，注意保密）。需要 payment:read。
    #[tool(meta = kind::read())]
    async fn payment_config(&self, Parameters(p): Parameters<ConfigParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(CONFIG_DETAIL.call().body(json!({"appid": app_id, "config_id": p.config_id})).await?))
    }

    /// 新建一份支付配置（启用后用户即可用它下单付款）。执行前先向用户确认渠道与商户信息。需要 payment:write。
    #[tool(meta = kind::write())]
    async fn payment_create_config(&self, Parameters(p): Parameters<CreateConfigParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            CONFIG_CREATE
                .call()
                .body(body! {
                    "appid" => app_id, "payment_method" => p.payment_method, "config_name" => p.config_name,
                    "config_data" => p.config_data, "enabled" => p.enabled, "is_default" => p.is_default,
                    "description" => non_empty(&p.description),
                })
                .await?,
        ))
    }

    /// 修改支付配置。只传要改的字段；改密钥或停用会立即影响用户付款，执行前先确认。需要 payment:write。
    #[tool(meta = kind::write())]
    async fn payment_update_config(&self, Parameters(p): Parameters<UpdateConfigParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        let mut data = p.config_data.clone();
        if let Some(config_data) = &p.config_data
            && p.merge_config_data
        {
            let current = CONFIG_DETAIL.call().body(json!({"appid": app_id, "config_id": p.config_id})).await?;
            let existing = [current.get("config_data"), current.get("configData")]
                .into_iter()
                .flatten()
                .find(|value| truthy(value))
                .and_then(Value::as_object)
                .cloned()
                .unwrap_or_default();
            let mut merged = existing;
            for (key, value) in config_data {
                merged.insert(key.clone(), value.clone());
            }
            data = Some(merged);
        }
        Ok(Reply(
            CONFIG_UPDATE
                .call()
                .body(body! {
                    "appid" => app_id, "config_id" => p.config_id,
                    "config_name" => p.config_name.as_deref().and_then(non_empty), "config_data" => data,
                    "enabled" => p.enabled, "is_default" => p.is_default,
                    "description" => p.description.as_deref().and_then(non_empty),
                })
                .await?,
        ))
    }

    /// 删除一份支付配置（不可恢复，用它的渠道立即无法下单；已有订单不受影响）。务必先向用户确认配置名称。需要 payment:write。
    #[tool(meta = kind::destructive())]
    async fn payment_delete_config(&self, Parameters(p): Parameters<DeleteConfigParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(CONFIG_DELETE.call().body(json!({"appid": app_id, "config_id": p.config_id})).await?))
    }

    /// 连通性测试：用这份配置向渠道发起一次探测（不产生真实订单），返回是否可用与诊断信息。需要 payment:write。
    #[tool(meta = kind::write_idempotent())]
    async fn payment_test_config(&self, Parameters(p): Parameters<TestConfigParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(CONFIG_TEST.call().body(json!({"appid": app_id, "config_id": p.config_id})).await?))
    }

    /// 一键初始化应用的默认易支付配置（epay 渠道）。会创建或覆盖默认的易支付配置，执行前先确认。需要 payment:write。
    #[tool(meta = kind::write())]
    async fn payment_init_epay(&self, Parameters(p): Parameters<InitEpayParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(EPAY_INIT.call().body(json!({"appid": app_id, "epay_config": p.epay_config})).await?))
    }

    // ── 订单与凭证 ──

    /// 应用的支付订单列表（含退款状态与凭证入口）。需要 payment:read。
    #[tool(meta = kind::read())]
    async fn payment_orders(&self, Parameters(p): Parameters<OrdersParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            ORDER_LIST
                .call()
                .body(body! {
                    "appid" => app_id, "status" => non_empty(&p.status), "payment_method" => non_empty(&p.payment_method),
                    "keyword" => non_empty(&p.keyword), "user_id" => p.user_id, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一笔订单的详情（金额、状态、渠道、履约结果、用户），可附带退款记录与可退额度。需要 payment:read。
    #[tool(meta = kind::read())]
    async fn payment_order(&self, Parameters(p): Parameters<OrderParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        let request = json!({"appid": app_id, "order_no": p.order_no.trim()});
        let mut result = Map::new();
        result.insert("order".into(), ORDER_DETAIL.call().body(&request).await?);
        if p.include_refunds {
            result.insert("refunds".into(), REFUND_ORDER.call().body(&request).await?);
        }
        if p.include_refundable {
            result.insert("refundable".into(), REFUNDABLE.call().body(&request).await?);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 把一笔订单的 PDF 凭证寄到指定邮箱（客服代开、对账留档）。邮件发出后无法撤回，先确认收件地址。需要 payment:write。
    #[tool(meta = kind::write())]
    async fn payment_email_receipt(&self, Parameters(p): Parameters<EmailReceiptParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            ORDER_RECEIPT_EMAIL
                .call()
                .body(body! {
                    "appid" => app_id, "order_no" => p.order_no.trim(), "email" => p.email.trim(),
                    "locale" => non_empty(&p.locale), "documentType" => non_empty(&p.document_type),
                    "timezone" => non_empty(&p.timezone),
                })
                .await?,
        ))
    }

    /// 凭证能力自述：可选的凭证语言、当前环境是否具备中日韩字体等。指定 locale 前可先看。
    #[tool(meta = kind::write_idempotent())]
    async fn payment_receipt_options(&self, Parameters(p): Parameters<ReceiptOptionsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(RECEIPT_OPTIONS.call().body(json!({"appid": app_id})).await?))
    }

    // ── 退款 ──

    /// 应用的退款单列表。单笔订单的退款记录用 payment_order(include_refunds=true)。需要 payment:read。
    #[tool(meta = kind::read())]
    async fn payment_refunds(&self, Parameters(p): Parameters<RefundsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            REFUND_LIST
                .call()
                .body(body! {
                    "appid" => app_id, "status" => non_empty(&p.status), "payment_method" => non_empty(&p.payment_method),
                    "keyword" => non_empty(&p.keyword), "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 对一笔已支付订单发起退款（向支付渠道提交，钱会真实退回，不可撤销）。
    ///
    /// 执行前先用 payment_order(include_refundable=true) 看可退金额与渠道能力，再向用户复述订单号、金额与是否回收权益并取得确认。
    /// 渠道异步处理时退款单状态为 processing，可用 payment_sync_refund 主动同步。需要 payment:write。
    #[tool(meta = kind::destructive())]
    async fn payment_refund(&self, Parameters(p): Parameters<RefundParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        let amount = if p.amount.trim().is_empty() { None } else { Some(money(&p.amount)?) };
        Ok(Reply(
            REFUND_CREATE
                .call()
                .body(body! {
                    "appid" => app_id, "order_no" => p.order_no.trim(), "amount" => amount,
                    "reason" => non_empty(&p.reason), "reverse_fulfillment" => p.reverse_fulfillment,
                })
                .await?,
        ))
    }

    /// 向支付渠道查询并同步一张退款单的最新状态（用于 processing 状态迟迟不变时）。需要 payment:write。
    #[tool(meta = kind::write_idempotent())]
    async fn payment_sync_refund(&self, Parameters(p): Parameters<SyncRefundParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(REFUND_SYNC.call().body(json!({"appid": app_id, "refund_no": p.refund_no.trim()})).await?))
    }

    // ── 交易设置与概览 ──

    /// 应用的交易设置（积分兑换率、支付后自动寄凭证、凭证语言、钱包币种），可附带时间窗内的交易概览。
    #[tool(meta = kind::read())]
    async fn payment_commerce(&self, Parameters(p): Parameters<CommerceParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("settings".into(), COMMERCE.at(path! {"appkey" => p.app}).await?);
        if p.include_overview {
            let overview =
                COMMERCE_OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"start" => p.start, "end" => p.end}).await?;
            result.insert("overview".into(), overview);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 修改应用交易设置。只传要改的字段，其余保持原值（后端是整体覆盖，这里先读后合并）。改兑换率会影响之后的积分充值订单。
    #[tool(meta = kind::write())]
    async fn payment_update_commerce(&self, Parameters(p): Parameters<UpdateCommerceParams>) -> ToolResult {
        let current = COMMERCE.at(path! {"appkey" => p.app}).await?;
        let field = |name: &str| current.get(name).cloned().unwrap_or(Value::Null);
        let or_empty = |value: Value| if truthy(&value) { value } else { json!("") };
        let mut merged = Map::new();
        merged.insert("integralPerCurrency".into(), field("integralPerCurrency"));
        merged.insert("receiptEmailOnPaid".into(), json!(truthy(&field("receiptEmailOnPaid"))));
        merged.insert("receiptLocale".into(), or_empty(field("receiptLocale")));
        merged.insert("walletCurrency".into(), or_empty(field("walletCurrency")));
        let wallet_currency = p.wallet_currency.as_deref().filter(|text| !text.is_empty()).map(str::to_uppercase);
        let changes = body! {
            "integralPerCurrency" => p.integral_per_currency, "receiptEmailOnPaid" => p.receipt_email_on_paid,
            "receiptLocale" => p.receipt_locale, "walletCurrency" => wallet_currency,
        };
        if let Value::Object(changes) = changes {
            merged.extend(changes);
        }
        if !truthy(&merged["integralPerCurrency"]) {
            merged.insert("integralPerCurrency".into(), json!(100));
        }
        Ok(Reply(COMMERCE_UPDATE.at(path! {"appkey" => p.app}).body(merged).await?))
    }
}
