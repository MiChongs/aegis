//! 运行配置：全部来自环境变量，命令行参数可覆盖其中几项。

use std::time::Duration;

/// MCP 密钥明文的固定前缀。
pub const KEY_PREFIX: &str = "aegis_mcp_";

#[derive(Clone, Debug)]
pub struct Settings {
    /// Aegis 后端（或控制台，控制台会把 /api 与 /openapi.json 反代到后端）的根地址
    pub base_url: String,
    /// 默认使用的 MCP 密钥；HTTP 模式下客户端也可以在每次请求的 Authorization 头里自带
    pub api_key: String,
    pub timeout: Duration,
    /// 单次工具结果的最大字符数，超出截断并提示改用分页或过滤参数
    pub max_result_chars: usize,
    pub verify_tls: bool,
    pub events: EventSettings,
}

/// Events 扩展的运行参数。
#[derive(Clone, Debug)]
pub struct EventSettings {
    /// 推荐给轮询客户端的间隔
    pub poll_interval: Duration,
    /// 推送流向后端长轮询时单次等待的上限
    pub upstream_wait: Duration,
    /// 推送流心跳的默认值与允许范围
    pub heartbeat_default: Duration,
    pub heartbeat_min: Duration,
    pub heartbeat_max: Duration,
    /// Webhook 订阅的默认、最短与最长有效期
    pub webhook_ttl_default: Duration,
    pub webhook_ttl_min: Duration,
    pub webhook_ttl_max: Duration,
    /// 同时存在的 webhook 订阅上限（整个进程）
    pub webhook_max_subscriptions: usize,
    /// 允许投递到内网地址（仅限自建测试环境）
    pub webhook_allow_private: bool,
    /// 免握手校验的回调地址前缀（运维预先登记过的接收端）
    pub webhook_allowlist: Vec<String>,
}

impl Default for EventSettings {
    fn default() -> Self {
        Self {
            poll_interval: Duration::from_secs(15),
            upstream_wait: Duration::from_secs(25),
            heartbeat_default: Duration::from_secs(30),
            heartbeat_min: Duration::from_secs(5),
            heartbeat_max: Duration::from_secs(60),
            webhook_ttl_default: Duration::from_secs(3600),
            webhook_ttl_min: Duration::from_secs(60),
            webhook_ttl_max: Duration::from_secs(86_400),
            webhook_max_subscriptions: 1000,
            webhook_allow_private: false,
            webhook_allowlist: Vec::new(),
        }
    }
}

/// 配置错误：启动时直接报告给使用者。
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct ConfigError(pub String);

impl Settings {
    /// 从环境变量读取配置。
    pub fn from_env() -> Result<Self, ConfigError> {
        let base_url = env("AEGIS_BASE_URL").trim_end_matches('/').to_owned();
        let mut events = EventSettings::default();
        if let Some(value) = env_seconds("AEGIS_EVENTS_POLL_SECONDS")? {
            events.poll_interval = value;
        }
        if let Some(value) = env_seconds("AEGIS_EVENTS_WEBHOOK_TTL_MAX_SECONDS")? {
            events.webhook_ttl_max = value;
        }
        events.webhook_allow_private = env_flag("AEGIS_EVENTS_WEBHOOK_ALLOW_PRIVATE", false);
        events.webhook_allowlist = env("AEGIS_EVENTS_WEBHOOK_ALLOWLIST")
            .split(',')
            .map(str::trim)
            .filter(|item| !item.is_empty())
            .map(str::to_owned)
            .collect();
        Ok(Self {
            base_url,
            api_key: env("AEGIS_MCP_KEY"),
            timeout: env_seconds("AEGIS_TIMEOUT")?.unwrap_or(Duration::from_secs(30)),
            max_result_chars: env_number("AEGIS_MAX_RESULT_CHARS")?.map_or(60_000, |n| n as usize),
            verify_tls: env_flag("AEGIS_VERIFY_TLS", true),
            events,
        })
    }

    /// 只用地址与密钥构造（测试与嵌入使用），其余取默认值。
    pub fn new(base_url: impl Into<String>, api_key: impl Into<String>) -> Self {
        Self {
            base_url: base_url.into().trim_end_matches('/').to_owned(),
            api_key: api_key.into(),
            timeout: Duration::from_secs(30),
            max_result_chars: 60_000,
            verify_tls: true,
            events: EventSettings::default(),
        }
    }

    /// 校验地址与密钥格式。缺密钥不算错误：HTTP 模式下客户端可以在请求头里自带。
    pub fn validate(&self) -> Result<(), ConfigError> {
        if self.base_url.is_empty() {
            return Err(ConfigError(
                "缺少 AEGIS_BASE_URL：请设置为 Aegis 后端或控制台的根地址，例如 https://aegis.example.com".into(),
            ));
        }
        if !(self.base_url.starts_with("http://") || self.base_url.starts_with("https://")) {
            return Err(ConfigError(format!("AEGIS_BASE_URL 必须以 http:// 或 https:// 开头：{}", self.base_url)));
        }
        if !self.api_key.is_empty() && !self.api_key.starts_with(KEY_PREFIX) {
            return Err(ConfigError(format!("AEGIS_MCP_KEY 格式不对：MCP 密钥以 {KEY_PREFIX} 开头")));
        }
        Ok(())
    }
}

fn env(name: &str) -> String {
    std::env::var(name).unwrap_or_default().trim().to_owned()
}

fn env_flag(name: &str, default: bool) -> bool {
    match env(name).to_ascii_lowercase().as_str() {
        "" => default,
        "0" | "false" | "no" | "off" => false,
        _ => true,
    }
}

fn env_number(name: &str) -> Result<Option<f64>, ConfigError> {
    let raw = env(name);
    if raw.is_empty() {
        return Ok(None);
    }
    raw.parse::<f64>()
        .ok()
        .filter(|value| value.is_finite() && *value > 0.0)
        .map(Some)
        .ok_or_else(|| ConfigError(format!("{name} 必须是正数：{raw}")))
}

fn env_seconds(name: &str) -> Result<Option<Duration>, ConfigError> {
    Ok(env_number(name)?.map(Duration::from_secs_f64))
}
