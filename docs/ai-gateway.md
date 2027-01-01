# AI 中转网关

应用的**终端用户**凭自己的 API 密钥（或登录会话的访问令牌）调用 OpenAI / Anthropic 兼容接口，
网关把请求转给应用在「AI 服务」里配好的上游通道，按模型价格 × 本人倍率（会员档位、等级、时段），
从免费额度、会员额度、额度包、永久额度、余额里依次扣费。**调用失败不扣费。**

> 2026-11-26 起 **AI 额度是独立资产，与积分不互通**：积分不再是扣费来源，也不能换成额度。
> 时段价格、会员档位优惠、额度包商店、限期额度批次与新人礼见 [ai-billing.md](ai-billing.md)；
> 本文里关于积分来源的段落只描述存量记录的结算与退款。

| | `/api/apps/{appkey}/ai/v1` | `/api/ai/v1`（本文） |
|---|---|---|
| 调用方 | 接入方**服务端** | 应用的**终端用户**（App 内或任意 OpenAI 客户端） |
| 凭据 | 应用的函数调用密钥 | 用户的 `sk-ag-` 密钥 / 访问令牌 |
| 谁付钱 | 应用 | 用户自己的额度、积分、余额 |
| 接口 | chat、messages、responses、conversations | chat、messages、responses、conversations、embeddings、images、audio、rerank |

代码位置：领域规则 `internal/domain/aigateway`（计价、倍率、分摊、零头、估算、用量解析，全是纯函数），
事务 `internal/repository/postgres/ai_gateway_billing_repository.go`，编排 `internal/service/ai_gateway_relay.go`，
调用面 `internal/transport/http/ai_relay_handlers.go`，迁移 `000113_ai_gateway`。

## AI 服务通道限额

应用与平台的「AI 服务 → 通道配置」共用供应商目录。每条通道的高级选项提供 `rpm`（最近 60 秒请求数，最多 1000000）与
`maxConcurrent`（同时处理的请求数，最多 10000），留空或 0 表示不限。通道卡片显示已保存的上限。
共享通道的所有应用共用名额。用户中转、应用网关、智能体、远程函数、已保存通道的连通性测试都按每次上游尝试计数。
流式对话占用到结束，图像等后台任务占用到上游返回。达到上限时按通道顺序继续选择，指定通道或全部受限时返回 429（40519），放回用户暂扣。

迁移 `000220_ai_provider_limits` 增加通道调用记录。PostgreSQL 在通道行上串行检查和登记，发出请求前结束事务。
并发名额每 30 秒续期，调用结束立即释放，异常退出后两分钟到期。后续请求清理超过统计窗口且已结束的记录。

## 接入

```python
from openai import OpenAI
client = OpenAI(base_url="https://aegis.example.com/api/ai/v1", api_key="sk-ag-…")
client.chat.completions.create(model="gpt-4o", messages=[{"role": "user", "content": "你好"}])
```

- 凭据放在 `Authorization: Bearer`（OpenAI SDK）、`x-api-key`（Anthropic SDK）或 `api-key`（Azure 客户端）。
  `sk-ag-` 前缀加 43 位 base62 的是用户密钥，其余按访问令牌处理（应用设置 `allowSessionToken` 关闭时拒绝）。
- 密钥由用户在 App 里自己领（`POST /api/v1/apps/{appKey}/ai/keys`，Kotlin SDK `client.ai.createKey()`），
  明文只返回一次；库里只有 sha256。可设可用模型白名单、累计消费上限、到期时间。
- 每个响应带 `X-Aegis-Request-No`，对得上用户的调用记录（`/ai/requests/{requestNo}`）与扣费流水。
- 密钥路径不经过会话校验，所以鉴权时另外核对：应用 `status`、平台治理 `blockApi`、账号封禁（`enforceAccountBan`）。

### 接口与计量

| 接口 | 模型种类 | 计量（以上游报回为准） |
|---|---|---|
| `GET /models` | — | 列出开放的、密钥白名单允许的模型 |
| `POST /chat/completions` | chat | `usage.prompt_tokens / completion_tokens`；流式自动带 `include_usage` |
| `POST /responses`、WebSocket `GET /responses` | chat | `usage.input_tokens`、`usage.output_tokens` 及缓存明细 |
| `POST /responses/compact` | chat | 按上游返回的压缩用量结算 |
| `POST /responses/input_tokens` | chat | 估算输入数量，免费 |
| `POST /messages` | chat | 同上（Anthropic 形状进出，内部走同一条对话链路） |
| `POST /embeddings` | embedding | `usage.prompt_tokens` |
| `POST /images/generations`、`/images/edits` | image | **实际返回的张数**（要 3 张给 2 张收 2 张）；gpt-image 系列另报的 token 一并计入 |
| `POST /audio/speech` | speech | 输入文本的字符数 |
| `POST /audio/transcriptions`、`/translations` | transcription | `usage.seconds` / `usage` token / `duration` / 字幕最后一个时间戳 |
| `POST /rerank` | rerank | `usage.total_tokens` / Cohere `meta.billed_units` |

对话走 `AIProviderService` 的统一链路（OpenAI / Anthropic / Gemini 三种协议的通道都能接，可链路回退），
上游分别用官方 SDK `openai-go`、`anthropic-sdk-go`、`google.golang.org/genai` 调用；
其余接口经 **OpenAI 兼容协议的通道原样转发**（含 Azure），同样走 `openai-go` 的请求管线（地址、鉴权、
Azure 部署路径与 api-version、附加请求头、错误收敛与对话一致），只替换模型名，请求体与响应体都是原样字节，
响应里的 `model` 换回对外名。图像编辑与转写收 multipart，按原样重组（文件保留原 Content-Type）。

转写的客户端要 `response_format=text` 时，网关向上游要 `json`（带用量），再把 `text` 作为纯文本交回 ——
text 格式不带任何用量，原样转发就只能估算。上游什么用量都没报时，按上传文件大小以 32 kbps 估算时长并标记「估算」。

## OpenAI Responses 和 Conversations

用户中转和应用网关均提供下列路径。通道需要原生支持对应功能。OpenAI 兼容通道沿用现有根地址、密钥和附加请求头，
Azure 使用 `/openai/v1/` 与 `api-key`，模型字段传部署名。创建响应时可以传入多模态输入、工具定义、原生
`web_search`、推理参数、结构化输出、提示缓存参数和 `include`。网关保留输出条目、引用、工具事件、序号与用量，
将返回的模型名称还原为用户选择的对外名称。通道的 RPM 和并发限制适用于每次上游调用。

```python
answer = client.responses.create(
    model="gpt-4o", input="查找今天的科技新闻并附上来源", tools=[{"type": "web_search"}]
)
for event in client.responses.create(
    model="gpt-4o", previous_response_id=answer.id, input="列出其中的关键日期", stream=True
):
    if event.type == "response.output_text.delta":
        print(event.delta, end="")
```

| 操作 | 请求 |
|---|---|
| 创建、流式输出、后台生成 | `POST /responses`，使用 `stream` 和 `background` |
| 查询与续传 | `GET /responses/{id}`，续传时使用 `stream=true&starting_after=序号` |
| 按页查询输入 | `GET /responses/{id}/input_items` |
| 取消后台生成、删除已保存响应 | `POST /responses/{id}/cancel`、`DELETE /responses/{id}` |
| 输入计数、上下文压缩 | `POST /responses/input_tokens`、`POST /responses/compact` |
| 创建会话、查询、修改、删除 | `POST /conversations`，`GET`、`POST`、`DELETE /conversations/{id}` |
| 列出、追加、查询、删除会话条目 | `GET`、`POST /conversations/{id}/items`，`GET`、`DELETE /conversations/{id}/items/{item_id}` |

沿用 [OpenAI 会话状态](https://developers.openai.com/api/docs/guides/conversation-state/) 的两种方式。
同一请求从 `previous_response_id` 和 `conversation` 中选择一种。创建会话时可额外提供 `model` 指定通道，
网关在转发前移除该字段。用户中转默认从密钥可用的对话模型中选择支持 OpenAI 协议的通道。
共享通道的上游凭据相同，单凭资源编号无法区分调用方。迁移 `000223_ai_responses` 增加归属索引，按应用、用户和凭据
核对响应、输出条目引用和会话，后续访问固定原通道。该表保存编号、路由、上下文用量和结算进度，正文按上游存储策略保管。
响应索引保留 30 天，会话索引随访问续期。使用 `store=false` 时，普通同步响应仅在当前请求内交付。

[后台任务](https://developers.openai.com/api/docs/guides/background) 处于 `queued` 或 `in_progress` 时保留暂扣。
查询、取消、续传与后台轮询共用同一笔调用，结算事务按原调用编号加锁。后台任务等待上限为 24 小时。
输入总量中扣除缓存读取和写入数量后按普通输入计价，缓存分别按模型读写价格计价，缺省采用输入价。
推理用量已包含在输出中。流式请求收到终态后完成结算，提前结束时报告错误，客户端主动断开沿用中转的中断保护。
查询记录、管理会话和条目不会创建新的扣费记录。

[WebSocket 模式](https://developers.openai.com/api/docs/guides/websocket-mode) 连接到 `GET /responses`，
每轮发送 `response.create`。同名 `stream_id` 依次执行，不同流最多并行 16 个，一条连接支持 32 个命名流及默认流，
连接时长最多一小时。每轮重新鉴权并核对限额。网关在同一条通道复用上游连接，可以引用该连接各流最近的响应，
包括 `store=false` 下仍在上游连接缓存中的响应。客户端可以发送 `response.cancel` 终止指定流的当前调用。

## 联网搜索与网页引用

用户中转 `POST /api/ai/v1/chat/completions` 和应用网关 `POST /api/apps/:appkey/ai/v1/chat/completions`
共用搜索参数与引用转换。选择支持搜索的 OpenAI 兼容通道和模型，发送以下请求。示例中的 `search` 是应用登记的模型名。

```json
{
  "model": "search",
  "web_search_options": {},
  "messages": [
    {"role": "user", "content": "今天的人民币对美元中间价是多少？附上来源"}
  ]
}
```

- `web_search_options` 是 JSON 对象。空对象请求使用上游默认搜索选项，非空对象保留
  `search_context_size`、`user_location` 和供应商扩展字段。其他类型的非空值在暂扣前返回 HTTP 400。
- 也可在 `tools` 中声明 `{"type":"web_search"}`。网关将首个搜索工具中除 `type` 以外的字段作为搜索选项，
  函数工具按原顺序转发。显式提供的顶层搜索对象优先，包括 `{}`。选项应符合上游 Chat Completions 的格式。
  搜索选项省略或为 `null`，且未声明搜索工具时，上游请求沿用普通对话参数。
- 是否执行搜索和提供引用由上游决定。使用 OpenAI 兼容协议接入的 GPT 和 Gemini 都按此规则转发。
  Anthropic Messages 和 Gemini 原生协议通道忽略搜索选项。
- 普通响应从 `choices[0].message.annotations` 读取引用。设置 `"stream": true` 时按顺序收集
  `choices[0].delta.annotations`，包括单独携带引用的增量。每条 `url_citation` 的网址、标题、
  `start_index`、`end_index` 及扩展字段都由上游提供。客户端应以原始正文定位，并将引用显示为可点击的链接。
- 用户中转按对话模型的 `requestPrice`、输入、缓存和输出价格结算。若搜索有单独的按次成本，可登记专用模型，
  在该模型设置每次价格。每次价格对该模型的每次成功调用生效，与引用数量无关。应用网关仍由应用承担费用。
  追踪的 `webSearchRequested` 表示调用方请求了搜索，`annotationCount` 记录上游返回的引用条数。
  这两个字段只保存状态与计数。

### 协议转换

入站转换分别处理搜索选项和函数声明。搜索字段使用 `openai-go` 的
`param.Override[openai.ChatCompletionNewParamsWebSearchOptions]` 保留空对象和自定义字段。
SDK 的结构体零值会省略空对象，连续调用 `SetExtraFields` 又会覆盖思考设置。
完整消息中的引用通过 `Message.JSON.Annotations` 获取，流式引用与兼容通道的思考内容通过
`JSON.ExtraFields` 获取。当前 SDK 对未声明的扩展字段也会返回 `Valid() == false`，需从
`Raw()` 取值并按引用数组或思考字符串解码。引用本身不参与正文长度和首字耗时统计。

## 思考

对话接口收三种写法的思考设置，归一后按通道的协议翻译给上游；都不写时什么都不带，交给上游默认。

| 写法 | 例子 |
|---|---|
| OpenAI | `"reasoning_effort": "high"`（`none` / `minimal` / `low` / `medium` / `high` / `xhigh` / `max`） |
| OpenRouter | `"reasoning": {"effort": "low"}`、`{"max_tokens": 4000}`、`{"enabled": false}` |
| Anthropic 风格 | `"thinking": {"type": "enabled", "budget_tokens": 8000}`、`{"type": "disabled"}` |
| `/messages` | `thinking` 同上，另收新版的 `output_config.effort` |

| 上游 | 翻译 |
|---|---|
| OpenAI / Azure | `reasoning_effort`；输出上限改用 `max_completion_tokens`（推理模型不认 `max_tokens`） |
| Groq / xAI / Ollama / 聚合站 / 自定义 | `reasoning_effort` |
| OpenRouter | `reasoning` 对象 |
| DeepSeek、智谱 GLM | `thinking.type` 开关 |
| 豆包 | `thinking.type` 开关，另带 `reasoning_effort`（压进 minimal–high） |
| 通义千问、硅基流动 | `enable_thinking` 与 `thinking_budget` |
| Kimi | 由型号决定，不带参数 |
| Anthropic | `thinking.budget_tokens`：强度折算 minimal 1024 / low 2048 / medium 8192 / high 16384 / xhigh 32768 / max 63999；预算必须小于 `max_tokens`，请求带了上限（含余额不足时压低的上限）就在上限里给正文留 1024，留不出最低预算就不开；开着思考时去掉 `temperature`（`top_p` 只留 ≥ 0.95 的）；`tool_choice` 为 any 时不开 |
| Gemini 2.x | `thinkingBudget`（关闭给 0，Pro 最低 128），`includeThoughts` |
| Gemini 3 | `thinkingLevel`（关闭取最低一档，Pro 为 LOW），`includeThoughts` |

思考内容回给客户端：OpenAI 形状放在 `reasoning_content`（流式在 delta 里），Anthropic 形状是 `thinking` 块（非流式带 `signature`）。
思考 token 由上游计入输出 token，按输出单价计费；没带 `max_tokens` 时暂扣把思考预算加进输出估算。

**工具循环里的签名**。开着思考的工具循环，Anthropic 要求发起调用那一轮的 thinking 块连同 `signature` 原样带回，
Gemini 3 要求每个函数调用的 `thoughtSignature` 带回，DeepSeek、Kimi 等要求带回那一轮的 `reasoning_content`。
OpenAI 兼容的客户端没有地方放前两种签名，所以网关按工具调用编号在内存里记两小时（`service/ai_llm_reasoning.go`），
续轮里同一编号的调用缺签名就补回去；`reasoning_content` 由客户端回传（Koog、OpenAI 兼容客户端大多会带），
网关只转给认这个字段的上游（官方 OpenAI、Azure、Groq、xAI 不转）。多实例下续轮落到另一台时查不到签名：
Anthropic 这一轮不开思考，Gemini 3 用官方允许的 `skip_thought_signature_validator` 占位，调用照样成功。
Gemini 不给调用编号时合成的编号带随机段，不会在对话之间撞上。

## 模型能力

对话模型的 `capabilities`（迁移 `000127`，JSONB）：`vision`、`tools`、`reasoning`、`reasoningEfforts`
（可选强度，空表示 low / medium / high，含 `none` 表示能关闭思考）、`contextLength`。只是声明，网关不据此拒绝请求；
`GET /ai/models` 的对话模型带上它，`GET /api/ai/v1/models` 的列表项另带 `capabilities` 与 `context_length`、`max_output_tokens`。
存量模型默认只开工具；改模型时不传 `capabilities` 沿用原值。

## 模型目录

公开的模型元数据，用来填模型的能力、名称说明与价格（`internal/domain/modelcatalog` 纯函数，
`service/ai_model_catalog.go` 拉取与同步，迁移 `000128`）。

| 来源 | 地址 | 用途 |
|---|---|---|
| models.dev | `https://models.dev/api.json` | 主来源：能力、`reasoning_options`（可选强度 / 开关 / 预算）、上下文与输出上限、美元单价 |
| OpenRouter | `https://openrouter.ai/api/v1/models` | 建 `openrouter/…` 条目；按厂商前缀给原厂条目补缺 |
| LiteLLM | `model_prices_and_context_window.json` | 只收主流供应商（OpenAI、Anthropic、Gemini、DeepSeek、Mistral、xAI、Groq、通义、Kimi、智谱、OpenRouter、Cohere、豆包），补缺或新建 |

- 合并：models.dev 有值就不看后面的；能力布尔值以 models.dev 为准，其余来源只补空字段。价格统一成「美元 / 百万 token」，保留 6 位小数。
- 思考选项折算成强度：`effort` 照抄；`toggle` 记为 `none / high`；`budget_tokens` 记为 `low / medium / high`，预算下限为 0（或 Anthropic 一系）时加 `none`，预算够大时加 `xhigh`。
- 全平台一份快照（单行表 `ai_model_catalog`），各实例读它建内存索引，`fetched_at` 前进才重读（至多 5 分钟一查）。
  后台每小时检查一次，快照超过一天就刷新；多实例抢租约 `refreshing_until`，只有一台去拉。models.dev 拉不到时整次失败、旧快照不动；
  其余来源失败只记在来源状态里。手动刷新两分钟内只做一次。出网走 egress。
- 匹配（`Index.Match`）：逐字相同 → 去掉日期 / `-latest` / `:free` / 厂商前缀、`.` `_` 统一成 `-` 后相同 → 前缀包含（「相近」，同步时默认跳过）。
  通道的供应商是第一提示（`CatalogProvidersFor`），其次按模型名前缀认原厂（gpt→OpenAI、claude→Anthropic、qwen→通义 …），
  原厂条目即使要去后缀才对上也胜过转售商那里逐字相同的一条。

管理端 `…/ai-gateway/model-catalog`（概况）、`/refresh`、`/search?q=&provider=&kind=`、`/match?model=&configId=`，
以及 `POST …/ai-gateway/models/sync`：`fields` 取 `capabilities`（能力、上下文、最大输出、对上的条目）/ `info`（显示名、说明，
默认只填空的，`overwrite` 覆盖）/ `prices`（美元单价 × `priceRate` 点，全为 0 时标记免费）；`preview` 只算变化不写；
`keys` 给某个模型手动指定条目；`allowFuzzy` 允许按「相近」同步。目录的最大输出写进 `capabilities.maxOutput`（声明），
**不**写 `maxOutputTokens`：后者是网关的输出上限，没带 `max_tokens` 的请求按它暂扣，设成 128K 会让每次调用都暂扣一大笔。

勾选价格时，后台同时预览并导入目录中明确提供的缓存读取和写入单价。models.dev 按百万 token 报价，
OpenRouter 和 LiteLLM 的每 token 报价先换算到百万 token。缺少某项报价时保留模型原有设置。
目录里的零报价和手动填写的 `0` 都表示该项免费。更新模型时省略缓存价格字段保留原值，显式发送 `null` 恢复沿用输入价。

设置 `catalogAutoSync`：每次刷新出新快照后，把这个应用的对话模型按目录更新能力与名称说明（只跟精确与去后缀的匹配，不动价格）。

App 端 `GET /api/v1/apps/{appKey}/ai/catalog/lookup?models=a,b&providers=openai`（免登录，一次 200 个，Kotlin `client.ai.catalogLookup`）：
用户自己接的供应商拉完模型列表后，用它补全能力；只回能力与上限，不回价格，「相近」不算查到。

## 长调用：异步任务与保活

生图、改图、转写常要一两分钟，而网关前面的反向代理都有读超时（常见 60–100 秒）。同步调用挂过这个时间，
客户端拿到的是代理的 502 / 504 页面（不是 JSON），网关这边看到的是客户端断开 —— 调用不扣费，但用户什么也没拿到。
两种出路：

**异步任务（推荐，Aegis SDK 默认用它）**。原样转发的接口（图像、嵌入、语音、转写、重排）都支持：

```http
POST /api/ai/v1/images/generations
Prefer: respond-async            # 或 ?async=true

202 Accepted
Location: /api/ai/v1/jobs/AIG…
{"id":"AIG…","object":"aegis.job","endpoint":"images.generations","status":"in_progress","created_at":…,"elapsed_ms":0,"poll_after_ms":2000}
```

- 鉴权、组装请求体、暂扣在提交时同步做：余额不足、模型不存在等错误照常立刻返回（4xx），不会变成一个失败的任务。
- `GET /jobs/{id}?wait=20`：长轮询，任务还在进行中就最多挂 `wait` 秒（上限 25）。状态 `in_progress` / `completed` /
  `failed` / `canceled`。完成时 JSON 结果原样内嵌在 `result`（与同步调用的响应体逐字节相同）；
  二进制结果（语音合成）给 `result_url`，即 `GET /jobs/{id}/content`。失败时 `error` 是与同步调用一致的错误
  `{message, type, code, aegis_code, status}`。
- `DELETE /jobs/{id}`：取消进行中的任务（经 NATS `aegis.aigateway.cancel` 找到跑它的实例），整笔放回、不扣费。
- 任务编号就是调用编号，计费、追踪、实时推送都与同步调用相同。凭据可以是同一用户的任意密钥或登录令牌。
- 结果在结束后保留 1 小时；进行中超过 15 分钟没有结论（实例被杀）的由后台判为 `failed`（`job_interrupted`），
  对应的暂扣按过期放回。进程退出时等进行中的任务最多 20 秒，之后取消（不扣费）。
- 表 `ai_gateway_jobs`（迁移 `000123`），服务端 `service/ai_gateway_jobs.go`。

**同步保活（兼容不改调用方式的 OpenAI SDK）**。图像、嵌入、JSON 格式的转写、重排与非流式对话：
调用超过 20 秒还没结果时，先回 `200` 与响应头（`X-Aegis-Keepalive: whitespace`），之后每 15 秒写一个空格，
代理看到持续有字节就不会断开；结果到了再写 JSON（JSON 允许前导空白，各家 SDK 都能解析）。
代价是保活开始后出错也只能是 `200` + 错误信封。请求头 `X-Aegis-Keepalive: off` 关掉。

## 流式

`"stream": true` 的 `/chat/completions` 与 `/messages`。网关前面隔着几层反向代理（CDN 的 nginx 默认 60 秒、
Cloudflare 约 100 秒读超时），推理模型出第一个字前可能想上几分钟；期间一个字节都不写，代理就会切断连接，
客户端看到的是「生成到一半自己停了」。所以流式的契约是：

- **暂扣成功就开流**：立刻回 `200`、`Content-Type: text/event-stream` 与 `X-Aegis-Request-No`，不等上游第一个字。
  鉴权、模型、余额、限流这些暂扣之前的错误照旧是带状态码的 JSON 错误（401 / 402 / 404 / 429 …）。
- **心跳**：从开流到结束，每 15 秒写一次心跳。OpenAI 形状是 SSE 注释行 `: ping`，Anthropic 形状是官方的
  `event: ping` / `data: {"type":"ping"}`。SSE 解析器（各家 SDK）都会忽略它们。
- **成功**：OpenAI 形状一定有一个带 `finish_reason` 的收尾块，然后是用量块与 `data: [DONE]`；
  Anthropic 形状一定有带 `stop_reason` 的 `message_delta` 与 `message_stop`。`finish_reason` 取值
  `stop` / `length` / `tool_calls` / `content_filter`；上游给了认不出的原因时原样转出（如 `pause_turn`），
  **不会**冒充成 `stop`。有工具调用而上游没给原因或给了 `stop` 时按 `tool_calls`。
- **开流之后出错**：HTTP 状态已经是 200 改不了，以一个错误事件收尾 ——
  OpenAI 形状 `data: {"error":{"message","type","code","aegis_code","status"}}`，**之后不写 `[DONE]`**；
  Anthropic 形状 `event: error` / `data: {"type":"error","error":{"type","message","aegis_code","status"}}`，不写 `message_stop`。
  `status` 是这个错误不开流时本该回的 HTTP 状态（502 上游失败、503 服务更新 …）。
  **客户端必须把「收到错误事件」与「流结束了却没有 finish_reason / `[DONE]`」都当成失败**（可重试），
  不能把已收到的半截内容当成一次正常的回答。
- **上游的流不完整就是失败**：上游没给出结束原因就断了（OpenAI 既无 `finish_reason` 也无 `[DONE]`；Anthropic
  既无 `stop_reason` 也无 `message_stop`；Gemini 没有 `finishReason`），或者 Gemini 报 `MALFORMED_FUNCTION_CALL`，
  都按上游失败处理：错误事件收尾、整笔放回不扣费。
- **上游空闲看门狗**：上游响应开始后连续 `AI_UPSTREAM_IDLE_TIMEOUT`（默认 5 分钟，`0` 关闭）一个字节都没有，
  判上游卡死、主动断开，同样是错误事件 + 不扣费。上游自己的保活字节（如 SSE 注释、Anthropic 的 ping）会重新计时。
- **工具调用**：按上游的序号归组（不按调用编号 —— 有的上游不给编号或几次调用编号相同），对外 `index` 从 0 连续；
  调用编号在 `tool_calls` 首块里就给出，上游没给时网关合成一个 `call_…`，流里、聚合结论与下一轮要带回的
  `tool_call_id` 是同一个。名字之前就到的入参攒着，在首块之后补发。
- **服务更新**：进程退出时在途的对话先跑一段宽限（`SHUTDOWN_TIMEOUT` 的一半，1–10 秒），之后主动中止：
  错误事件带 `aegis_code: 40231`（503），暂扣整笔放回、不扣费；客户端重试会落到新实例上。

传输层参数（环境变量）：

| 变量 | 缺省 | 作用 |
|---|---|---|
| `WRITE_TIMEOUT` | `0`（不限） | 整个响应的绝对期限。**必须是 0**：任何有限值都会把长流拦腰截断。流式与同步保活的处理器会按连接解除写期限，其余接口（含关掉保活的同步调用、控制台的其它长连接）仍受它约束。 |
| `AI_RELAY_MAX_BODY_BYTES` | 32 MiB | `/api/ai/v1` 的 JSON 请求体上限（Agent 多轮对话带着工具结果与截图） |
| `AI_RELAY_READ_TIMEOUT` | `5m` | `/api/ai/v1` 写请求读完请求体的期限（覆盖全局 5 秒的 `READ_TIMEOUT`） |
| `AI_UPSTREAM_IDLE_TIMEOUT` | `5m` | 上游空闲看门狗，见上 |

`/api/ai/v1/` 的请求体不交给 WAF（Coraza）检查，只检查请求头与 URI：对话历史里的源码、命令、路径会让 CRS 规则
成片误报，大请求体还会超过 WAF 的检查上限。限流、封禁照常生效，鉴权在处理器里。

## 计价

**单位是「点」，1 点按 1 积分定价**。库里一律存微点整数（1 点 = 10⁶ 微点），不用浮点。

价格挂在模型上（`ai_gateway_models`），**只有登记了的模型能调用**，没定价的模型 404；
全部价格为 0 的模型必须显式标记 `free`，否则保存时拒绝 —— 不存在「忘了配价格于是白用」。

| 价格项 | 单位 |
|---|---|
| `inputPrice` / `outputPrice` | 点 / 百万 token（数值上恰好等于「微点 / token」） |
| `cacheReadPrice` / `cacheWritePrice` | 缓存读取、写入各自的点数 / 百万 token，分别留空时沿用输入价 |
| `requestPrice` | 点 / 次 |
| `imagePrice` + `imagePrices` | 点 / 张；分档键 `1024x1024`、`hd`、`hd:1024x1792`，按「质量:尺寸 > 尺寸 > 质量 > 默认」取 |
| `charPrice` | 点 / 百万字符 |
| `minutePrice` | 点 / 分钟音频 |

各项计量乘以对应单价，合计后应用全局、会员、等级和时段倍率，整笔向上取整到 1 微点。
模型的 `upstreamModel` 是发给上游的名字，`configId` 非 0 时只使用指定通道。
暂扣时保存价格与倍率，调用进行中改价不影响这一笔。

### 提示词缓存

上游负责缓存提示词。中转按上游返回的用量结算，客户端提交的命中数量不参与扣费。网关内部的
`inputTokens` 包含 `cacheReadTokens` 和 `cacheWriteTokens`。普通输入为总输入减去读取和写入。

| 协议 | 请求与用量 |
|---|---|
| OpenAI 兼容 | 对话透传 `prompt_cache_key`、`prompt_cache_retention`。从 `prompt_tokens_details` 或 `input_tokens_details` 读取 `cached_tokens`、`cache_write_tokens`，兼容 DeepSeek 的 `prompt_cache_hit_tokens`。同一项的多个字段只计一次。 |
| Anthropic Messages | 支持请求级、系统文本、工具和消息块的 `cache_control`，类型为 `ephemeral`，有效期为 `5m` 或 `1h`。普通输入 `input_tokens` 加上 `cache_read_input_tokens` 和 `cache_creation_input_tokens` 得到总输入。对外响应仍分三项返回。 |
| Gemini | 从 `promptTokenCount` 中区分 `cachedContentTokenCount`。 |

流式调用合并上游累计用量，保留较早分片中的缓存明细。已生成内容后发生中断时，已知的输入和缓存数量参与结算，
输出按已生成内容估算。上游没有提供缓存数量时，已报告或估算的输入按普通输入计费。
嵌入、图片、转写和重排响应提供兼容的 token 用量时，也使用相同的计算方式。

调用详情与概览返回 `inputCosts.ordinary`、`inputCosts.read` 和 `inputCosts.write`，单位为点，
已计入倍率，保留整笔取整前的精度。概览包含已退款调用产生的用量和原始费用。用户端 `GET /ai/usage` 的
合计、趋势和分组均提供缓存读取和写入数量。

## 扣费来源

| 来源 | 说明 |
|---|---|
| `free_daily` | 每日免费额度，所有用户，按应用时区的日历日重置 |
| `vip_daily` / `vip_monthly` | 会员每日 / 每月额度，有效会员（含永久）才有；数额按会员档位（ai-billing.md） |
| `pack` | 额度包：用余额购买、新人礼、管理员限期发放的批次，先到期的先用 |
| `credit` | 永久额度：看激励广告（权益 `ai_credit`）、活动发放、管理员调整、退款进来，不过期 |
| `wallet` | 余额直付：按 `walletRate`（元 / 额度）从钱包扣 |
| ~~`integral`~~ | 已停用（AI 额度与积分不互通），设置里不能再选；迁移 000172 从各应用设置里去掉 |

设置里的 `sources` 是**启用的来源及其顺序**，费用按顺序依次承担。
另有 `dailySpendLimit`（每人每天全部来源合计）、`rpm`、`maxConcurrent`、`maxKeysPerUser` 与密钥自己的 `spendLimit`。
频率与并发在锁住用户行之后按调用记录数，是准数，不依赖 Redis。

## 什么时候扣费

| 情形 | 结论 | 记录状态 |
|---|---|---|
| 上游成功 | 按上游报回的用量结算 | `succeeded` |
| 上游成功但没报用量 | 按内容估算结算，记录标 `usageEstimated` | `succeeded` |
| 上游失败、网关出错、客户端在拿到任何内容前断开 | **整笔放回，不扣费** | `failed` |
| 流式输出到一半**上游**中断（含流没给结束原因就断开、上游空闲看门狗断开） | 不扣费 | `failed` |
| 进程退出时主动中止的在途对话（40231） | 不扣费 | `failed` |
| 流式输出到一半**客户端**断开 | 按上游已生成的内容估算输出 token 计费 | `aborted` |
| 暂扣超时未结算（进程中断等） | 后台循环放回，不扣费 | `expired` |
| 超时放回后上游结果才回来 | 照常结算，从实时余额扣 | `succeeded` |
| 管理员整笔退款 | 原路退回各来源 | `refunded` |

## 中断保护

首字前断开时，网关无法单凭连接状态确认上游费用。放回暂扣后，账号可以重复发起同类请求。
「AI 中转 → 设置 → 中断保护」按账号累计已发往上游、收到结果前由客户端中断的请求（`failed / client_closed`）。
对话、同步转发和主动取消的异步任务共用计数。上游失败、服务退出、发送前取消和已有输出的 `aborted` 调用各按上表处理。

`settings.disconnectGuard` 缺省开启（`enabled`）。默认在 5 分钟（`windowMinutes`）内累计 3 次（`threshold`）
后暂停新调用 15 分钟（`cooldownMinutes`）。三项开启时最小为 1，最大分别为 1440、10000 和 10080。
暂扣记录保存当时的配置，放回暂扣时在同一笔事务内检查窗口和更新 `cooldown_until`。冷却结束后重新累计。
账号下的所有密钥与登录设备共同受限，已有异步任务仍可查询。关闭保护时允许继续调用。

概览的 `welcomeClaims`、`disconnects` 统计所选天数内的新人礼领取和结果前中断，`coolingUsers` 统计当前冷却账号。
调用详情列出结算依据、调用时的保护配置和账号当前的冷却截止时间（`cooldownUntil`）。

## 账务：暂扣 → 结算

1. **暂扣**（调用前，单事务）：锁 `users` → `ai_gateway_accounts` → `ai_gateway_keys` → 周期额度行 → `user_wallets`
   （与全库 users → wallets 的锁序一致）。按估算价格从各来源取：积分从 `users.integral` 移出，
   余额从 `balance` 移进 `frozen`，额度记 `reserved`，赠送额度移进 `credit_frozen`。**暂扣不写任何流水。**
   余额不够整笔估算时，对话把 `max_tokens` 压到付得起的数量（至少 16），其余接口直接 402。
2. **结算**（成功后，单事务）：先把暂扣放回，再按实际价格扣，**积分、余额、赠送额度各至多写一条消费流水**。
   流水上看到的就是「余额 → 余额 − 价格」，失败的调用在积分与余额流水里什么都不留。
3. **放回**（失败）：原样放回，不写流水。

**估算宁高勿低**：文本按 UTF-8 字节数 / 3、每张图 1000 token、每条消息 4 token 开销；没带 `max_tokens` 时
输出按 `defaultMaxTokens` 估。实际用量超出暂扣时，按扣费顺序从实时余额补，补不上的记 `shortfall`
（只会少收，不会把余额扣成负数）。

**零头**：积分与余额只认整数单位（1 积分、1 分）。暂扣**向上**取整，结算把本次微点加到账户的零头上
（`integral_carry` / `wallet_carry`）再**向下**取整扣整数部分。于是任意多次调用累计扣掉的整数单位与累计价格之差
永远小于一个单位，且结算永远不超过暂扣（`TestChargeWithCarryNeverExceedsHold`）。退款按 `RefundWithCarry`
反向结算，保持「已扣单位 × 单位 + 零头 = 有效计价之和」（`TestRefundWithCarryKeepsLedgerBalanced`）。

**幂等**：带 `Idempotency-Key` 时，同一用户同一个键已有进行中或成功的调用就返回 409（40213），
错误信封里带 `request_no`（占用这个键的那次调用）；失败与超时放回的不占位、可以重试。
**异步任务**（`Prefer: respond-async`）撞上同键时不回 409，而是原样返回那次调用的任务：`200` +
`Idempotent-Replayed: true` + `Location`，不新建任务、不再暂扣。所以客户端在提交响应丢失（读超时、断网、
进程被杀）后可以放心地用**同一个键**续交，结论唯一：拿到原任务接着轮询，或者上一次确实没成、这次正常提交。
暂扣与登记任务之间的极短窗口内到达的重复提交会等原任务行写入（最多 3 秒）；那次调用是同步调用时仍回 40213。全局的幂等重放中间件对 `/api/ai/v1/*` 关闭（SSE 与大图不能进 Redis 缓存）。

积分流水分类 `ai_gateway`（扣减）与 `ai_gateway_refund`（退款）都登记为**不计入**排行榜周期榜；
钱包退款的流水类型是 `ai_refund`，不计入累计充值。

## 退款

管理员对 `succeeded` / `aborted` 的调用整笔退款（`POST …/ai-gateway/requests/{requestNo}/refund`，guarded 防重放）：
积分写一条 `ai_gateway_refund` 流水、余额写一条 `ai_refund` 流水、赠送额度写一条 `refund` 流水；
周期额度若还在当期就减回已用，已过期的退为赠送额度（退回一个已结束的周期等于没退）。不能退两次（40218）。

## 接口

用户端（接入网关，需登录，`client.ai` / Kotlin `AegisAIGatewayApi`）：

| 接口 | 说明 |
|---|---|
| `GET /ai/overview` | 是否开放、扣费顺序、各额度余量、积分与余额、倍率、今日已用、`baseUrl` |
| `GET /ai/models` | 可调用模型与**有效单价**（已乘本人倍率），会员专享而非会员时 `available=false` |
| `GET/POST /ai/keys`、`PUT/DELETE /ai/keys/{keyId}` | 密钥管理；修改只改传了的字段 |
| `GET /ai/usage` | 用量统计：`range` 为 `today` / `24h`（按小时）或 `7d` / `30d` / `90d`（按日），日界按应用时区；可带 `keyId`（0 为登录令牌）与 `model` 过滤。返回合计（各状态调用数、输入输出 token、图片 / 字符 / 音频、扣费与退款、平均与 P95 延迟、平均首字延迟）、补零的时间序列，以及按模型、密钥、接口、扣费来源的分布 |
| `GET /ai/requests`、`/ai/requests/{requestNo}` | 调用记录（用户端不含上游通道与上游模型名） |
| `GET /ai/credits` | 额度流水（永久额度与额度包） |
| `GET /ai/pricing`、`/ai/packages`、`POST /ai/packages/{id}/purchase`、`GET /ai/orders`、`/ai/lots`、`POST /ai/welcome` | 价格方案、额度商店、订单、批次、新人礼，见 [ai-billing.md](ai-billing.md) |

管理端 `/api/admin/apps/{appkey}/ai-gateway/*`：`catalog`、`settings`、`models`、`requests`（含 `refund`）、
`requests/summary`、`requests/live`、`keys`（含 `status`）、`stats`、`users/{userId}/account`、
`users/{userId}/credits`（GET 流水 / POST 调整，`requestId` 幂等）。权限沿用应用级 `app:read` / `app:write`。
`requests` 另收 `keyword`（调用编号或上游请求编号，前缀匹配）与 `configId`（实际使用的通道）。

## 调用追踪

调用记录只留计费需要的东西；追踪是给管理员排查用的，**只在管理端**，用户端的调用记录不带。

记录行上的摘要（列表直接显示）：`attempts`（上游尝试次数，>1 即发生过链路回退）、`firstTokenMs`（流式首字，
从暂扣成功算起）、`finishReason`、`upstreamRequestId`（成功那次尝试的上游请求编号）、`requestBytes`、
`responseBytes`、`configName`（通道名，联表取）。

详情在 `ai_gateway_request_traces`（迁移 `000122`），单条查询 `GET …/requests/{requestNo}` 的 `trace` 字段：

- `attempts[]`：链路里每一次上游调用 —— 通道、协议、是否平台共享、上游模型名、URL（**只有主机与路径**，
  Gemini 把密钥放在查询串里）、HTTP 状态、上游请求编号（`x-request-id` / `request-id` / `cf-ray` 等）、
  `headersMs` 首包、`firstTokenMs` 首字、`latencyMs`、请求与响应字节数、限流余量（`x-ratelimit-*` /
  `anthropic-ratelimit-*` / `retry-after`）、错误与是否可重试。状态 `succeeded` / `failed` / `canceled`（客户端断开）。
- `request` / `response`：内容摘要。对话记参数、系统提示、最后 20 条消息、工具名；其余接口记请求体。
  长文本截到 2000 字（JSON 里的字符串 1000 字）、base64 与 data URL 换成 `[image/png · 1.2 MB]` 占位、
  长向量只记个数、`api_key` 一类的键去掉；表单里的文件只记字段名、文件名、类型与大小。
  流式中途断开时 `response.partial=true`，是已生成的部分。
- 设置 `redactContent` 打开时不留提示词与正文，只留参数与 `[已隐藏 N 字]`。

采集方式：中转把 `aiTrace` 放进 ctx，链路循环每换一条通道记一次尝试，上游 HTTP 客户端外包的
`aiTraceTransport` 从同一个 ctx 取到它记 HTTP 细节（`service/ai_gateway_trace.go`）。追踪在结算或放回之后写，
不进计费事务，写失败只记日志。

## 实时

`GET …/ai-gateway/requests/live` 是 SSE（读响应体要带 `Authorization`，浏览器的 `EventSource` 带不了头，
控制台用 `fetch` 读流）。事件：

| 事件 | 何时 | 数据 |
|---|---|---|
| `ready` | 连上 | `appid` |
| `created` | 暂扣成功 | `request`（列表形状，`status=reserved`，带 `live` 进度） |
| `attempt` | 开始 / 收到响应头 / 结束一次上游尝试 | `attempts`、`progress` |
| `progress` | 首字到达；流式进行中至多每秒一次 | `progress`：已用时、首字、已生成字数与估算 token |
| `finished` | 结算、放回、超时放回、退款 | `request`（终态）、`attempts` |
| `resync` | 这条连接丢过事件 | 控制台应重新拉一次列表 |
| `bye` | 连接满 30 分钟 | 控制台重连 |

每 15 秒一条 `: ping` 注释行保活。多实例经 NATS 主题 `aegis.aigateway.live` 互通（调用落在哪个实例都推得到），
没有 NATS 时只推本机。推送尽力而为，不保证送达；控制台断线时退回定时刷新。

`GET …/requests/summary?minutes=60`（5–1440）：进行中、总数、成功 / 失败、发生回退的、用户数、token、扣费、
平均与 P95 耗时、平均首字，以及按通道汇总的上游尝试（次数、失败、平均耗时、最近一次错误）。

## 错误码（402xx）

| 码 | HTTP | 含义 |
|---|---|---|
| 40201 | 402 | 余额不足（提示里带预计需要与当前可用） |
| 40202 | 403 | 应用未开启 AI 中转 |
| 40203 | 404 | 模型不存在或未开放 |
| 40204 | 400 | 模型不支持这个接口 |
| 40205 | 403 | 仅会员可用（整个网关或这个模型） |
| 40206 | 401 | 密钥或令牌无效 |
| 40207 | 401 | 密钥已停用或过期 |
| 40208 | 403 | 密钥不允许这个模型 |
| 40209 | 402 | 密钥消费上限已用完 |
| 40210 | 402 | 今日消费已达上限 |
| 40211 / 40212 | 429 | 每分钟请求数 / 同时进行的请求数超限 |
| 40213 | 409 | 幂等键已被进行中或已成功的调用占用 |
| 40214 | 401 | 应用不接受登录令牌 |
| 40215 / 40216 | 409 / 404 | 密钥数量上限 / 密钥不存在 |
| 40217 / 40218 | 404 / 409 | 调用记录不存在 / 不可退款 |
| 40219 / 40220 / 40221 | 400 / 400 / 409 | 设置或入参不合法 / 钉的通道不可用 / 模型重名 |
| 40222 | 424 | 没有支持该接口的通道（非对话接口需要 OpenAI 协议通道） |
| 40223 | 400 | 请求体不合法 |
| 40224 / 40225 | 409 | 赠送额度不足以扣减 / 调整的请求编号被挪用 |
| 40226 / 40227 | 404 / 409 | 异步任务不存在或结果已过期 / 任务还没有完成（取结果原文时） |
| 40228 / 40229 | 502 / 409 | 模型目录刷新失败（models.dev 拉不到）/ 模型目录还没有拉取过 |
| 40231 | 503 | 服务正在更新，在途对话已中止且不扣费（流式时以错误事件给出），重试即可 |
| 40245 | 429 | 账号处于中断冷却期 |
| 40519 | 429 | 可用通道达到请求或并发上限 |

`/api/ai/v1` 的错误按 OpenAI（`{"error":{"message","type","code","aegis_code"}}`）或
Anthropic（`{"type":"error","error":{"type","message","aegis_code"}}`）形状回（流式开流之后见「流式」）：402 是 `insufficient_quota` / `billing_error`，
429 是 `rate_limit_error`（SDK 会自动退避重试）。上游的 400 / 413 / 422 原样告诉调用方，
上游 401 / 403 是通道凭据问题，按 502 报。

## 验证

```bash
go test ./internal/domain/aigateway/              # 计价、零头、退款恒等式、估算、用量解析
go test ./internal/service ./internal/transport/http -run WebSearch  # 搜索参数、引用、流式聚合与原生协议
# 真实 Postgres（测试会 DROP SCHEMA public，切勿指向开发库）
AEGIS_TEST_PG_DSN=postgres://…/aegis_aig_test go test ./internal/service -run TestAIGatewayBillingIntegration
AEGIS_TEST_PG_DSN=postgres://…/aegis_aig_test go test ./internal/transport/http -run TestAIRelayHTTPIntegration
go test ./internal/service -run 'LiveHub|AITrace'   # 实时推送的分发与补 resync、追踪的尝试与首字
```

中转集成测试的 `WebSearch` 与 `AppWebSearch` 子测试覆盖两个对话入口、普通与流式引用、搜索每次价格与缓存结算、
上游拒绝时释放暂扣，以及无效参数在暂扣前返回错误。测试使用本地 HTTP 上游和独立 PostgreSQL 数据库。

中转集成测试还覆盖异步任务（提交 202、长轮询拿到内嵌结果并扣费、另一把密钥可取、取消不扣费、上游拒绝的错误信封、
语音的 result_url 与原文、后台判中断与删过期结果）和同步保活（前导空格、保活后出错、关掉保活）。

中转集成测试里链路是「总回 503 的通道 → 正常的假上游」，核对两次尝试的状态、上游请求编号、限流余量、
首包与字节数，SSE 的 ready / created / finished，按上游请求编号搜索，隐藏内容，以及概况里按通道的汇总。

计费集成测试经真实通道链路调 httptest 假上游，覆盖零头凑整、失败不扣费、余额不足、压低输出上限、免费额度、
赠送额度幂等、余额冻结、溢出 shortfall、流式断开与上游中断、图像按实际张数、密钥上限与停用、过期回收与迟到结算、
退款、30 路并发抢余额，最后核对全局不变式（无残留暂扣、冻结归零、零头在界内、积分非负、没有暂扣流水）。

## 未做

- `/v1/completions`（旧版补全）、实时语音（Realtime）、视频生成接口。
- 调用记录与追踪没有自动清理，量大后需要按 `created_at` 归档或分区。
- 推理 token 计入输出，按输出单价结算。
- 思考签名只记在本实例内存，多实例的续轮可能退化为不开思考（见「思考」）。
- 进程退出时只主动中止在途的**对话**（流式与非流式）；同步的原样转发（图像、语音等）仍等 `SHUTDOWN_TIMEOUT`，
  被硬切时暂扣按 `HoldTTL`（30 分钟）过期放回。进程崩溃（非正常退出）时流式暂扣仍要等 `StreamHoldTTL`（2 小时）
  才放回，期间占着用户的并发名额（40212）。
- 赠送额度不过期；激励广告发的额度与管理员发的额度不分开记余额。
