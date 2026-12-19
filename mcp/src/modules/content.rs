//! 内容与通知：应用公告、Banner、用户站内信（发送与清理）、站内信群发任务（全站或按人群、定时、取消、撤回）、平台公告、内容总览。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, kind};
use crate::{body, fail, path, q, routes};

routes! {
    OVERVIEW = GET "/api/admin/apps/:appkey/content/overview";

    NOTICES = GET "/api/admin/apps/:appkey/notices";
    NOTICE_CREATE = POST "/api/admin/apps/:appkey/notices";
    NOTICE_UPDATE = PUT "/api/admin/apps/:appkey/notices/:noticeId";
    NOTICE_DELETE = DELETE "/api/admin/apps/:appkey/notices/:noticeId";
    NOTICES_DELETE = DELETE "/api/admin/apps/:appkey/notices";

    BANNERS = GET "/api/admin/apps/:appkey/banners";
    BANNER_CREATE = POST "/api/admin/apps/:appkey/banners";
    BANNER_UPDATE = PUT "/api/admin/apps/:appkey/banners/:bannerId";
    BANNER_DELETE = DELETE "/api/admin/apps/:appkey/banners/:bannerId";
    BANNERS_DELETE = DELETE "/api/admin/apps/:appkey/banners";
    BANNERS_ORDER = PUT "/api/admin/apps/:appkey/banners/order";

    NOTIFICATIONS = GET "/api/admin/apps/:appkey/notifications";
    NOTIFY_BULK = POST "/api/admin/apps/:appkey/notifications/bulk";
    NOTIFICATIONS_DELETE = DELETE "/api/admin/apps/:appkey/notifications";
    NOTIFICATIONS_DELETE_BY_FILTER = POST "/api/admin/apps/:appkey/notifications/delete-by-filter";

    CAMPAIGN_CATALOG = GET "/api/admin/apps/:appkey/notifications/campaigns/catalog";
    CAMPAIGN_PREVIEW = POST "/api/admin/apps/:appkey/notifications/campaigns/preview";
    CAMPAIGNS = GET "/api/admin/apps/:appkey/notifications/campaigns";
    CAMPAIGN_CREATE = POST "/api/admin/apps/:appkey/notifications/campaigns";
    CAMPAIGN = GET "/api/admin/apps/:appkey/notifications/campaigns/:campaignId";
    CAMPAIGN_CANCEL = POST "/api/admin/apps/:appkey/notifications/campaigns/:campaignId/cancel";
    CAMPAIGN_RECALL = POST "/api/admin/apps/:appkey/notifications/campaigns/:campaignId/recall";

    ANNOUNCEMENTS = GET "/api/admin/system/announcements";
    ANNOUNCEMENT = GET "/api/admin/system/announcements/:id";
    ANNOUNCEMENT_CREATE = POST "/api/admin/system/announcements";
    ANNOUNCEMENT_UPDATE = PUT "/api/admin/system/announcements/:id";
    ANNOUNCEMENT_DELETE = DELETE "/api/admin/system/announcements/:id";
    ANNOUNCEMENT_PUBLISH = POST "/api/admin/system/announcements/:id/publish";
    ANNOUNCEMENT_ARCHIVE = POST "/api/admin/system/announcements/:id/archive";
}

/// 空串转 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// 点击动作：三项都没给时为 None。
fn action_of(action_type: &str, target: &str, label: &str) -> Option<Value> {
    let action = body! {"type" => or_none(action_type), "target" => or_none(target), "label" => or_none(label)};
    action.as_object().is_some_and(|map| !map.is_empty()).then_some(action)
}

fn default_notice_type() -> String {
    "notice".into()
}

fn default_notice_level() -> String {
    "normal".into()
}

fn default_draft() -> String {
    "draft".into()
}

fn default_system() -> String {
    "system".into()
}

fn default_info() -> String {
    "info".into()
}

fn default_scope() -> String {
    "all".into()
}

fn default_account() -> String {
    "available".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct NoticesParams {
    pub app: AppRef,
    /// 生命周期状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "draft", "published", "archived"]))]
    pub status: String,
    /// 公告类型
    #[serde(default, rename = "type")]
    #[schemars(extend("enum" = ["", "notice", "activity", "maintenance", "update", "security"]))]
    pub kind: String,
    /// 提示级别
    #[serde(default)]
    #[schemars(extend("enum" = ["", "normal", "important", "critical"]))]
    pub level: String,
    /// 按标题或正文搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateNoticeParams {
    pub app: AppRef,
    /// 公告标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 正文（Markdown）
    #[schemars(length(min = 1))]
    pub content: String,
    /// 公告类型
    #[serde(default = "default_notice_type", rename = "type")]
    #[schemars(extend("enum" = ["notice", "activity", "maintenance", "update", "security"]))]
    pub kind: String,
    /// 提示级别
    #[serde(default = "default_notice_level")]
    #[schemars(extend("enum" = ["normal", "important", "critical"]))]
    pub level: String,
    /// draft 存草稿 / published 立即对用户可见
    #[serde(default = "default_draft")]
    #[schemars(extend("enum" = ["draft", "published"]))]
    pub status: String,
    /// 是否置顶
    #[serde(default)]
    pub pinned: bool,
    #[serde(default)]
    pub start_time: IsoTime,
    #[serde(default)]
    pub end_time: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateNoticeParams {
    pub app: AppRef,
    /// 公告 ID
    #[schemars(range(min = 1))]
    pub notice_id: i64,
    /// 新标题
    #[serde(default)]
    pub title: Option<String>,
    /// 新正文（Markdown）
    #[serde(default)]
    pub content: Option<String>,
    /// 公告类型
    #[serde(default, rename = "type")]
    #[schemars(extend("enum" = ["notice", "activity", "maintenance", "update", "security", null]))]
    pub kind: Option<String>,
    /// 提示级别
    #[serde(default)]
    #[schemars(extend("enum" = ["normal", "important", "critical", null]))]
    pub level: Option<String>,
    /// 改为 published 即发布，archived 即下线归档
    #[serde(default)]
    #[schemars(extend("enum" = ["draft", "published", "archived", null]))]
    pub status: Option<String>,
    /// 是否置顶
    #[serde(default)]
    pub pinned: Option<bool>,
    /// 生效时间 ISO 8601
    #[serde(default)]
    pub start_time: Option<String>,
    /// 结束时间 ISO 8601
    #[serde(default)]
    pub end_time: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteNoticesParams {
    pub app: AppRef,
    /// ID 列表
    #[schemars(length(min = 1, max = 500))]
    pub notice_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BannersParams {
    pub app: AppRef,
    /// 启用状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "enabled", "disabled"]))]
    pub status: String,
    /// Banner 类型（应用自定义）
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 按标题搜索
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateBannerParams {
    pub app: AppRef,
    /// Banner 标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 图片地址（先在控制台上传图片，或填外链）
    pub header: String,
    /// 点击跳转地址
    #[serde(default)]
    pub url: String,
    /// Banner 正文
    #[serde(default)]
    pub content: String,
    /// Banner 类型（应用自定义）
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 位置序号
    #[serde(default)]
    pub position: Option<i64>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub status: bool,
    #[serde(default)]
    pub start_time: IsoTime,
    #[serde(default)]
    pub end_time: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateBannerParams {
    pub app: AppRef,
    /// Banner ID（content_banners 结果里的 id）
    #[schemars(range(min = 1))]
    pub banner_id: i64,
    /// 新标题
    #[serde(default)]
    pub title: Option<String>,
    /// 图片地址
    #[serde(default)]
    pub header: Option<String>,
    /// 点击跳转地址
    #[serde(default)]
    pub url: Option<String>,
    /// Banner 正文
    #[serde(default)]
    pub content: Option<String>,
    /// Banner 类型（应用自定义）
    #[serde(default, rename = "type")]
    pub kind: Option<String>,
    /// 位置序号
    #[serde(default)]
    pub position: Option<i64>,
    /// 启用 / 停用
    #[serde(default)]
    pub status: Option<bool>,
    /// 生效时间 ISO 8601
    #[serde(default)]
    pub start_time: Option<String>,
    /// 结束时间 ISO 8601
    #[serde(default)]
    pub end_time: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReorderBannersParams {
    pub app: AppRef,
    /// 完整的展示顺序（全部 Banner ID）
    #[schemars(length(min = 1))]
    pub banner_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteBannersParams {
    pub app: AppRef,
    /// ID 列表
    #[schemars(length(min = 1, max = 500))]
    pub banner_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct NotificationsParams {
    pub app: AppRef,
    /// 按标题或正文搜索
    #[serde(default)]
    pub keyword: String,
    /// 站内信分类
    #[serde(default)]
    pub category: String,
    /// 消息类型
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 提示级别
    #[serde(default)]
    pub level: String,
    /// 已读状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "read", "unread"]))]
    pub status: String,
    /// 只看发给这个用户（管理端用户 ID）的
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 只看某个群发任务发出的（content_campaigns 可查）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub campaign_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct NotifyUsersParams {
    pub app: AppRef,
    /// 站内信标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 站内信正文
    #[schemars(length(min = 1))]
    pub content: String,
    /// 接收人用户 ID；不填则按 keyword / enabled 筛选用户群发
    #[serde(default)]
    #[schemars(length(max = 5000))]
    pub user_ids: Option<Vec<i64>>,
    /// 不指定 user_ids 时按关键词筛选接收人
    #[serde(default)]
    pub keyword: String,
    /// 群发时只发给正常账号
    #[serde(default)]
    pub enabled_only: Option<bool>,
    /// 群发时最多发给多少人
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_recipients: Option<i64>,
    /// 消息类型，决定站内信分类（如 system / activity）
    #[serde(default = "default_system", rename = "type")]
    pub kind: String,
    /// 站内信分类
    #[serde(default)]
    pub category: String,
    /// info / warning / error 等
    #[serde(default = "default_info")]
    pub level: String,
    /// 配图地址
    #[serde(default)]
    pub image: String,
    /// 点击动作：route 应用内路由键 / url https 链接
    #[serde(default)]
    #[schemars(extend("enum" = ["", "route", "url"]))]
    pub action_type: String,
    /// 点击动作的目标（路由键或链接）
    #[serde(default)]
    pub action_target: String,
    /// 点击动作的按钮文字
    #[serde(default)]
    pub action_label: String,
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteNotificationsParams {
    pub app: AppRef,
    /// 按 ID 删除
    #[serde(default)]
    pub notification_ids: Option<Vec<i64>>,
    /// 按筛选条件删除：关键词
    #[serde(default)]
    pub keyword: String,
    /// 按筛选条件删除：站内信分类
    #[serde(default)]
    pub category: String,
    /// 按筛选条件删除：消息类型
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 按筛选条件删除：提示级别
    #[serde(default)]
    pub level: String,
    /// 按筛选删除时最多删除条数
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_count: Option<i64>,
}

// ── 群发任务 ──

/// 群发人群参数（预览与发起共用）。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewAudienceParams {
    pub app: AppRef,
    /// 人群范围：all 全站（一键全站）/ users 指定用户 / filter 按条件筛选
    #[serde(default = "default_scope")]
    #[schemars(extend("enum" = ["all", "users", "filter"]))]
    pub scope: String,
    /// scope=users 时必填：接收人用户 ID，最多 10000（更多请用 filter）
    #[serde(default)]
    #[schemars(length(max = 10000))]
    pub user_ids: Option<Vec<i64>>,
    /// 排除这些用户（任何范围都生效），最多 10000
    #[serde(default)]
    #[schemars(length(max = 10000))]
    pub exclude_user_ids: Option<Vec<i64>>,
    /// 账号状态：available 可用账号（已启用、不在禁用期、无生效封禁）/ all 不论状态 / disabled 只发被禁用的
    #[serde(default = "default_account")]
    #[schemars(extend("enum" = ["available", "all", "disabled"]))]
    pub account: String,
    /// 仅 filter：账号、昵称、邮箱、手机号模糊匹配，或等于用户 ID
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub keyword: String,
    /// 仅 filter：会员身份，空不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "member", "non_member", "lifetime", "non_lifetime"]))]
    pub membership: String,
    /// 仅 filter：注册不超过 N 天（新用户）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub registered_within_days: Option<i64>,
    /// 仅 filter：注册满 N 天（老用户）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub registered_before_days: Option<i64>,
    /// 仅 filter：最近 N 天登录或在线过（与 inactive_days 互斥）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub active_within_days: Option<i64>,
    /// 仅 filter：超过 N 天没登录也没在线（沉默召回）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub inactive_days: Option<i64>,
    /// 仅 filter：最低等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 1000))]
    pub min_level: Option<i64>,
    /// 仅 filter：最高等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 1000))]
    pub max_level: Option<i64>,
    /// 仅 filter：用这些平台的设备登录过（任一即可）
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["android", "ios", "harmonyos", "windows", "macos", "linux", "web"]}))]
    pub platforms: Option<Vec<String>>,
    /// 最多发给多少人（按用户 ID 升序取前 N 个），不填不限
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_recipients: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CampaignsParams {
    pub app: AppRef,
    /// 任务状态：scheduled 定时 / queued 排队 / running 发送中 / succeeded 完成 / failed 失败 / cancelled 已取消 / recalling 撤回中 / recalled 已撤回
    #[serde(default)]
    #[schemars(extend("enum" = ["", "scheduled", "queued", "running", "succeeded", "failed", "cancelled", "recalling", "recalled"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_campaign_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

fn default_campaign_limit() -> i64 {
    20
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CampaignParams {
    pub app: AppRef,
    /// 群发任务 ID（content_campaigns 可查）
    #[schemars(range(min = 1))]
    pub campaign_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateCampaignParams {
    pub app: AppRef,
    /// 站内信标题
    #[schemars(length(min = 1, max = 200))]
    pub title: String,
    /// 人群范围：all 全站（一键全站）/ users 指定用户 / filter 按条件筛选
    #[schemars(extend("enum" = ["all", "users", "filter"]))]
    pub scope: String,
    /// 正文；留空用标题兜底
    #[serde(default)]
    pub content: String,
    /// scope=users 时必填：接收人用户 ID，最多 10000（更多请用 filter）
    #[serde(default)]
    #[schemars(length(max = 10000))]
    pub user_ids: Option<Vec<i64>>,
    /// 排除这些用户（任何范围都生效），最多 10000
    #[serde(default)]
    #[schemars(length(max = 10000))]
    pub exclude_user_ids: Option<Vec<i64>>,
    /// 账号状态：available 可用账号（已启用、不在禁用期、无生效封禁）/ all 不论状态 / disabled 只发被禁用的
    #[serde(default = "default_account")]
    #[schemars(extend("enum" = ["available", "all", "disabled"]))]
    pub account: String,
    /// 仅 filter：账号、昵称、邮箱、手机号模糊匹配，或等于用户 ID
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub keyword: String,
    /// 仅 filter：会员身份，空不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "member", "non_member", "lifetime", "non_lifetime"]))]
    pub membership: String,
    /// 仅 filter：注册不超过 N 天（新用户）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub registered_within_days: Option<i64>,
    /// 仅 filter：注册满 N 天（老用户）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub registered_before_days: Option<i64>,
    /// 仅 filter：最近 N 天登录或在线过（与 inactive_days 互斥）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub active_within_days: Option<i64>,
    /// 仅 filter：超过 N 天没登录也没在线（沉默召回）
    #[serde(default)]
    #[schemars(range(min = 1, max = 3650))]
    pub inactive_days: Option<i64>,
    /// 仅 filter：最低等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 1000))]
    pub min_level: Option<i64>,
    /// 仅 filter：最高等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 1000))]
    pub max_level: Option<i64>,
    /// 仅 filter：用这些平台的设备登录过（任一即可）
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["android", "ios", "harmonyos", "windows", "macos", "linux", "web"]}))]
    pub platforms: Option<Vec<String>>,
    /// 最多发给多少人（按用户 ID 升序取前 N 个），不填不限
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_recipients: Option<i64>,
    /// 消息类型，默认 announcement
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 站内信分类，默认 announcement（公告活动）；可选值见 content_campaign_catalog
    #[serde(default)]
    pub category: String,
    /// 提示级别
    #[serde(default = "default_info")]
    #[schemars(extend("enum" = ["info", "success", "warning", "error"]))]
    pub level: String,
    /// 配图地址（https）
    #[serde(default)]
    pub image: String,
    /// 点击动作：route 应用内路由键 / url https 链接
    #[serde(default)]
    #[schemars(extend("enum" = ["", "route", "url"]))]
    pub action_type: String,
    /// 点击动作的目标（路由键或链接）
    #[serde(default)]
    pub action_target: String,
    /// 点击动作的按钮文字
    #[serde(default)]
    pub action_label: String,
    /// 过期时间 ISO 8601，一年内；定时发送时必须晚于定时时间。留空不过期
    #[serde(default)]
    pub expires_at: String,
    /// 定时发送 ISO 8601，90 天内；留空或已到点即立刻排队
    #[serde(default)]
    pub scheduled_at: String,
    /// 附加元数据
    #[serde(default)]
    pub metadata: Option<Map<String, Value>>,
    /// 幂等键：同一个值重复提交返回第一次的任务（created=false）；留空自动生成
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub request_id: String,
}

/// 人群条件，借用两种参数结构里的同名字段。
struct Audience<'a> {
    scope: &'a str,
    user_ids: &'a Option<Vec<i64>>,
    exclude_user_ids: &'a Option<Vec<i64>>,
    account: &'a str,
    keyword: &'a str,
    membership: &'a str,
    registered_within_days: Option<i64>,
    registered_before_days: Option<i64>,
    active_within_days: Option<i64>,
    inactive_days: Option<i64>,
    min_level: Option<i64>,
    max_level: Option<i64>,
    platforms: &'a Option<Vec<String>>,
    max_recipients: Option<i64>,
}

impl Audience<'_> {
    /// 组人群并做与后端同口径的前置检查：与范围无关的条件直接报错，不让后端静默清掉后扩大到全站。
    fn build(&self) -> Result<Map<String, Value>, ToolError> {
        let given: Vec<&str> = [
            ("keyword", !self.keyword.is_empty()),
            ("membership", !self.membership.is_empty()),
            ("registered_within_days", self.registered_within_days.is_some()),
            ("registered_before_days", self.registered_before_days.is_some()),
            ("active_within_days", self.active_within_days.is_some()),
            ("inactive_days", self.inactive_days.is_some()),
            ("min_level", self.min_level.is_some()),
            ("max_level", self.max_level.is_some()),
            ("platforms", self.platforms.as_ref().is_some_and(|items| !items.is_empty())),
        ]
        .into_iter()
        .filter_map(|(name, present)| present.then_some(name))
        .collect();
        let has_users = self.user_ids.as_ref().is_some_and(|ids| !ids.is_empty());
        let positive = |value: Option<i64>| value.filter(|n| *n != 0);
        if self.scope == "users" && !has_users {
            fail!("scope=users 时必须给 user_ids");
        }
        if self.scope != "users" && has_users {
            fail!("user_ids 只在 scope=users 时有效");
        }
        if self.scope != "filter" && !given.is_empty() {
            fail!("{} 只在 scope=filter 时有效；要按条件筛选请把 scope 设为 filter", given.join(", "));
        }
        if self.scope == "filter" && given.is_empty() {
            fail!("scope=filter 时至少给一个筛选条件；要发全站请用 scope=all");
        }
        if positive(self.active_within_days).is_some() && positive(self.inactive_days).is_some() {
            fail!("active_within_days 与 inactive_days 不能同时设置");
        }
        if let (Some(within), Some(before)) =
            (positive(self.registered_within_days), positive(self.registered_before_days))
            && before > within
        {
            fail!("registered_before_days 不能大于 registered_within_days（范围为空）");
        }
        if let (Some(min), Some(max)) = (positive(self.min_level), positive(self.max_level))
            && min > max
        {
            fail!("min_level 不能高于 max_level");
        }
        Ok(q! {
            "scope" => self.scope, "userIds" => self.user_ids, "excludeUserIds" => self.exclude_user_ids,
            "account" => self.account, "keyword" => self.keyword, "membership" => self.membership,
            "registeredWithinDays" => self.registered_within_days, "registeredBeforeDays" => self.registered_before_days,
            "activeWithinDays" => self.active_within_days, "inactiveDays" => self.inactive_days,
            "minLevel" => self.min_level, "maxLevel" => self.max_level, "platforms" => self.platforms,
            "limit" => self.max_recipients,
        })
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AnnouncementsParams {
    /// 给 ID 时取详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub announcement_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveAnnouncementParams {
    /// 公告标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 公告正文
    #[schemars(length(min = 1))]
    pub content: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub announcement_id: Option<i64>,
    /// 公告类型
    #[serde(default, rename = "type")]
    pub kind: String,
    /// 提示级别
    #[serde(default)]
    pub level: String,
    /// 是否置顶
    #[serde(default)]
    pub pinned: bool,
    #[serde(default)]
    pub expires_at: IsoTime,
    /// 附加元数据
    #[serde(default)]
    pub metadata: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AnnouncementStatusParams {
    /// 平台公告 ID
    #[schemars(range(min = 1))]
    pub announcement_id: i64,
    /// publish 发布 / archive 归档 / delete 删除
    #[schemars(extend("enum" = ["publish", "archive", "delete"]))]
    pub action: String,
}

#[tool_router(router = content_router, vis = "pub(crate)")]
impl AegisServer {
    /// 应用内容总览：Banner、公告的数量与状态分布。
    #[tool(meta = kind::read())]
    async fn content_overview(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).await?))
    }

    // ── 公告 ──

    /// 应用公告列表（分页）。
    #[tool(meta = kind::read())]
    async fn content_notices(&self, Parameters(p): Parameters<NoticesParams>) -> ToolResult {
        Ok(Reply(
            NOTICES
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "status" => p.status, "type" => p.kind, "level" => p.level, "keyword" => p.keyword,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 新建应用公告。默认存为草稿，确认后再用 content_update_notice 发布。
    #[tool(meta = kind::write())]
    async fn content_create_notice(&self, Parameters(p): Parameters<CreateNoticeParams>) -> ToolResult {
        Ok(Reply(
            NOTICE_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "title" => p.title, "content" => p.content, "type" => p.kind, "level" => p.level,
                    "status" => p.status, "pinned" => p.pinned,
                    "startTime" => or_none(&p.start_time), "endTime" => or_none(&p.end_time),
                })
                .await?,
        ))
    }

    /// 修改公告（只传要改的字段），也用于发布与归档。
    #[tool(meta = kind::write())]
    async fn content_update_notice(&self, Parameters(p): Parameters<UpdateNoticeParams>) -> ToolResult {
        Ok(Reply(
            NOTICE_UPDATE
                .at(path! {"appkey" => p.app, "noticeId" => p.notice_id})
                .body(body! {
                    "title" => p.title, "content" => p.content, "type" => p.kind, "level" => p.level,
                    "status" => p.status, "pinned" => p.pinned, "startTime" => p.start_time, "endTime" => p.end_time,
                })
                .await?,
        ))
    }

    /// 删除公告（一条或多条，不可恢复）。
    #[tool(meta = kind::destructive())]
    async fn content_delete_notices(&self, Parameters(p): Parameters<DeleteNoticesParams>) -> ToolResult {
        if let [single] = p.notice_ids[..] {
            return Ok(Reply(NOTICE_DELETE.at(path! {"appkey" => p.app, "noticeId" => single}).await?));
        }
        Ok(Reply(NOTICES_DELETE.at(path! {"appkey" => p.app}).body(json!({"ids": p.notice_ids})).await?))
    }

    // ── Banner ──

    /// 应用 Banner 列表（按展示顺序，不分页）。
    #[tool(meta = kind::read())]
    async fn content_banners(&self, Parameters(p): Parameters<BannersParams>) -> ToolResult {
        Ok(Reply(
            BANNERS
                .at(path! {"appkey" => p.app})
                .query(q! {"status" => p.status, "type" => p.kind, "keyword" => p.keyword})
                .await?,
        ))
    }

    /// 新建 Banner。图片上传是二进制接口，请提供已有图片地址。
    #[tool(meta = kind::write())]
    async fn content_create_banner(&self, Parameters(p): Parameters<CreateBannerParams>) -> ToolResult {
        Ok(Reply(
            BANNER_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "header" => p.header, "title" => p.title, "content" => p.content, "url" => p.url,
                    "type" => or_none(&p.kind), "position" => p.position, "status" => p.status,
                    "startTime" => or_none(&p.start_time), "endTime" => or_none(&p.end_time),
                })
                .await?,
        ))
    }

    /// 修改 Banner（只传要改的字段），也用于启停。
    #[tool(meta = kind::write())]
    async fn content_update_banner(&self, Parameters(p): Parameters<UpdateBannerParams>) -> ToolResult {
        Ok(Reply(
            BANNER_UPDATE
                .at(path! {"appkey" => p.app, "bannerId" => p.banner_id})
                .body(body! {
                    "header" => p.header, "title" => p.title, "content" => p.content, "url" => p.url,
                    "type" => p.kind, "position" => p.position, "status" => p.status,
                    "startTime" => p.start_time, "endTime" => p.end_time,
                })
                .await?,
        ))
    }

    /// 调整 Banner 展示顺序：提交完整顺序。
    #[tool(meta = kind::write_idempotent())]
    async fn content_reorder_banners(&self, Parameters(p): Parameters<ReorderBannersParams>) -> ToolResult {
        Ok(Reply(BANNERS_ORDER.at(path! {"appkey" => p.app}).body(json!({"ids": p.banner_ids})).await?))
    }

    /// 删除 Banner（一条或多条，不可恢复）。
    #[tool(meta = kind::destructive())]
    async fn content_delete_banners(&self, Parameters(p): Parameters<DeleteBannersParams>) -> ToolResult {
        if let [single] = p.banner_ids[..] {
            return Ok(Reply(BANNER_DELETE.at(path! {"appkey" => p.app, "bannerId" => single}).await?));
        }
        Ok(Reply(BANNERS_DELETE.at(path! {"appkey" => p.app}).body(json!({"ids": p.banner_ids})).await?))
    }

    // ── 站内信 ──

    /// 应用里已发出的用户站内信（管理视图，分页，含已过期的）。列表项带 campaignId（单条投递为 null）。
    #[tool(meta = kind::read())]
    async fn content_notifications(&self, Parameters(p): Parameters<NotificationsParams>) -> ToolResult {
        Ok(Reply(
            NOTIFICATIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "keyword" => p.keyword, "category" => p.category, "type" => p.kind, "level" => p.level,
                    "status" => p.status, "userId" => p.user_id, "campaignId" => p.campaign_id,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 给用户发站内信，实时推送到用户全部设备。可指定用户，也可按筛选条件群发。发送前务必向用户确认接收范围与内容。
    ///
    /// 内部也建一个群发任务。不超过 2000 人时当场发完，返回 delivered、recipientIds 与 async=false；更多时转后台，
    /// 立刻返回 async=true、delivered=0 与 campaign（用 content_campaign 看进度，可取消或撤回）。
    /// 全站、按会员 / 活跃 / 平台等条件或定时群发请用 content_create_campaign。
    #[tool(meta = kind::destructive())]
    async fn content_notify_users(&self, Parameters(p): Parameters<NotifyUsersParams>) -> ToolResult {
        let has_users = p.user_ids.as_ref().is_some_and(|ids| !ids.is_empty());
        let has_limit = p.max_recipients.is_some_and(|n| n != 0);
        if !has_users && p.keyword.is_empty() && !has_limit {
            fail!("未指定 user_ids 时，必须给 keyword 或 max_recipients 限定群发范围，避免误发全体用户");
        }
        let action = action_of(&p.action_type, &p.action_target, &p.action_label);
        Ok(Reply(
            NOTIFY_BULK
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "userIds" => p.user_ids, "keyword" => or_none(&p.keyword), "enabled" => p.enabled_only,
                    "limit" => p.max_recipients, "type" => p.kind, "category" => or_none(&p.category),
                    "title" => p.title, "content" => p.content, "level" => p.level, "image" => or_none(&p.image),
                    "action" => action, "expiresAt" => or_none(&p.expires_at),
                })
                .await?,
        ))
    }

    /// 删除已发出的站内信（用户端随之消失，不可恢复）。给 ID 就按 ID 删，否则按筛选条件删。
    #[tool(meta = kind::destructive())]
    async fn content_delete_notifications(&self, Parameters(p): Parameters<DeleteNotificationsParams>) -> ToolResult {
        if let Some(ids) = p.notification_ids.as_ref().filter(|ids| !ids.is_empty()) {
            return Ok(Reply(NOTIFICATIONS_DELETE.at(path! {"appkey" => p.app}).body(json!({"ids": ids})).await?));
        }
        if p.keyword.is_empty() && p.category.is_empty() && p.kind.is_empty() && p.level.is_empty() {
            fail!("按筛选删除时至少给一个条件（keyword / category / type / level）");
        }
        Ok(Reply(
            NOTIFICATIONS_DELETE_BY_FILTER
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "keyword" => or_none(&p.keyword), "category" => or_none(&p.category),
                    "type" => or_none(&p.kind), "level" => or_none(&p.level), "limit" => p.max_count,
                })
                .await?,
        ))
    }

    // ── 群发任务 ──

    /// 群发任务的表单目录：预设人群（全站、会员、新用户、活跃、沉默、各平台……及其 audience）、平台、会员身份、账号状态、分类、任务状态、上限。
    #[tool(meta = kind::read())]
    async fn content_campaign_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CAMPAIGN_CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 预览群发人群（只数人、不写数据）：返回归一后的 audience、中文摘要 label、人数 total 与至多 10 个样例用户。
    ///
    /// 参数与 content_create_campaign 的人群参数相同；发起群发前先用它核对人数并告诉用户。
    #[tool(meta = kind::read())]
    async fn content_preview_audience(&self, Parameters(p): Parameters<PreviewAudienceParams>) -> ToolResult {
        let audience = Audience {
            scope: &p.scope,
            user_ids: &p.user_ids,
            exclude_user_ids: &p.exclude_user_ids,
            account: &p.account,
            keyword: &p.keyword,
            membership: &p.membership,
            registered_within_days: p.registered_within_days,
            registered_before_days: p.registered_before_days,
            active_within_days: p.active_within_days,
            inactive_days: p.inactive_days,
            min_level: p.min_level,
            max_level: p.max_level,
            platforms: &p.platforms,
            max_recipients: p.max_recipients,
        }
        .build()?;
        Ok(Reply(CAMPAIGN_PREVIEW.at(path! {"appkey" => p.app}).body(json!({"audience": audience})).await?))
    }

    /// 站内信群发任务列表（新的在前）：标题、人群摘要、状态、人数 total、进度 processed / delivered / skipped、撤回条数。
    #[tool(meta = kind::read())]
    async fn content_campaigns(&self, Parameters(p): Parameters<CampaignsParams>) -> ToolResult {
        Ok(Reply(
            CAMPAIGNS
                .at(path! {"appkey" => p.app})
                .query(q! {"status" => p.status, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一个群发任务的详情与进度，另现算已读人数 readCount。失败、取消、撤回的说明在 message。
    #[tool(meta = kind::read())]
    async fn content_campaign(&self, Parameters(p): Parameters<CampaignParams>) -> ToolResult {
        Ok(Reply(CAMPAIGN.at(path! {"appkey" => p.app, "campaignId" => p.campaign_id}).await?))
    }

    /// 发起站内信群发任务（后台分批写入并实时推送，立刻返回 {campaign, created}）。可一键全站、指定用户或按条件筛选，可定时。
    ///
    /// 发起前必须先用 content_preview_audience 预览同样的人群，把人数 total 与标题、正文、发送时间复述给用户并取得确认，
    /// scope=all（全站）尤其如此。已发出的消息只能用 content_recall_campaign 整体撤回；重试同一次发起请复用返回的 requestId。
    #[tool(meta = kind::destructive())]
    async fn content_create_campaign(&self, Parameters(p): Parameters<CreateCampaignParams>) -> ToolResult {
        let audience = Audience {
            scope: &p.scope,
            user_ids: &p.user_ids,
            exclude_user_ids: &p.exclude_user_ids,
            account: &p.account,
            keyword: &p.keyword,
            membership: &p.membership,
            registered_within_days: p.registered_within_days,
            registered_before_days: p.registered_before_days,
            active_within_days: p.active_within_days,
            inactive_days: p.inactive_days,
            min_level: p.min_level,
            max_level: p.max_level,
            platforms: &p.platforms,
            max_recipients: p.max_recipients,
        }
        .build()?;
        let action = action_of(&p.action_type, &p.action_target, &p.action_label);
        let request_id = match p.request_id.trim() {
            "" => uuid::Uuid::new_v4().simple().to_string(),
            given => given.to_owned(),
        };
        Ok(Reply(
            CAMPAIGN_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "requestId" => request_id, "type" => or_none(&p.kind), "category" => or_none(&p.category),
                    "title" => p.title, "content" => or_none(&p.content), "level" => p.level, "action" => action,
                    "image" => or_none(&p.image), "expiresAt" => or_none(&p.expires_at), "metadata" => p.metadata,
                    "scheduledAt" => or_none(&p.scheduled_at), "audience" => audience,
                })
                .await?,
        ))
    }

    /// 取消定时、排队或发送中的群发任务。发送中的写完当前一批就停，已发出的消息保留（要收回请用 content_recall_campaign）。
    #[tool(meta = kind::write_idempotent())]
    async fn content_cancel_campaign(&self, Parameters(p): Parameters<CampaignParams>) -> ToolResult {
        Ok(Reply(CAMPAIGN_CANCEL.at(path! {"appkey" => p.app, "campaignId" => p.campaign_id}).await?))
    }

    /// 撤回群发任务：后台把这个任务发出的全部消息从每个收件人的消息中心删掉（不可恢复）；还没开始的直接取消。
    ///
    /// 影响这个任务的全部收件人：执行前先用 content_campaign 查清标题与已发人数 delivered，向用户复述并取得确认。
    #[tool(meta = kind::destructive())]
    async fn content_recall_campaign(&self, Parameters(p): Parameters<CampaignParams>) -> ToolResult {
        Ok(Reply(CAMPAIGN_RECALL.at(path! {"appkey" => p.app, "campaignId" => p.campaign_id}).await?))
    }

    // ── 平台公告 ──

    /// 平台公告（面向全部管理员的控制台公告）列表或详情。
    #[tool(meta = kind::read())]
    async fn content_announcements(&self, Parameters(p): Parameters<AnnouncementsParams>) -> ToolResult {
        if let Some(id) = p.announcement_id.filter(|id| *id != 0) {
            return Ok(Reply(ANNOUNCEMENT.at(path! {"id" => id}).await?));
        }
        Ok(Reply(ANNOUNCEMENTS.call().await?))
    }

    /// 新建或修改平台公告（新建为草稿，用 content_announcement_status 发布）。需要超级管理员。
    #[tool(meta = kind::write())]
    async fn content_save_announcement(&self, Parameters(p): Parameters<SaveAnnouncementParams>) -> ToolResult {
        let payload = body! {
            "title" => p.title, "content" => p.content, "type" => or_none(&p.kind), "level" => or_none(&p.level),
            "pinned" => p.pinned, "expiresAt" => or_none(&p.expires_at), "metadata" => p.metadata,
        };
        if let Some(id) = p.announcement_id.filter(|id| *id != 0) {
            return Ok(Reply(ANNOUNCEMENT_UPDATE.at(path! {"id" => id}).body(payload).await?));
        }
        Ok(Reply(ANNOUNCEMENT_CREATE.call().body(payload).await?))
    }

    /// 发布、归档或删除平台公告。
    #[tool(meta = kind::destructive())]
    async fn content_announcement_status(&self, Parameters(p): Parameters<AnnouncementStatusParams>) -> ToolResult {
        let id = path! {"id" => p.announcement_id};
        let value = match p.action.as_str() {
            "publish" => ANNOUNCEMENT_PUBLISH.at(id).await?,
            "archive" => ANNOUNCEMENT_ARCHIVE.at(id).await?,
            _ => ANNOUNCEMENT_DELETE.at(id).await?,
        };
        Ok(Reply(value))
    }
}
