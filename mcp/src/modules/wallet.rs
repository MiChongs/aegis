//! 钱包：用户余额与流水、应用级资金流水与统计、管理员调整余额、把流水凭证寄到邮箱。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use rust_decimal::Decimal;
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolResult, UserId, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    USER_WALLET = GET "/api/admin/apps/:appkey/users/:userId/wallet";
    USER_TRANSACTIONS = GET "/api/admin/apps/:appkey/users/:userId/wallet/transactions";
    APP_TRANSACTIONS = GET "/api/admin/apps/:appkey/wallet/transactions";
    APP_STATS = GET "/api/admin/apps/:appkey/wallet/stats";
    ADJUST = POST "/api/admin/apps/:appkey/wallet/adjust";
    RECEIPT_EMAIL = POST "/api/admin/apps/:appkey/wallet/receipt/email";
}

/// 单次调整金额的上限。
const MAX_ADJUST: i64 = 100_000_000;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 同时取该用户的钱包流水
    #[serde(default)]
    pub include_transactions: bool,
    /// 流水类型：recharge 充值 / consume 业务消费 / refund 退款入账 / admin_adjust 管理员调整 / vip_purchase 余额购会员 / order_pay 余额付订单 / card_key 卡密 / points_exchange 积分兑换 / invite 邀请奖励 / leaderboard 排行榜奖励 / ai_refund AI 退款；空为不限
    #[serde(default, rename = "type")]
    #[schemars(extend("enum" = ["", "recharge", "consume", "refund", "admin_adjust", "vip_purchase", "order_pay", "card_key", "points_exchange", "invite", "leaderboard", "ai_refund"]))]
    pub kind: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TransactionsParams {
    pub app: AppRef,
    /// 只看某个用户（管理端用户 ID），留空看全应用
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 流水类型：recharge 充值 / consume 业务消费 / refund 退款入账 / admin_adjust 管理员调整 / vip_purchase 余额购会员 / order_pay 余额付订单 / card_key 卡密 / points_exchange 积分兑换 / invite 邀请奖励 / leaderboard 排行榜奖励 / ai_refund AI 退款；空为不限
    #[serde(default, rename = "type")]
    #[schemars(extend("enum" = ["", "recharge", "consume", "refund", "admin_adjust", "vip_purchase", "order_pay", "card_key", "points_exchange", "invite", "leaderboard", "ai_refund"]))]
    pub kind: String,
    /// in 入账 / out 出账，空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "in", "out"]))]
    pub direction: String,
    /// 按流水号 / 标题 / 备注 / 关联订单号搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub start: IsoTime,
    #[serde(default)]
    pub end: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    #[serde(default)]
    pub start: IsoTime,
    #[serde(default)]
    pub end: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AdjustParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 调整金额（十进制字符串，最多两位小数）：正数加钱、负数扣钱，如 "10.50" / "-3"
    #[schemars(length(min = 1))]
    pub amount: String,
    /// 调整原因（写入流水备注，用户可见），留空为「管理员余额调整」
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EmailReceiptParams {
    pub app: AppRef,
    /// 钱包流水号（WAL 开头）
    #[schemars(length(min = 1))]
    pub transaction_no: String,
    /// 收件邮箱（可以是任意地址，操作记入审计）
    #[schemars(length(min = 3))]
    pub to: String,
    /// 凭证语言（BCP 47，如 zh-Hans / en / ja），留空按用户设置
    #[serde(default)]
    pub locale: String,
    /// 凭证类型：receipt 收据 / credit_note 退款凭证；留空按流水类型推导
    #[serde(default)]
    #[schemars(extend("enum" = ["", "receipt", "credit_note"]))]
    pub document_type: String,
    /// 凭证上时间的时区（IANA，如 Asia/Shanghai），留空按用户设置再空为 UTC
    #[serde(default)]
    pub timezone: String,
}

#[tool_router(router = wallet_router, vis = "pub(crate)")]
impl AegisServer {
    /// 某用户的钱包：余额、冻结金额、累计充值与累计消费，可附带该用户的流水分页。需要 app:user:read。
    #[tool(meta = kind::read())]
    async fn wallet_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let mut result = Map::new();
        let wallet = USER_WALLET.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?;
        result.insert("wallet".into(), wallet);
        if p.include_transactions {
            let transactions = USER_TRANSACTIONS
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .query(q! {"type" => p.kind, "page" => p.page, "limit" => p.limit})
                .await?;
            result.insert("transactions".into(), transactions);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 按应用查钱包流水（全部用户的资金往来），可按用户、类型、方向、关键词、时间窗筛选。时间也接受 YYYY-MM-DD 或 Unix 秒。
    #[tool(meta = kind::read())]
    async fn wallet_transactions(&self, Parameters(p): Parameters<TransactionsParams>) -> ToolResult {
        Ok(Reply(
            APP_TRANSACTIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "type" => p.kind, "direction" => p.direction, "keyword" => p.keyword,
                    "start" => p.start, "end" => p.end, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 应用资金面板：时间窗内的入账 / 出账汇总、按类型分布、余额总量。
    #[tool(meta = kind::read())]
    async fn wallet_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(APP_STATS.at(path! {"appkey" => p.app}).query(q! {"start" => p.start, "end" => p.end}).await?))
    }

    /// 管理员调整用户钱包余额（类型 admin_adjust，立即生效，余额不足时扣减被拒绝）。
    ///
    /// 动的是真金白银：执行前先向用户确认用户、金额与正负方向。后端没有幂等键，同一调用重复执行会重复记账，
    /// 失败重试前先用 wallet_transactions 核对是否已经入账。反向操作需要再调一次相反金额。需要 app:write。
    #[tool(meta = kind::destructive())]
    async fn wallet_adjust(&self, Parameters(p): Parameters<AdjustParams>) -> ToolResult {
        let text = p.amount.trim();
        let Ok(value) = text.parse::<Decimal>() else {
            fail!("金额格式无效，请用十进制数字字符串，如 10.50 或 -3");
        };
        if value.is_zero() {
            fail!("调整金额不能为 0");
        }
        if value.normalize().scale() > 2 {
            fail!("调整金额最多保留两位小数");
        }
        if value.abs() > Decimal::from(MAX_ADJUST) {
            fail!("单次调整金额不能超过 100,000,000");
        }
        Ok(Reply(
            ADJUST
                .at(path! {"appkey" => p.app})
                .body(body! {"userId" => p.user_id, "amount" => text, "reason" => p.reason})
                .await?,
        ))
    }

    /// 把一笔钱包流水的 PDF 凭证寄到指定邮箱（客服代开、对账留档）。邮件发出后无法撤回，先确认收件地址。
    #[tool(meta = kind::write())]
    async fn wallet_email_receipt(&self, Parameters(p): Parameters<EmailReceiptParams>) -> ToolResult {
        Ok(Reply(
            RECEIPT_EMAIL
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "transactionNo" => p.transaction_no.trim(),
                    "to" => p.to.trim(),
                    "locale" => non_empty(&p.locale),
                    "documentType" => non_empty(&p.document_type),
                    "timezone" => non_empty(&p.timezone),
                })
                .await?,
        ))
    }
}
