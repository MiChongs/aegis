package ai

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// ── 作用域 ──

// PlatformAppID 平台级配置在 appid 这一维上的取值。
// 与邮件通道同一条约定：Go 侧以 0 表示平台级，库里以 NULL 表示（保外键）。
const PlatformAppID int64 = 0

func ScopeLabel(appID int64) string {
	if appID == PlatformAppID {
		return "平台级"
	}
	return "应用级"
}

const (
	ScopeApp      = "app"
	ScopePlatform = "platform"
)

// Config 是一条 AI 供应商通道的配置。
//
// 字段值放在通用的 Settings / Secrets 两个袋子里，键的含义由供应商目录声明 ——
// 与邮件配置同一套结构，理由也相同：十几家供应商一家一个具名 struct 的话，
// 每加一家要动四处，漏改任何一处都不报错。
type Config struct {
	ID int64 `json:"id"`
	// AppID 为 0 时是平台级配置（PlatformAppID）。
	AppID     int64  `json:"appid"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Enabled   bool   `json:"enabled"`
	IsDefault bool   `json:"isDefault"`
	// Shared 只对平台级配置有意义：允许应用在自己没有任何可用配置时回落到这条通道。
	// 默认关闭 —— 打开意味着应用的调用花的是平台的钱，必须是平台管理员的显式授权。
	Shared bool `json:"shared"`
	// Priority 供应商链路里的次序，小的先试。同级再按 isDefault、id 排。
	Priority    int    `json:"priority"`
	Description string `json:"description,omitempty"`

	// Settings 非密钥字段，出网原样返回。
	Settings map[string]string `json:"settings"`
	// Secrets 密钥明文，只在进程内存在。
	Secrets map[string]string `json:"-"`
	// SecretsCipher 密钥密文，仓储层与服务层之间传递用。
	SecretsCipher map[string]string `json:"-"`
	// SecretSet 出网用的「这个密钥配没配」布尔位。
	SecretSet map[string]bool `json:"secretSet"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (c Config) IsPlatform() bool { return c.AppID == PlatformAppID }

func (c Config) Setting(key string) string {
	if c.Settings == nil {
		return ""
	}
	return strings.TrimSpace(c.Settings[key])
}

func (c Config) SettingInt(key string, fallback int) int {
	value := c.Setting(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

// SettingMap 把 kv 类型字段（以 JSON 对象字符串存放）解析成 map。
func (c Config) SettingMap(key string) map[string]string {
	raw := c.Setting(key)
	if raw == "" {
		return nil
	}
	parsed := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	if len(parsed) == 0 {
		return nil
	}
	return parsed
}

func (c Config) Secret(key string) string {
	if c.Secrets == nil {
		return ""
	}
	return strings.TrimSpace(c.Secrets[key])
}

func (c Config) HasSecret(key string) bool {
	if strings.TrimSpace(c.Secret(key)) != "" {
		return true
	}
	if c.SecretsCipher == nil {
		return false
	}
	return strings.TrimSpace(c.SecretsCipher[key]) != ""
}

// Models 解析「可用型号」字段：每行一个，忽略空行与首尾空白。
func (c Config) Models() []string {
	raw := c.Setting(KeyModels)
	if raw == "" {
		return nil
	}
	lines := strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
	models := make([]string, 0, len(lines))
	seen := map[string]bool{}
	for _, line := range lines {
		model := strings.TrimSpace(line)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		models = append(models, model)
	}
	return models
}

// DefaultModel 该配置的默认型号：显式指定优先，否则取型号清单第一行。
func (c Config) DefaultModel() string {
	if model := c.Setting(KeyDefaultModel); model != "" {
		return model
	}
	if models := c.Models(); len(models) > 0 {
		return models[0]
	}
	return ""
}

// HasModel 该配置是否声明了某个型号。清单为空时不设限 ——
// 清单是给控制台下拉用的备忘，不是白名单，没写全不该把请求挡死。
func (c Config) HasModel(model string) bool {
	models := c.Models()
	if len(models) == 0 {
		return true
	}
	for _, item := range models {
		if item == model {
			return true
		}
	}
	return false
}

func (c Config) Clone() Config {
	cloned := c
	cloned.Settings = cloneStringMap(c.Settings)
	cloned.Secrets = cloneStringMap(c.Secrets)
	cloned.SecretsCipher = cloneStringMap(c.SecretsCipher)
	if c.SecretSet != nil {
		set := make(map[string]bool, len(c.SecretSet))
		for key, value := range c.SecretSet {
			set[key] = value
		}
		cloned.SecretSet = set
	}
	return cloned
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

// ConfigMutation 一次配置写入。指针为 nil 表示不修改；Settings / Secrets 只覆盖出现的键。
type ConfigMutation struct {
	ID          int64
	AppID       int64
	Name        *string
	Provider    *string
	Enabled     *bool
	IsDefault   *bool
	Shared      *bool
	Priority    *int
	Description *string
	Settings    map[string]string
	// Secrets 明文密钥。空串键被忽略（留空即不修改）；要清空请显式传 ClearSecrets。
	Secrets         map[string]string
	ClearSecrets    []string
	ReplaceSettings bool
}

// Resolution 「这次调用最终用的是哪条通道、为什么」。
// 应用没配而回落到平台共享通道时，控制台必须说得出这件事。
type Resolution struct {
	ConfigID   int64  `json:"configId"`
	ConfigName string `json:"configName"`
	Provider   string `json:"provider"`
	Protocol   string `json:"protocol"`
	Scope      string `json:"scope"`
	Inherited  bool   `json:"inherited"`
	Model      string `json:"model"`
	// Models 该通道声明的可用型号，控制台的型号选择器直接用。
	Models []string `json:"models,omitempty"`
}

// ── 统一聊天协议 ──
//
// 两种线上格式（OpenAI Chat Completions / Anthropic Messages）都归一化到这组
// 类型上：Agent 循环、脚本 SDK、网关翻译层全部只面对它，谁也不直接拼线上 JSON。

// 消息角色。
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// 内容分片类型。
const (
	PartText  = "text"
	PartImage = "image"
)

// ContentPart 一条消息里的一个分片。
type ContentPart struct {
	CacheTTL string `json:"cacheTtl,omitempty"`
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	// ImageURL http(s) 地址或 data: URL；两种线上协议都收。
	ImageURL string `json:"imageUrl,omitempty"`
}

// ToolCall 模型发起的一次工具调用。
type ToolCall struct {
	CacheTTL  string          `json:"cacheTtl,omitempty"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	// Signature Gemini 的 thoughtSignature（base64）：思考模型的函数调用要原样带回，否则 Gemini 3 拒绝。
	Signature string `json:"signature,omitempty"`
}

// ThinkingBlock 一段带签名的思考（Anthropic 的 thinking / redacted_thinking）。
// 开着思考的工具循环里，上一轮的思考块必须连同签名原样带回。
type ThinkingBlock struct {
	Text      string `json:"text,omitempty"`
	Signature string `json:"signature,omitempty"`
	// Redacted 非空时是一段被加密的思考（redacted_thinking 的 data）。
	Redacted string `json:"redacted,omitempty"`
}

// ChatMessage 统一格式的一条消息。
//
//   - assistant 消息可以同时带正文与 ToolCalls；
//   - tool 消息以 ToolCallID 关联那次调用，正文放结果。
type ChatMessage struct {
	Role      string        `json:"role"`
	Content   []ContentPart `json:"content,omitempty"`
	ToolCalls []ToolCall    `json:"toolCalls,omitempty"`
	// ToolCallID 仅 role=tool 时使用。
	ToolCallID string `json:"toolCallId,omitempty"`
	// Reasoning assistant 上一轮的思考文本（OpenAI 兼容扩展 reasoning_content）。
	// DeepSeek、Kimi 等的思考模式在工具循环里要求原样带回。
	Reasoning string `json:"reasoning,omitempty"`
	// Thinking assistant 上一轮带签名的思考块（Anthropic）。
	Thinking []ThinkingBlock `json:"thinking,omitempty"`
}

// TextMessage 便捷构造：单段纯文本消息。
func TextMessage(role string, text string) ChatMessage {
	return ChatMessage{Role: role, Content: []ContentPart{{Type: PartText, Text: text}}}
}

// PlainText 把消息正文压成纯文本（跳过图像分片）。
func (m ChatMessage) PlainText() string {
	var builder strings.Builder
	for _, part := range m.Content {
		if part.Type == PartText {
			builder.WriteString(part.Text)
		}
	}
	return builder.String()
}

// Tool 暴露给模型的一个工具。InputSchema 是 JSON Schema。
type Tool struct {
	CacheTTL    string          `json:"cacheTtl,omitempty"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// 工具选择策略。
const (
	ToolChoiceAuto = "auto"
	ToolChoiceNone = "none"
	// ToolChoiceRequired 必须调用至少一个工具（OpenAI required / Anthropic any）。
	ToolChoiceRequired = "required"
)

// ChatRequest 一次统一格式的对话请求。
type ChatRequest struct {
	// WebSearchOptions 为 nil 时沿用通道默认行为，空对象表示主动请求联网搜索。
	WebSearchOptions     map[string]json.RawMessage `json:"webSearchOptions,omitzero"`
	SystemBlocks         []ContentPart              `json:"-"`
	PromptCacheKey       string                     `json:"promptCacheKey,omitempty"`
	PromptCacheRetention string                     `json:"promptCacheRetention,omitempty"`
	CacheTTL             string                     `json:"cacheTtl,omitempty"`
	Model                string                     `json:"model"`
	System               string                     `json:"system,omitempty"`
	Messages             []ChatMessage              `json:"messages"`
	Tools                []Tool                     `json:"tools,omitempty"`
	// ToolChoice 空串等价 auto。
	ToolChoice  string   `json:"toolChoice,omitempty"`
	MaxTokens   int      `json:"maxTokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
	TopP        *float64 `json:"topP,omitempty"`
	Stop        []string `json:"stop,omitempty"`
	// JSONMode 强制 JSON 输出（OpenAI response_format json_object；
	// Anthropic 无原生开关，由客户端在 system 里追加硬约束）。
	JSONMode bool `json:"jsonMode,omitempty"`
	// Reasoning 思考设置；nil 表示交给上游的默认行为。
	Reasoning *ReasoningConfig `json:"reasoning,omitempty"`
}

// 思考强度。取值与 OpenAI 的 reasoning_effort 一致，其余协议在适配器里翻译。
const (
	ReasoningNone    = "none"
	ReasoningMinimal = "minimal"
	ReasoningLow     = "low"
	ReasoningMedium  = "medium"
	ReasoningHigh    = "high"
	ReasoningXHigh   = "xhigh"
	ReasoningMax     = "max"
)

// ReasoningEfforts 全部合法的思考强度，由低到高。
var ReasoningEfforts = []string{ReasoningNone, ReasoningMinimal, ReasoningLow, ReasoningMedium, ReasoningHigh, ReasoningXHigh, ReasoningMax}

// NormalizeReasoningEffort 规整强度写法（大小写、x-high、extra_high）；不认识的返回 false。
func NormalizeReasoningEffort(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "x-high", "x_high", "extra-high", "extra_high", "extrahigh":
		value = ReasoningXHigh
	case "off", "disabled", "disable":
		value = ReasoningNone
	}
	for _, effort := range ReasoningEfforts {
		if effort == value {
			return value, true
		}
	}
	return "", false
}

// ReasoningConfig 一次请求的思考设置。
//
//   - Effort 为 none：关闭思考（上游不能关的取最低一档）；
//   - Effort 为空、BudgetTokens 为 0：只表示「要思考」，强度交给上游；
//   - BudgetTokens > 0：显式思考预算（Anthropic budget_tokens、Gemini thinkingBudget），
//     其余协议按预算折算成强度。
type ReasoningConfig struct {
	Effort       string `json:"effort,omitempty"`
	BudgetTokens int    `json:"budgetTokens,omitempty"`
}

// Off 明确关闭思考。
func (r *ReasoningConfig) Off() bool {
	return r != nil && r.Effort == ReasoningNone
}

// On 明确要求思考。
func (r *ReasoningConfig) On() bool {
	return r != nil && r.Effort != ReasoningNone
}

// Budget 思考预算（token）：显式给了用显式值，否则按强度折算。
func (r *ReasoningConfig) Budget() int {
	if r == nil || r.Effort == ReasoningNone {
		return 0
	}
	if r.BudgetTokens > 0 {
		return r.BudgetTokens
	}
	switch r.Effort {
	case ReasoningMinimal:
		return 1024
	case ReasoningLow:
		return 2048
	case ReasoningHigh:
		return 16384
	case ReasoningXHigh:
		return 32768
	case ReasoningMax:
		return 63999
	default:
		return 8192
	}
}

// EffectiveEffort 强度：显式给了用显式值，只给了预算时按预算折算。
func (r *ReasoningConfig) EffectiveEffort() string {
	if r == nil {
		return ""
	}
	if r.Effort != "" || r.BudgetTokens <= 0 {
		return r.Effort
	}
	switch budget := r.BudgetTokens; {
	case budget <= 1024:
		return ReasoningMinimal
	case budget <= 4096:
		return ReasoningLow
	case budget <= 12288:
		return ReasoningMedium
	case budget <= 24576:
		return ReasoningHigh
	default:
		return ReasoningXHigh
	}
}

// Usage 一次调用的用量。
type Usage struct {
	// 输入总数包含读写缓存的部分。
	CacheReadTokens  int64 `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int64 `json:"cacheWriteTokens,omitempty"`
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	TotalTokens      int64 `json:"totalTokens"`
}

func (u *Usage) Add(other Usage) {
	u.CacheReadTokens += other.CacheReadTokens
	u.CacheWriteTokens += other.CacheWriteTokens
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.TotalTokens += other.TotalTokens
}

// 归一化后的完成原因。
const (
	FinishStop      = "stop"
	FinishLength    = "length"
	FinishToolCalls = "tool-calls"
	FinishFiltered  = "content-filter"
	FinishError     = "error"
	FinishOther     = "other"
)

// ChatResponse 一次调用的完整结论（流式时由客户端聚合出同样的东西）。
type ChatResponse struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	// Text 正文；Reasoning 思考块（供应商支持时才有）。
	Text      string `json:"text"`
	Reasoning string `json:"reasoning,omitempty"`
	// 引用由上游定位到原始正文，保留每一项的扩展字段及字符位置。
	Annotations []json.RawMessage `json:"annotations,omitzero"`
	// Thinking 带签名的思考块（Anthropic）；Reasoning 是它们的文字拼接。
	Thinking     []ThinkingBlock `json:"thinking,omitempty"`
	ToolCalls    []ToolCall      `json:"toolCalls,omitempty"`
	FinishReason string          `json:"finishReason"`
	// FinishRaw 上游原样给的结束原因，只在归一不了（FinishReason = FinishOther）时记，
	// 对外协议照原样转出去，不冒充成 stop。
	FinishRaw string `json:"finishRaw,omitempty"`
	Usage     Usage  `json:"usage"`
}

// ── 流式事件 ──

// 流事件类型。
const (
	StreamText        = "text"        // 正文增量
	StreamReasoning   = "reasoning"   // 思考增量
	StreamAnnotations = "annotations" // 本次增量附带的引用
	StreamToolStart   = "tool-start"  // 一次工具调用开始（已知 id 与名字）
	StreamToolDelta   = "tool-delta"  // 工具入参 JSON 增量
)

// StreamEvent 统一格式的流式增量。终态不走事件 —— ChatStream 返回聚合好的 ChatResponse。
type StreamEvent struct {
	// 部分上游在首个增量前已给出输入明细，中断时仍可按缓存用量结算。
	Usage Usage  `json:"-"`
	Type  string `json:"type"`
	// Delta 正文/思考/入参的文本增量。
	Delta       string            `json:"delta,omitempty"`
	Annotations []json.RawMessage `json:"annotations,omitzero"`
	// ToolIndex / ToolID / ToolName 标识这段增量属于哪次工具调用。
	ToolIndex int    `json:"toolIndex,omitempty"`
	ToolID    string `json:"toolId,omitempty"`
	ToolName  string `json:"toolName,omitempty"`
}

// ModelInfo 从供应商「列出模型」接口拉到的一个型号。
type ModelInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	OwnedBy     string `json:"ownedBy,omitempty"`
	Created     int64  `json:"created,omitempty"`
	Description string `json:"description,omitempty"`
	// ContextWindow 上下文长度（供应商报了才有）。
	ContextWindow int64 `json:"contextWindow,omitempty"`
}

// ConfigDraft 一份还没保存（或正在编辑）的通道配置，用于拉型号与连通性测试。
//
// ConfigID 非 0 时以已存配置为底：Settings 整体替换，Secrets 只覆盖填了的键 ——
// 与保存时「密钥留空即不修改」同一个约定，编辑态不必重新粘贴密钥就能拉、能测。
// 换了供应商时已存密钥不再沿用（那是另一家的凭据）。
type ConfigDraft struct {
	ConfigID int64             `json:"configId"`
	Provider string            `json:"provider"`
	Settings map[string]string `json:"settings"`
	Secrets  map[string]string `json:"secrets"`
}
