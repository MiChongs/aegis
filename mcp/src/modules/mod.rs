//! 领域模块登记表：每个模块一个文件，工具名前缀即命名空间（通用层不带前缀）。

use rmcp::handler::server::router::tool::ToolRouter;

use crate::server::AegisServer;

pub mod admins;
pub mod ads;
pub mod apps;
pub mod audit;
pub mod cardkey;
pub mod content;
pub mod core;
pub mod cosmetics;
pub mod coupons;
pub mod egress;
pub mod features;
pub mod functions;
pub mod grant;
pub mod identity;
pub mod invite;
pub mod leaderboard;
pub mod lottery;
pub mod music;
pub mod numbers;
pub mod organizations;
pub mod payment;
pub mod points;
pub mod register;
pub mod releases;
pub mod reports;
pub mod risk;
pub mod signin;
pub mod storage;
pub mod store;
pub mod tickets;
pub mod users;
pub mod vip;
pub mod wallet;

/// 一个领域模块。
pub struct ModuleInfo {
    /// 模块名（--modules 用）
    pub name: &'static str,
    /// 工具名前缀（不含下划线），通用层为空
    pub namespace: &'static str,
    /// 一句话说明
    pub summary: &'static str,
    /// 模块的工具路由
    pub router: fn() -> ToolRouter<AegisServer>,
}

/// 全部模块，按名字排序。
pub const MODULES: &[ModuleInfo] = &[
    ModuleInfo {
        name: "admins",
        namespace: "admins",
        summary: "管理员与权限：管理员账号与角色分配、自定义角色、授权策略与判定解释、临时权限、权限委托、管理员会话、在线统计。",
        router: AegisServer::admins_router,
    },
    ModuleInfo {
        name: "ads",
        namespace: "ads",
        summary: "广告：激励广告（配置与场景、观看 / 回调记录、补发、统计）、广告服务策略（条款版本、用户选择、开屏记录、统计、用户详情）",
        router: AegisServer::ads_router,
    },
    ModuleInfo {
        name: "apps",
        namespace: "apps",
        summary: "应用：列表、详情、新建与修改、启停与注册登录开关、登录策略、统计、工作台、治理视图。",
        router: AegisServer::apps_router,
    },
    ModuleInfo {
        name: "audit",
        namespace: "audit",
        summary: "审计：应用与用户维度的登录 / 会话审计、平台管理审计日志、应用崩溃报告与服务端崩溃日志。",
        router: AegisServer::audit_router,
    },
    ModuleInfo {
        name: "cardkey",
        namespace: "cardkey",
        summary: "卡密：批次生成 / 导入 / 补发 / 提卡 / 启停 / 删除、单卡调整与作废恢复、设备解绑、管理员代兑、核销记录、统计与目录。",
        router: AegisServer::cardkey_router,
    },
    ModuleInfo {
        name: "content",
        namespace: "content",
        summary: "内容与通知：应用公告、Banner、用户站内信（发送与清理）、站内信群发任务（全站或按人群、定时、取消、撤回）、平台公告、内容总览。",
        router: AegisServer::content_router,
    },
    ModuleInfo {
        name: "core",
        namespace: "",
        summary: "通用层：凭证自述、接口目录、参数说明、任意管理端接口调用。",
        router: AegisServer::core_router,
    },
    ModuleInfo {
        name: "cosmetics",
        namespace: "cosmetics",
        summary: "个性装扮：头像框、资料卡背景、昵称样式、勋章、号码铭牌、会员铭牌的目录、设置、设计稿草稿与发布、版本回退、素材库、用户的发放 / 收回 / 摘下、持有记录与统计。",
        router: AegisServer::cosmetics_router,
    },
    ModuleInfo {
        name: "coupons",
        namespace: "coupons",
        summary: "优惠券与优惠活动：目录、概览、券（模板）的增改与上下线、发券与收回、用户券、活动（限时折扣 / 满减 / 支付返券返积分）、订单优惠记录与试算。",
        router: AegisServer::coupons_router,
    },
    ModuleInfo {
        name: "egress",
        namespace: "egress",
        summary: "出海网关：总览与运行态、画布（读、按名字增改节点与连线、校验、导入导出、应用、版本回滚）、路由解释与 TCP / UDP 自测、",
        router: AegisServer::egress_router,
    },
    ModuleInfo {
        name: "features",
        namespace: "features",
        summary: "功能权益：用户的功能解锁（列表、授予、收回）。",
        router: AegisServer::features_router,
    },
    ModuleInfo {
        name: "functions",
        namespace: "functions",
        summary: "远程函数：能力目录、函数增改删、静态检查与试跑、版本发布激活与回滚、真实调用、调用审计与重放、运行统计与全景、触发器与触发任务、KV、调用密钥。",
        router: AegisServer::functions_router,
    },
    ModuleInfo {
        name: "grant",
        namespace: "grant",
        summary: "物品发放：目录、画布规则（新建、修改、启停、删除）、校验与预演、立即执行与取消、执行记录、发放记录与人工处理、总览。",
        router: AegisServer::grant_router,
    },
    ModuleInfo {
        name: "identity",
        namespace: "identity",
        summary: "用户主档（跨应用统一身份，仅超级管理员）：身份、应用映射与同步、标签、分群、黑白名单、合并、申诉、注销，以及用户设置的初始化与体检。",
        router: AegisServer::identity_router,
    },
    ModuleInfo {
        name: "invite",
        namespace: "invite",
        summary: "邀请：开关与配置、邀请码（个人码 / 活动码）管理、邀请关系与邀请人奖励的发放 / 取消、统计与目录。",
        router: AegisServer::invite_router,
    },
    ModuleInfo {
        name: "leaderboard",
        namespace: "leaderboard",
        summary: "排行榜：设置与目录、实时 / 往期榜单、移出名单、周期结算与快照、奖励重试、概览统计。",
        router: AegisServer::leaderboard_router,
    },
    ModuleInfo {
        name: "lottery",
        namespace: "lottery",
        summary: "抽奖：表单目录、活动与奖品（新建、修改、启停、删除）、策略模拟、计算引擎（精确分析、奖盘求解、大规模推演）、统计与出奖审计、抽奖记录与人工奖品发放、抽奖次数、至尊加成。",
        router: AegisServer::lottery_router,
    },
    ModuleInfo {
        name: "music",
        namespace: "music",
        summary: "音乐推荐：总览、听众与画像、推荐预览、作品与歌手排行、搜索分析、模型训练与发布、应用配置、干预规则、A/B 实验、清除听歌数据。",
        router: AegisServer::music_router,
    },
    ModuleInfo {
        name: "numbers",
        namespace: "numbers",
        summary: "用户号码：总览、目录、设置（只改给的字段）与概率试算、号码规则（会员档位的号码尾数档位）的增删改排与预览、",
        router: AegisServer::numbers_router,
    },
    ModuleInfo {
        name: "organizations",
        namespace: "organizations",
        summary: "组织：目录与汇总、组织增改删、状态 / 层级 / 转让 / 配额 / 规则、部门与汇报线、成员与权限解释、邀请、岗位、自定义角色与授予、审批流程与审批、应用绑定、协作组、操作日志。",
        router: AegisServer::organizations_router,
    },
    ModuleInfo {
        name: "payment",
        namespace: "payment",
        summary: "支付与交易：订单、退款、支付凭证、支付渠道配置、应用交易设置与交易概览。",
        router: AegisServer::payment_router,
    },
    ModuleInfo {
        name: "points",
        namespace: "points",
        summary: "积分与经验：用户积分 / 经验概况与流水、调整积分、调整经验（可扣减）、批量调整、冲正、应用积分统计。",
        router: AegisServer::points_router,
    },
    ModuleInfo {
        name: "register",
        namespace: "register",
        summary: "注册准入（IP 与设备）：策略与按规则编辑、模拟、IP 查询与设备查询（含两边关联）、解除限制、惩罚期、地址与设备名单、拦截记录、注册台账。",
        router: AegisServer::register_router,
    },
    ModuleInfo {
        name: "releases",
        namespace: "releases",
        summary: "发布中心：版本发布（灰度、定向、暂停 / 恢复 / 撤回、更新说明预览、命中模拟）、发布渠道与成员、旧版本记录。",
        router: AegisServer::releases_router,
    },
    ModuleInfo {
        name: "reports",
        namespace: "reports",
        summary: "报表中心：总览、注册、活跃、留存、登录、渠道、设备、地域、付费、通知触达、参与度、漏斗、风险等运营报表。",
        router: AegisServer::reports_router,
    },
    ModuleInfo {
        name: "risk",
        namespace: "risk",
        summary: "风控与防火墙：风控平台（场景、发布与灰度、特征、规则、模型、名单、行为序列、决策留痕、案件复核、处置、关系图与画像、地理风控），以及 IP 封禁与防火墙（事件、设置、自定义规则、WAF 例外、规则目录、测试台）。",
        router: AegisServer::risk_router,
    },
    ModuleInfo {
        name: "signin",
        namespace: "signin",
        summary: "签到：签到统计与明细、签到奖励策略（查看 / 修改 / 试算 / 重置 / 模板）、自动签到开放策略。",
        router: AegisServer::signin_router,
    },
    ModuleInfo {
        name: "storage",
        namespace: "storage",
        summary: "存储中心：提供商目录、存储配置与检测、存储池、桶 CORS、迁移、CDN 与防盗链、上传与图片规则、文件与回收站、用量、运行事件、Cloudflare R2 接入。",
        router: AegisServer::storage_router,
    },
    ModuleInfo {
        name: "store",
        namespace: "store",
        summary: "积分商城：开关、权益目录、商品增删改与上下架排序、兑换记录与人工发放 / 取消、统计、赠好友的赠送记录、审核队列、撤销追回与赠送风控（docs/points-store-gift.md）。",
        router: AegisServer::store_router,
    },
    ModuleInfo {
        name: "tickets",
        namespace: "tickets",
        summary: "工单与反馈：检索、详情、建单、回复与内部备注、状态流转、指派、关注、批量处理、统计，以及分类 / 处理组 / SLA / 快捷回复配置。",
        router: AegisServer::tickets_router,
    },
    ModuleInfo {
        name: "users",
        namespace: "users",
        summary: "应用用户：检索与详情、资料与启停、删除、密码与头像、会话、封禁、OAuth2 授权、登录绑定、安全要素、账号注销、登录设备数、用户云存储。",
        router: AegisServer::users_router,
    },
    ModuleInfo {
        name: "vip",
        namespace: "vip",
        summary: "会员：套餐、会员档位、功能标识目录、发放与预览、收回、权益判定、会员流水、试用领取、折算策略与折算记录。",
        router: AegisServer::vip_router,
    },
    ModuleInfo {
        name: "wallet",
        namespace: "wallet",
        summary: "钱包：用户余额与流水、应用级资金流水与统计、管理员调整余额、把流水凭证寄到邮箱。",
        router: AegisServer::wallet_router,
    },
];
