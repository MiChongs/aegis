//! Aegis 管理端 MCP 服务。
//!
//! AI 助手凭 MCP 密钥以签发它的管理员身份查询与管理 Aegis；工具按领域分模块，
//! 另实现 Events 扩展（`io.modelcontextprotocol/events`）：待处理事项进入队列时产生事件，
//! 客户端以轮询、推送流或 webhook 订阅。

pub mod client;
pub mod config;
pub mod events;
pub mod modules;
pub mod route;
pub mod scope;
pub mod search;
pub mod server;
pub mod toolkit;

pub use config::Settings;
pub use scope::Runtime;
pub use server::{AegisServer, ServerOptions};
