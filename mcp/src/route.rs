//! 接口声明：每个工具调用的后端接口都先用 [`routes!`](crate::routes) 声明成一个 [`Route`]。
//!
//! 好处有两个：
//!   - 路径模板与后端 gin 路由同一种写法（`/api/admin/apps/:appkey/users/:userId`），
//!     测试拿全部声明（经 `inventory` 收集）去对后端的 routes.golden，写错一个字母就过不了测试；
//!   - 调用处只写参数，拼路径、带密钥、拆信封、把错误变成带提示的工具错误都在这里。

use std::future::{Future, IntoFuture};
use std::pin::Pin;
use std::time::Duration;

use serde::Serialize;
use serde_json::{Map, Value};

use crate::client::build_path;
use crate::scope::{current_key, runtime};
use crate::toolkit::ToolError;

/// 一条后端接口。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct Route {
    pub method: &'static str,
    pub template: &'static str,
}

inventory::collect!(Route);

/// 声明一组接口常量并登记到全局清单。
///
/// ```ignore
/// routes! {
///     USER_WALLET = GET "/api/admin/apps/:appkey/users/:userId/wallet";
///     ADJUST = POST "/api/admin/apps/:appkey/wallet/adjust";
/// }
/// ```
#[macro_export]
macro_rules! routes {
    ($($name:ident = $method:ident $template:literal;)+) => {
        $(
            pub(crate) const $name: $crate::route::Route =
                $crate::route::Route { method: stringify!($method), template: $template };
            ::inventory::submit! { $name }
        )+
    };
}

impl Route {
    /// 路径模板里的参数名。
    pub fn path_params(&self) -> Vec<&'static str> {
        self.template.split('/').filter_map(|segment| segment.strip_prefix(':')).collect()
    }

    /// 以给定路径参数准备一次调用。
    pub fn at(&self, path: Map<String, Value>) -> Call {
        Call { route: *self, path, query: None, body: None, timeout: None }
    }

    /// 没有路径参数的接口。
    pub fn call(&self) -> Call {
        self.at(Map::new())
    }

    /// 全部已声明的接口。
    pub fn all() -> impl Iterator<Item = &'static Route> {
        inventory::iter::<Route>.into_iter()
    }
}

/// 一次待发出的调用；`.await` 即发送。
#[must_use = "调用只有 .await 后才会发出"]
pub struct Call {
    route: Route,
    path: Map<String, Value>,
    query: Option<Map<String, Value>>,
    body: Option<Value>,
    timeout: Option<Duration>,
}

impl Call {
    pub fn query(mut self, query: Map<String, Value>) -> Self {
        self.query = Some(query);
        self
    }

    pub fn body(mut self, body: impl Serialize) -> Self {
        self.body = Some(serde_json::to_value(body).expect("请求体可以序列化"));
        self
    }

    /// 给耗时较长的接口单独放宽超时（不会低于 `AEGIS_TIMEOUT`）。
    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.timeout = Some(timeout);
        self
    }

    async fn send(mut self) -> Result<Value, ToolError> {
        let path = build_path(self.route.template, &mut self.path).map_err(ToolError::new)?;
        let key = current_key()?;
        let runtime = runtime();
        let (method, query, body) = (self.route.method, self.query.as_ref(), self.body.as_ref());
        let result = match self.timeout {
            Some(timeout) => runtime.client.request_within(method, &path, &key, query, body, timeout).await,
            None => runtime.client.request(method, &path, &key, query, body).await,
        };
        Ok(result?)
    }
}

impl Call {
    /// 以事件流接口发送（见 [`AegisClient::request_ndjson`](crate::client::AegisClient::request_ndjson)）。
    pub async fn ndjson(mut self, timeout: Duration) -> Result<Value, ToolError> {
        let path = build_path(self.route.template, &mut self.path).map_err(ToolError::new)?;
        let key = current_key()?;
        let runtime = runtime();
        Ok(runtime.client.request_ndjson(self.route.method, &path, &key, self.body.as_ref(), timeout).await?)
    }
}

impl IntoFuture for Call {
    type Output = Result<Value, ToolError>;
    type IntoFuture = Pin<Box<dyn Future<Output = Self::Output> + Send>>;

    fn into_future(self) -> Self::IntoFuture {
        Box::pin(self.send())
    }
}
