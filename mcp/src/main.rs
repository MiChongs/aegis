//! 命令行入口：`aegis-mcp`（默认 stdio；`--transport http` 起 Streamable HTTP 服务）。

use std::process::ExitCode;
use std::sync::Arc;

use aegis_mcp::{AegisServer, Runtime, ServerOptions, Settings};
use clap::{Parser, ValueEnum};
use rmcp::ServiceExt;
use rmcp::transport::streamable_http_server::session::local::LocalSessionManager;
use rmcp::transport::streamable_http_server::{StreamableHttpServerConfig, StreamableHttpService};
use tokio_util::sync::CancellationToken;
use tracing_subscriber::EnvFilter;

#[derive(Debug, Clone, Copy, PartialEq, Eq, ValueEnum)]
enum Transport {
    /// 由 MCP 客户端拉起，经标准输入输出通信（默认）
    Stdio,
    /// 作为独立的 Streamable HTTP 服务运行
    Http,
}

/// Aegis 管理端 MCP 服务
#[derive(Debug, Parser)]
#[command(name = "aegis-mcp", version, about = "Aegis 管理端 MCP 服务")]
struct Cli {
    /// 传输方式
    #[arg(long, value_enum, default_value_t = Transport::Stdio)]
    transport: Transport,
    /// HTTP 模式监听地址
    #[arg(long, default_value = "127.0.0.1")]
    host: String,
    /// HTTP 模式端口
    #[arg(long, default_value_t = 8765)]
    port: u16,
    /// HTTP 模式的 MCP 路径
    #[arg(long, default_value = "/mcp")]
    path: String,
    /// HTTP 模式允许的 Host 请求头（逗号分隔，可带端口）；默认只认本机名与监听地址
    #[arg(long, value_delimiter = ',')]
    allowed_hosts: Vec<String>,
    /// 覆盖 AEGIS_BASE_URL
    #[arg(long)]
    base_url: Option<String>,
    /// 只暴露只读工具（与密钥本身是否只读无关，双保险）
    #[arg(long)]
    read_only: bool,
    /// 只挂载这些模块，逗号分隔（通用层恒挂载），如 users,vip,lottery
    #[arg(long, value_delimiter = ',')]
    modules: Vec<String>,
    /// 不挂载这些模块，逗号分隔
    #[arg(long, value_delimiter = ',')]
    exclude_modules: Vec<String>,
    /// 只下发 search_tools / run_tool 与通用层，其余工具按需检索（客户端工具数量受限时用）
    #[arg(long)]
    tool_search: bool,
    /// 列出可用模块后退出
    #[arg(long)]
    list_modules: bool,
}

#[tokio::main]
async fn main() -> ExitCode {
    let cli = Cli::parse();
    if cli.list_modules {
        for (name, summary) in aegis_mcp::server::module_summaries() {
            println!("{name:12} {summary}");
        }
        return ExitCode::SUCCESS;
    }
    // 日志一律写标准错误：stdio 模式下标准输出是协议通道
    tracing_subscriber::fmt()
        .with_env_filter(EnvFilter::try_from_env("AEGIS_MCP_LOG").unwrap_or_else(|_| EnvFilter::new("warn")))
        .with_writer(std::io::stderr)
        .with_ansi(false)
        .init();
    match run(cli).await {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            eprintln!("{error:#}");
            ExitCode::FAILURE
        }
    }
}

async fn run(cli: Cli) -> anyhow::Result<()> {
    let mut settings = Settings::from_env()?;
    if let Some(base_url) = &cli.base_url {
        settings.base_url = base_url.trim().trim_end_matches('/').to_owned();
    }
    settings.validate()?;
    let stdio = cli.transport == Transport::Stdio;
    if stdio && settings.api_key.is_empty() {
        // 缺密钥不拒绝启动：否则客户端里只看到一个「连接失败」，看不到原因
        eprintln!("提示：未设置 AEGIS_MCP_KEY，工具调用会失败；请在 Aegis 控制台「个人资料 → MCP 密钥」签发后填入。");
    }
    let has_default_key = !settings.api_key.is_empty();
    let options = ServerOptions {
        read_only: cli.read_only,
        include_modules: cli.modules.clone(),
        exclude_modules: cli.exclude_modules.clone(),
        tool_search: cli.tool_search,
    };
    let server = AegisServer::build(Runtime::new(settings), &options)?;

    if stdio {
        let running = server.serve(rmcp::transport::stdio()).await?;
        running.waiting().await?;
        return Ok(());
    }

    let loopback = matches!(cli.host.as_str(), "127.0.0.1" | "localhost" | "::1");
    if !loopback && has_default_key {
        eprintln!("警告：HTTP 模式对外监听且设置了 AEGIS_MCP_KEY，未带请求头的客户端都会以这把密钥的身份操作。");
    }
    let mut allowed_hosts = cli.allowed_hosts.clone();
    if allowed_hosts.is_empty() {
        allowed_hosts = vec!["localhost".into(), "127.0.0.1".into(), "::1".into(), cli.host.clone()];
    }
    let shutdown = CancellationToken::new();
    let config = StreamableHttpServerConfig::default()
        // 每个请求独立处理：推送流（events/stream）的通知随该请求的 SSE 响应返回，断开即取消
        .with_legacy_session_mode(false)
        .with_allowed_hosts(allowed_hosts)
        .with_cancellation_token(shutdown.child_token());
    let factory = {
        let server = server.clone();
        move || Ok(server.clone())
    };
    let service: StreamableHttpService<AegisServer, LocalSessionManager> =
        StreamableHttpService::new(factory, Arc::new(LocalSessionManager::default()), config);
    let router = axum::Router::new().route_service(&cli.path, service);
    let listener = tokio::net::TcpListener::bind((cli.host.as_str(), cli.port)).await?;
    eprintln!("aegis-mcp 正在监听 http://{}:{}{}", cli.host, cli.port, cli.path);
    axum::serve(listener, router)
        .with_graceful_shutdown(async move {
            let _ = tokio::signal::ctrl_c().await;
            shutdown.cancel();
        })
        .await?;
    Ok(())
}
