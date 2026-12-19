//! 功能权益：用户的功能解锁（列表、授予、收回）。
//!
//! 功能时长（feature-time）与权益凭证（feature-ticket）目前只有用户端接口，没有管理端接口；
//! 功能时长的发放在激励广告场景（ads_rewarded_save_scene）与抽奖奖品里配置，功能标识目录见 vip_features。
//! 权限：读需要 app:read，授予 / 收回需要 app:write。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Reply, ToolResult, UserId, kind};
use crate::{body, path, routes};

routes! {
    UNLOCKS = GET "/api/admin/apps/:appkey/users/:userId/feature-unlocks";
    UNLOCK_GRANT = POST "/api/admin/apps/:appkey/users/:userId/feature-unlocks";
    UNLOCK_REVOKE = POST "/api/admin/apps/:appkey/users/:userId/feature-unlocks/:unlockId/revoke";
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnlocksParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GrantUnlockParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 功能标识（须已在会员功能目录登记，见 vip_features）
    #[schemars(length(min = 1))]
    pub tag: String,
    /// 解锁天数，0 为永久
    #[serde(default)]
    #[schemars(range(min = 0, max = 3650))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeUnlockParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 功能解锁记录 ID（features_unlocks 结果里的 id）
    #[schemars(range(min = 1))]
    pub unlock_id: i64,
    /// 收回原因
    #[serde(default)]
    pub reason: String,
}

#[tool_router(router = features_router, vis = "pub(crate)")]
impl AegisServer {
    /// 一个用户的功能解锁：全部记录（来源、天数、到期、是否已收回）与当前生效的功能。
    #[tool(meta = kind::read())]
    async fn features_unlocks(&self, Parameters(p): Parameters<UnlocksParams>) -> ToolResult {
        Ok(Reply(UNLOCKS.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 给用户授予一项功能解锁（来源记为管理员授予），立即生效。
    ///
    /// 已是永久会员或已永久拥有该功能时可能被视为已拥有。发错了可用 features_revoke_unlock 收回。永久解锁（days=0）执行前先向用户确认。
    #[tool(meta = kind::write())]
    async fn features_grant_unlock(&self, Parameters(p): Parameters<GrantUnlockParams>) -> ToolResult {
        Ok(Reply(
            UNLOCK_GRANT
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"tag" => p.tag, "days" => p.days})
                .await?,
        ))
    }

    /// 收回用户的一条功能解锁，立即失效（不可撤销，需要的话只能重新授予）。执行前先向用户确认功能与记录 ID。
    #[tool(meta = kind::destructive())]
    async fn features_revoke_unlock(&self, Parameters(p): Parameters<RevokeUnlockParams>) -> ToolResult {
        Ok(Reply(
            UNLOCK_REVOKE
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "unlockId" => p.unlock_id})
                .body(body! {"reason" => p.reason})
                .await?,
        ))
    }
}
