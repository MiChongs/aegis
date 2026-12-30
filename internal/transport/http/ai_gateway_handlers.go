package httptransport

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	aidomain "aegis/internal/domain/ai"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// OpenAI / Anthropic 兼容网关。
//
// 接入方服务端把任意 OpenAI / Anthropic SDK 的 baseURL 指到
// `/api/apps/{appkey}/ai/v1`，api key 填应用的函数调用密钥，即可复用
// 应用在 Aegis 上配置的 AI 通道（含链路回退与平台共享兜底）——
// 密钥、供应商、型号的管理全部留在控制台，业务代码零改动换供应商。
//
// 凭据与远程函数调用是同一把钥匙（X-Aegis-Function-Key），也接受
// OpenAI SDK 的 `Authorization: Bearer` 与 Anthropic SDK 的 `x-api-key`
// 惯用位置 —— 三个头装的都是函数密钥。

const aiGatewayMaxBodyBytes = 4 << 20

// bindAIGatewayJSON 与 bindLimitedJSON 的区别是**容忍未知字段**：
// OpenAI / Anthropic SDK 会带上 stream_options、metadata、user 等一大批
// 本网关用不上的字段，逐一建模没有意义，严格模式则会把合法请求全部拒掉。
func bindAIGatewayJSON(c *gin.Context, target any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, aiGatewayMaxBodyBytes)
	return json.NewDecoder(c.Request.Body).Decode(target)
}

// authenticateAIGateway 网关准入：函数密钥（三个惯用头位置任一）。
func (h *Handler) authenticateAIGateway(c *gin.Context, appID int64) bool {
	secret := strings.TrimSpace(c.GetHeader("X-Aegis-Function-Key"))
	if secret == "" {
		secret = strings.TrimSpace(c.GetHeader("x-api-key"))
	}
	if secret == "" {
		authorization := strings.TrimSpace(c.GetHeader("Authorization"))
		if len(authorization) > 7 && strings.EqualFold(authorization[:7], "Bearer ") {
			secret = strings.TrimSpace(authorization[7:])
		}
	}
	if secret == "" {
		response.Error(c, http.StatusUnauthorized, 40100,
			"缺少凭据：请在 X-Aegis-Function-Key / x-api-key / Authorization Bearer 里携带应用的函数调用密钥")
		return false
	}
	if _, err := h.appFunction.AuthenticateKey(c.Request.Context(), appID, secret); err != nil {
		h.writeError(c, err)
		return false
	}
	return true
}

// writeAIGatewayError 按协议的错误信封回错，SDK 才能解析出 message。
func writeAIGatewayError(c *gin.Context, protocol string, err error) {
	status, body := aiGatewayErrorBody(protocol, err)
	c.JSON(status, body)
}

// aiGatewayErrorBody 应用函数网关的错误在协议信封里的 HTTP 状态与响应体。
func aiGatewayErrorBody(protocol string, err error) (int, gin.H) {
	status := http.StatusBadGateway
	message := err.Error()
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		status = appErr.HTTPStatus
		message = appErr.Message
	}
	if protocol == aidomain.ProtocolAnthropic {
		return status, gin.H{
			"type":  "error",
			"error": gin.H{"type": "api_error", "message": message},
		}
	}
	return status, gin.H{
		"error": gin.H{"message": message, "type": "api_error", "code": nil},
	}
}

// aiGatewayErrorText 错误的对外文案：业务错误取 Message，其余原样。
func aiGatewayErrorText(err error) string {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.Message
	}
	return err.Error()
}

// ═══════════════════════ OpenAI Chat Completions 入站 ═══════════════════════

type openAIGatewayMessage struct {
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	ToolCalls []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
	ToolCallID string `json:"tool_call_id"`
	// ReasoningContent / Reasoning 上一轮的思考（DeepSeek、OpenRouter 一系的扩展字段）。
	ReasoningContent string `json:"reasoning_content"`
	Reasoning        string `json:"reasoning"`
}

type openAIGatewayRequest struct {
	WebSearchOptions     map[string]json.RawMessage `json:"web_search_options"`
	PromptCacheKey       string                     `json:"prompt_cache_key"`
	PromptCacheRetention string                     `json:"prompt_cache_retention"`
	Model                string                     `json:"model"`
	Messages             []openAIGatewayMessage     `json:"messages"`
	Tools                []json.RawMessage          `json:"tools"`
	ToolChoice           json.RawMessage            `json:"tool_choice"`
	MaxTokens            int                        `json:"max_tokens"`
	MaxCompletionTokens  int                        `json:"max_completion_tokens"`
	Temperature          *float64                   `json:"temperature"`
	TopP                 *float64                   `json:"top_p"`
	Stop                 json.RawMessage            `json:"stop"`
	Stream               bool                       `json:"stream"`
	ResponseFormat       *struct {
		Type string `json:"type"`
	} `json:"response_format"`
	// 思考设置的三种写法：OpenAI 的 reasoning_effort、OpenRouter 的 reasoning 对象、
	// Anthropic 风格的 thinking 对象（不少 OpenAI 兼容客户端也这样写）。
	ReasoningEffort string                 `json:"reasoning_effort"`
	Reasoning       *openAIGatewayThinking `json:"reasoning"`
	Thinking        *openAIGatewayThinking `json:"thinking"`
}

// openAIGatewayThinking reasoning / thinking 对象：{effort} / {max_tokens} / {enabled} / {type, budget_tokens}。
type openAIGatewayThinking struct {
	Effort       string `json:"effort"`
	MaxTokens    int    `json:"max_tokens"`
	Enabled      *bool  `json:"enabled"`
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens"`
}

// gatewayReasoning 把各种写法归一成统一的思考设置；都没写返回 nil（交给上游默认）。
func gatewayReasoning(effort string, objects ...*openAIGatewayThinking) (*aidomain.ReasoningConfig, error) {
	var out *aidomain.ReasoningConfig
	set := func(value string) error {
		normalized, ok := aidomain.NormalizeReasoningEffort(value)
		if !ok {
			return apperrors.New(40223, http.StatusBadRequest,
				"不支持的思考强度："+value+"（可选 "+strings.Join(aidomain.ReasoningEfforts, " / ")+"）")
		}
		if out == nil {
			out = &aidomain.ReasoningConfig{}
		}
		out.Effort = normalized
		return nil
	}
	if strings.TrimSpace(effort) != "" {
		if err := set(effort); err != nil {
			return nil, err
		}
	}
	for _, object := range objects {
		if object == nil {
			continue
		}
		if out == nil {
			out = &aidomain.ReasoningConfig{}
		}
		switch {
		case object.Enabled != nil && !*object.Enabled, strings.EqualFold(object.Type, "disabled"):
			out.Effort, out.BudgetTokens = aidomain.ReasoningNone, 0
			continue
		}
		if object.Effort != "" && out.Effort == "" {
			if err := set(object.Effort); err != nil {
				return nil, err
			}
		}
		if budget := max(object.BudgetTokens, object.MaxTokens); budget > 0 && out.BudgetTokens == 0 {
			out.BudgetTokens = budget
		}
	}
	if out != nil && out.BudgetTokens < 0 {
		return nil, apperrors.New(40223, http.StatusBadRequest, "思考预算不能为负数")
	}
	return out, nil
}

// AppAIChatCompletions POST /api/apps/:appkey/ai/v1/chat/completions
func (h *Handler) AppAIChatCompletions(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	if !h.authenticateAIGateway(c, appID) {
		return
	}
	var req openAIGatewayRequest
	if err := bindAIGatewayJSON(c, &req); err != nil {
		writeAIGatewayError(c, aidomain.ProtocolOpenAI,
			apperrors.New(40000, http.StatusBadRequest, "请求体不是合法的 Chat Completions JSON："+err.Error()))
		return
	}
	request, err := openAIGatewayToChatRequest(req)
	if err != nil {
		writeAIGatewayError(c, aidomain.ProtocolOpenAI, err)
		return
	}

	if !req.Stream {
		result, err := h.aiProvider.GatewayChat(c.Request.Context(), appID, request)
		if err != nil {
			writeAIGatewayError(c, aidomain.ProtocolOpenAI, err)
			return
		}
		c.JSON(http.StatusOK, openAIGatewayResponse(result))
		return
	}
	h.streamOpenAIGateway(c, appID, request)
}

func openAIGatewayToChatRequest(req openAIGatewayRequest) (aidomain.ChatRequest, error) {
	out := aidomain.ChatRequest{
		WebSearchOptions:     req.WebSearchOptions,
		PromptCacheKey:       strings.TrimSpace(req.PromptCacheKey),
		PromptCacheRetention: strings.TrimSpace(req.PromptCacheRetention),
		Model:                strings.TrimSpace(req.Model),
		MaxTokens:            req.MaxTokens,
		Temperature:          req.Temperature,
		TopP:                 req.TopP,
	}
	if out.MaxTokens == 0 {
		out.MaxTokens = req.MaxCompletionTokens
	}
	if req.ResponseFormat != nil && req.ResponseFormat.Type == "json_object" {
		out.JSONMode = true
	}
	reasoning, err := gatewayReasoning(req.ReasoningEffort, req.Reasoning, req.Thinking)
	if err != nil {
		return out, err
	}
	out.Reasoning = reasoning
	if len(req.Stop) > 0 {
		var single string
		var many []string
		if json.Unmarshal(req.Stop, &single) == nil && single != "" {
			out.Stop = []string{single}
		} else if json.Unmarshal(req.Stop, &many) == nil {
			out.Stop = many
		}
	}
	if len(req.ToolChoice) > 0 {
		var mode string
		if json.Unmarshal(req.ToolChoice, &mode) == nil {
			switch mode {
			case "none":
				out.ToolChoice = aidomain.ToolChoiceNone
			case "required":
				out.ToolChoice = aidomain.ToolChoiceRequired
			}
		}
	}
	for _, raw := range req.Tools {
		var tool struct {
			Type     string `json:"type"`
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(raw, &tool); err != nil {
			return out, apperrors.New(40223, http.StatusBadRequest, "工具声明格式不正确")
		}
		// 显式声明的搜索工具转换为 Chat Completions 搜索选项，函数工具保持原来的顺序。
		if tool.Type == "web_search" {
			if out.WebSearchOptions == nil {
				if err := json.Unmarshal(raw, &out.WebSearchOptions); err != nil {
					return out, apperrors.New(40223, http.StatusBadRequest, "联网搜索选项格式不正确")
				}
				delete(out.WebSearchOptions, "type")
			}
			continue
		}
		out.Tools = append(out.Tools, aidomain.Tool{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			InputSchema: tool.Function.Parameters,
		})
	}
	if len(req.Messages) == 0 {
		return out, apperrors.New(40000, http.StatusBadRequest, "messages 不能为空")
	}
	for _, message := range req.Messages {
		switch message.Role {
		case "system", "developer":
			text := openAIGatewayContentText(message.Content)
			if out.System == "" {
				out.System = text
			} else {
				out.System += "\n\n" + text
			}
		case "tool":
			out.Messages = append(out.Messages, aidomain.ChatMessage{
				Role: aidomain.RoleTool, ToolCallID: message.ToolCallID,
				Content: []aidomain.ContentPart{{Type: aidomain.PartText, Text: openAIGatewayContentText(message.Content)}},
			})
		case "assistant":
			item := aidomain.ChatMessage{Role: aidomain.RoleAssistant, Reasoning: message.ReasoningContent}
			if item.Reasoning == "" {
				item.Reasoning = message.Reasoning
			}
			if text := openAIGatewayContentText(message.Content); text != "" {
				item.Content = []aidomain.ContentPart{{Type: aidomain.PartText, Text: text}}
			}
			for _, call := range message.ToolCalls {
				arguments := strings.TrimSpace(call.Function.Arguments)
				if arguments == "" {
					arguments = "{}"
				}
				item.ToolCalls = append(item.ToolCalls, aidomain.ToolCall{
					ID: call.ID, Name: call.Function.Name, Arguments: json.RawMessage(arguments),
				})
			}
			out.Messages = append(out.Messages, item)
		default: // user 与未知角色一律按 user 处理
			out.Messages = append(out.Messages, aidomain.ChatMessage{
				Role: aidomain.RoleUser, Content: openAIGatewayContentParts(message.Content),
			})
		}
	}
	return out, nil
}

// openAIGatewayContentParts content 字段两种形状（字符串 / 分片数组）都收。
func openAIGatewayContentParts(raw json.RawMessage) []aidomain.ContentPart {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []aidomain.ContentPart{{Type: aidomain.PartText, Text: text}}
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	out := make([]aidomain.ContentPart, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "image_url":
			out = append(out, aidomain.ContentPart{Type: aidomain.PartImage, ImageURL: part.ImageURL.URL})
		default:
			if part.Text != "" {
				out = append(out, aidomain.ContentPart{Type: aidomain.PartText, Text: part.Text})
			}
		}
	}
	return out
}

func openAIGatewayContentText(raw json.RawMessage) string {
	var builder strings.Builder
	for _, part := range openAIGatewayContentParts(raw) {
		if part.Type == aidomain.PartText {
			builder.WriteString(part.Text)
		}
	}
	return builder.String()
}

// openAIGatewayFinish 对外的 finish_reason。归一不了的结束原因原样转出（没有就是 "other"），
// 不冒充 stop —— 下游的 Agent 见到 stop 就会收工。
func openAIGatewayFinish(result *aidomain.ChatResponse) string {
	switch result.FinishReason {
	case aidomain.FinishStop:
		return "stop"
	case aidomain.FinishLength:
		return "length"
	case aidomain.FinishToolCalls:
		return "tool_calls"
	case aidomain.FinishFiltered:
		return "content_filter"
	}
	if len(result.ToolCalls) > 0 {
		return "tool_calls"
	}
	if result.FinishRaw != "" {
		return result.FinishRaw
	}
	return "other"
}

func openAIGatewayResponse(result *aidomain.ChatResponse) gin.H {
	message := gin.H{"role": "assistant", "content": result.Text}
	if result.Annotations != nil {
		message["annotations"] = result.Annotations
	}
	if result.Reasoning != "" {
		message["reasoning_content"] = result.Reasoning
	}
	if len(result.ToolCalls) > 0 {
		calls := make([]gin.H, 0, len(result.ToolCalls))
		for _, call := range result.ToolCalls {
			calls = append(calls, gin.H{
				"id": call.ID, "type": "function",
				"function": gin.H{"name": call.Name, "arguments": string(call.Arguments)},
			})
		}
		message["tool_calls"] = calls
	}
	id := result.ID
	if id == "" {
		id = "chatcmpl-" + uuid.NewString()
	}
	return gin.H{
		"id": id, "object": "chat.completion", "created": time.Now().Unix(),
		"model": result.Model,
		"choices": []gin.H{{
			"index": 0, "message": message,
			"finish_reason": openAIGatewayFinish(result),
		}},
		"usage": openAIGatewayUsage(result.Usage),
	}
}

// streamOpenAIGateway 把统一流事件翻回 Chat Completions 的 SSE chunk。
// 应用函数网关没有暂扣这一步：第一个增量或第一次心跳时开流。
func (h *Handler) streamOpenAIGateway(c *gin.Context, appID int64, request aidomain.ChatRequest) {
	streamOpenAIChat(c, request.Model, func(_ func(string), onEvent func(aidomain.StreamEvent) error) (*aidomain.ChatResponse, error) {
		return h.aiProvider.GatewayChatStream(c.Request.Context(), appID, request, onEvent)
	}, func(err error) (int, gin.H) { return aiGatewayErrorBody(aidomain.ProtocolOpenAI, err) })
}

// aiStreamRunner 发起一次流式调用：begin 在确定要开流时调用（用户中转在暂扣成功后，带上调用编号），
// 增量经 onEvent 交回，返回聚合好的结论。
type aiStreamRunner func(begin func(requestNo string), onEvent func(aidomain.StreamEvent) error) (*aidomain.ChatResponse, error)

// aiStreamErrorBody 一个错误在协议信封里的 HTTP 状态与响应体。还没开流时按普通错误响应回；
// 开流之后响应体原样作为 SSE 错误事件的数据（OpenAI：`data: {"error":…}`；Anthropic：`event: error`）。
type aiStreamErrorBody func(error) (int, gin.H)

// aiStreamErrorEvent 错误事件的数据：在 error 对象里补上 HTTP 状态，客户端据此判断能不能重试。
func aiStreamErrorEvent(status int, body gin.H) gin.H {
	if inner, ok := body["error"].(gin.H); ok {
		inner["status"] = status
	}
	return body
}

// streamOpenAIChat Chat Completions 的 SSE 写出：应用函数网关与用户中转共用。写出层见 ai_stream_writer.go。
//
// 流的契约（docs/ai-gateway.md「流式」）：
//   - 成功：增量块 → 带 finish_reason 的收尾块 → 用量块 → `data: [DONE]`；
//   - 开流之后失败：一个 `data: {"error":{…}}` 块，**不再**写 [DONE] —— 见到 [DONE] 的客户端
//     会把半截结果当成正常结束；
//   - 等待与停顿期间每 15 秒一行 `: ping` 注释。
func streamOpenAIChat(c *gin.Context, model string, run aiStreamRunner, errorBody aiStreamErrorBody) {
	stream := newAISSEStream(c, aiStreamPingOpenAI)
	defer stream.Close()

	id := "chatcmpl-" + uuid.NewString()
	created := time.Now().Unix()
	writeChunk := func(payload any) error {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		return stream.write([]byte("data: " + string(encoded) + "\n\n"))
	}
	chunk := func(delta gin.H, finish any) gin.H {
		return gin.H{
			"id": id, "object": "chat.completion.chunk", "created": created,
			"model":   model,
			"choices": []gin.H{{"index": 0, "delta": delta, "finish_reason": finish}},
		}
	}

	// 工具调用在 OpenAI chunk 里按 index 编号；统一事件里的 ToolIndex 是适配器给的序号，
	// 这里按出现顺序重新编成从 0 连续。按序号而不是按调用编号归组：上游不给编号时编号会撞。
	toolIndexes := map[int]int{}
	sentRole := false
	result, err := run(stream.Begin,
		func(event aidomain.StreamEvent) error {
			if !sentRole {
				sentRole = true
				if err := writeChunk(chunk(gin.H{"role": "assistant"}, nil)); err != nil {
					return err
				}
			}
			switch event.Type {
			case aidomain.StreamText:
				return writeChunk(chunk(gin.H{"content": event.Delta}, nil))
			case aidomain.StreamReasoning:
				return writeChunk(chunk(gin.H{"reasoning_content": event.Delta}, nil))
			case aidomain.StreamAnnotations:
				return writeChunk(chunk(gin.H{"annotations": event.Annotations}, nil))
			case aidomain.StreamToolStart:
				index := len(toolIndexes)
				toolIndexes[event.ToolIndex] = index
				return writeChunk(chunk(gin.H{"tool_calls": []gin.H{{
					"index": index, "id": event.ToolID, "type": "function",
					"function": gin.H{"name": event.ToolName, "arguments": ""},
				}}}, nil))
			case aidomain.StreamToolDelta:
				index, ok := toolIndexes[event.ToolIndex]
				if !ok {
					return nil
				}
				return writeChunk(chunk(gin.H{"tool_calls": []gin.H{{
					"index":    index,
					"function": gin.H{"arguments": event.Delta},
				}}}, nil))
			}
			return nil
		})
	// 上游结束了：先停心跳再写收尾帧，免得 [DONE] / message_stop 之后又冒出一行 ping。
	stream.Finish()
	if err != nil {
		status, body := errorBody(err)
		if stream.failBeforeStart(status, body) {
			return
		}
		// 流已经开了只能以错误块收尾，HTTP 状态改不了；不写 [DONE]。
		_ = writeChunk(aiStreamErrorEvent(status, body))
		return
	}
	_ = writeChunk(chunk(gin.H{}, openAIGatewayFinish(result)))
	// 请求没指定型号时（走通道默认型号）用量块报上游实际用的型号。
	finalModel := model
	if finalModel == "" {
		finalModel = result.Model
	}
	_ = writeChunk(gin.H{
		"id": id, "object": "chat.completion.chunk", "created": created,
		"model": finalModel, "choices": []gin.H{},
		"usage": openAIGatewayUsage(result.Usage),
	})
	_ = stream.write([]byte("data: [DONE]\n\n"))
}

// ═══════════════════════ Anthropic Messages 入站 ═══════════════════════

func openAIGatewayUsage(u aidomain.Usage) gin.H {
	return gin.H{"prompt_tokens": u.InputTokens, "completion_tokens": u.OutputTokens, "total_tokens": u.TotalTokens,
		"prompt_tokens_details": gin.H{"cached_tokens": u.CacheReadTokens, "cache_write_tokens": u.CacheWriteTokens}}
}

func anthropicGatewayUsage(u aidomain.Usage) gin.H {
	return gin.H{"input_tokens": max(0, u.InputTokens-u.CacheReadTokens-u.CacheWriteTokens), "output_tokens": u.OutputTokens,
		"cache_read_input_tokens": u.CacheReadTokens, "cache_creation_input_tokens": u.CacheWriteTokens}
}

type anthropicCacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl"`
}

type anthropicGatewayRequest struct {
	CacheControl *anthropicCacheControl `json:"cache_control"`
	Model        string                 `json:"model"`
	System       json.RawMessage        `json:"system"`
	Messages     []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	MaxTokens int `json:"max_tokens"`
	Tools     []struct {
		Name         string                 `json:"name"`
		Description  string                 `json:"description"`
		InputSchema  json.RawMessage        `json:"input_schema"`
		CacheControl *anthropicCacheControl `json:"cache_control"`
	} `json:"tools"`
	ToolChoice *struct {
		Type string `json:"type"`
	} `json:"tool_choice"`
	Temperature   *float64 `json:"temperature"`
	TopP          *float64 `json:"top_p"`
	StopSequences []string `json:"stop_sequences"`
	Stream        bool     `json:"stream"`
	// Thinking {type: enabled|disabled|adaptive, budget_tokens}；OutputConfig.Effort 是新版的强度写法。
	Thinking     *openAIGatewayThinking `json:"thinking"`
	OutputConfig *struct {
		Effort string `json:"effort"`
	} `json:"output_config"`
}

// AppAIMessages POST /api/apps/:appkey/ai/v1/messages
func (h *Handler) AppAIMessages(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	if !h.authenticateAIGateway(c, appID) {
		return
	}
	var req anthropicGatewayRequest
	if err := bindAIGatewayJSON(c, &req); err != nil {
		writeAIGatewayError(c, aidomain.ProtocolAnthropic,
			apperrors.New(40000, http.StatusBadRequest, "请求体不是合法的 Messages JSON："+err.Error()))
		return
	}
	request, err := anthropicGatewayToChatRequest(req)
	if err != nil {
		writeAIGatewayError(c, aidomain.ProtocolAnthropic, err)
		return
	}

	if !req.Stream {
		result, err := h.aiProvider.GatewayChat(c.Request.Context(), appID, request)
		if err != nil {
			writeAIGatewayError(c, aidomain.ProtocolAnthropic, err)
			return
		}
		c.JSON(http.StatusOK, anthropicGatewayResponse(result))
		return
	}
	h.streamAnthropicGateway(c, appID, request)
}

func anthropicGatewayToChatRequest(req anthropicGatewayRequest) (aidomain.ChatRequest, error) {
	var cacheErr error
	cacheTTL := func(control *anthropicCacheControl) string {
		if control == nil {
			return ""
		}
		if control.Type != "ephemeral" || (control.TTL != "" && control.TTL != "5m" && control.TTL != "1h") {
			cacheErr = apperrors.New(40000, http.StatusBadRequest, "缓存类型或有效期不受支持")
			return ""
		}
		if control.TTL == "" {
			return "5m"
		}
		return control.TTL
	}
	out := aidomain.ChatRequest{
		CacheTTL:    cacheTTL(req.CacheControl),
		Model:       strings.TrimSpace(req.Model),
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		Stop:        req.StopSequences,
	}
	// system 两种形状：字符串或 text 块数组。
	if len(req.System) > 0 {
		var text string
		if json.Unmarshal(req.System, &text) == nil {
			out.System = text
		} else {
			var blocks []struct {
				Type         string                 `json:"type"`
				Text         string                 `json:"text"`
				CacheControl *anthropicCacheControl `json:"cache_control"`
			}
			if json.Unmarshal(req.System, &blocks) == nil {
				var builder strings.Builder
				for _, block := range blocks {
					if block.Type == "text" {
						builder.WriteString(block.Text)
						out.SystemBlocks = append(out.SystemBlocks, aidomain.ContentPart{Type: aidomain.PartText, Text: block.Text, CacheTTL: cacheTTL(block.CacheControl)})
					}
				}
				out.System = builder.String()
			}
		}
	}
	for _, tool := range req.Tools {
		out.Tools = append(out.Tools, aidomain.Tool{
			Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema,
			CacheTTL: cacheTTL(tool.CacheControl),
		})
	}
	if req.ToolChoice != nil {
		switch req.ToolChoice.Type {
		case "none":
			out.ToolChoice = aidomain.ToolChoiceNone
		case "any", "tool":
			out.ToolChoice = aidomain.ToolChoiceRequired
		}
	}
	if len(req.Messages) == 0 {
		return out, apperrors.New(40000, http.StatusBadRequest, "messages 不能为空")
	}
	effort := ""
	if req.OutputConfig != nil {
		effort = req.OutputConfig.Effort
	}
	reasoning, err := gatewayReasoning(effort, req.Thinking)
	if err != nil {
		return out, err
	}
	out.Reasoning = reasoning

	type anthropicBlock struct {
		CacheControl *anthropicCacheControl `json:"cache_control"`
		Type         string                 `json:"type"`
		Text         string                 `json:"text"`
		Thinking     string                 `json:"thinking"`
		Signature    string                 `json:"signature"`
		Data         string                 `json:"data"`
		ID           string                 `json:"id"`
		Name         string                 `json:"name"`
		Input        json.RawMessage        `json:"input"`
		ToolUseID    string                 `json:"tool_use_id"`
		Content      json.RawMessage        `json:"content"`
		Source       struct {
			Type      string `json:"type"`
			URL       string `json:"url"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	blockText := func(raw json.RawMessage) string {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
		var blocks []anthropicBlock
		if json.Unmarshal(raw, &blocks) != nil {
			return ""
		}
		var builder strings.Builder
		for _, block := range blocks {
			if block.Type == "text" {
				builder.WriteString(block.Text)
			}
		}
		return builder.String()
	}

	for _, message := range req.Messages {
		var blocks []anthropicBlock
		var plain string
		if json.Unmarshal(message.Content, &plain) == nil {
			blocks = []anthropicBlock{{Type: "text", Text: plain}}
		} else if err := json.Unmarshal(message.Content, &blocks); err != nil {
			return out, apperrors.New(40000, http.StatusBadRequest, "消息 content 既不是字符串也不是块数组")
		}

		if message.Role == "assistant" {
			item := aidomain.ChatMessage{Role: aidomain.RoleAssistant}
			for _, block := range blocks {
				switch block.Type {
				case "text":
					if block.Text != "" {
						item.Content = append(item.Content, aidomain.ContentPart{Type: aidomain.PartText, Text: block.Text, CacheTTL: cacheTTL(block.CacheControl)})
					}
				case "tool_use":
					arguments := block.Input
					if len(arguments) == 0 {
						arguments = json.RawMessage("{}")
					}
					item.ToolCalls = append(item.ToolCalls, aidomain.ToolCall{
						ID: block.ID, Name: block.Name, Arguments: arguments, CacheTTL: cacheTTL(block.CacheControl),
					})
				case "thinking":
					item.Reasoning += block.Thinking
					// 没签名的思考块上游不认；留给签名回填去补。
					if block.Signature != "" {
						item.Thinking = append(item.Thinking, aidomain.ThinkingBlock{Text: block.Thinking, Signature: block.Signature})
					}
				case "redacted_thinking":
					if block.Data != "" {
						item.Thinking = append(item.Thinking, aidomain.ThinkingBlock{Redacted: block.Data})
					}
				}
			}
			out.Messages = append(out.Messages, item)
			continue
		}

		// user 消息：tool_result 拆成独立的 tool 消息，其余聚成一条 user。
		user := aidomain.ChatMessage{Role: aidomain.RoleUser}
		for _, block := range blocks {
			switch block.Type {
			case "tool_result":
				out.Messages = append(out.Messages, aidomain.ChatMessage{
					Role: aidomain.RoleTool, ToolCallID: block.ToolUseID,
					Content: []aidomain.ContentPart{{Type: aidomain.PartText, Text: blockText(block.Content), CacheTTL: cacheTTL(block.CacheControl)}},
				})
			case "image":
				imageURL := block.Source.URL
				if block.Source.Type == "base64" && block.Source.Data != "" {
					imageURL = "data:" + block.Source.MediaType + ";base64," + block.Source.Data
				}
				user.Content = append(user.Content, aidomain.ContentPart{Type: aidomain.PartImage, ImageURL: imageURL, CacheTTL: cacheTTL(block.CacheControl)})
			case "text":
				if block.Text != "" {
					user.Content = append(user.Content, aidomain.ContentPart{Type: aidomain.PartText, Text: block.Text, CacheTTL: cacheTTL(block.CacheControl)})
				}
			}
		}
		if len(user.Content) > 0 {
			out.Messages = append(out.Messages, user)
		}
	}
	if cacheErr != nil {
		return out, cacheErr
	}
	return out, nil
}

// anthropicGatewayFinish 对外的 stop_reason；与 openAIGatewayFinish 同一原则，不把认不出的原因冒充成 end_turn。
func anthropicGatewayFinish(result *aidomain.ChatResponse) string {
	switch result.FinishReason {
	case aidomain.FinishStop:
		return "end_turn"
	case aidomain.FinishLength:
		return "max_tokens"
	case aidomain.FinishToolCalls:
		return "tool_use"
	case aidomain.FinishFiltered:
		return "refusal"
	}
	if len(result.ToolCalls) > 0 {
		return "tool_use"
	}
	if result.FinishRaw != "" {
		return result.FinishRaw
	}
	return "other"
}

func anthropicGatewayResponse(result *aidomain.ChatResponse) gin.H {
	content := make([]gin.H, 0, 2+len(result.Thinking))
	switch {
	case len(result.Thinking) > 0:
		for _, block := range result.Thinking {
			if block.Redacted != "" {
				content = append(content, gin.H{"type": "redacted_thinking", "data": block.Redacted})
			} else {
				content = append(content, gin.H{"type": "thinking", "thinking": block.Text, "signature": block.Signature})
			}
		}
	case result.Reasoning != "":
		content = append(content, gin.H{"type": "thinking", "thinking": result.Reasoning, "signature": ""})
	}
	if result.Text != "" {
		content = append(content, gin.H{"type": "text", "text": result.Text})
	}
	for _, call := range result.ToolCalls {
		var input any = map[string]any{}
		_ = json.Unmarshal(call.Arguments, &input)
		content = append(content, gin.H{
			"type": "tool_use", "id": call.ID, "name": call.Name, "input": input,
		})
	}
	id := result.ID
	if id == "" {
		id = "msg_" + uuid.NewString()
	}
	return gin.H{
		"id": id, "type": "message", "role": "assistant",
		"model": result.Model, "content": content,
		"stop_reason": anthropicGatewayFinish(result), "stop_sequence": nil,
		"usage": anthropicGatewayUsage(result.Usage),
	}
}

// streamAnthropicGateway 把统一流事件翻回 Messages 的 SSE 事件序列。
func (h *Handler) streamAnthropicGateway(c *gin.Context, appID int64, request aidomain.ChatRequest) {
	streamAnthropicChat(c, request.Model, func(_ func(string), onEvent func(aidomain.StreamEvent) error) (*aidomain.ChatResponse, error) {
		return h.aiProvider.GatewayChatStream(c.Request.Context(), appID, request, onEvent)
	}, func(err error) (int, gin.H) { return aiGatewayErrorBody(aidomain.ProtocolAnthropic, err) })
}

// streamAnthropicChat Messages 的 SSE 写出：应用函数网关与用户中转共用。写出层见 ai_stream_writer.go。
// 开流之后失败以 `event: error` 收尾（不写 message_stop）；等待与停顿期间每 15 秒一个 `event: ping`。
func streamAnthropicChat(c *gin.Context, model string, run aiStreamRunner, errorBody aiStreamErrorBody) {
	stream := newAISSEStream(c, aiStreamPingAnthropic)
	defer stream.Close()

	id := "msg_" + uuid.NewString()
	writeEvent := func(event string, payload any) error {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		return stream.write([]byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, encoded)))
	}

	// Anthropic 流是按内容块组织的：进入新块前要关上一块。
	blockIndex := -1
	blockOpen := ""
	openTool := -1 // 当前打开的工具块对应的 ToolIndex
	closeBlock := func() error {
		if blockOpen == "" {
			return nil
		}
		blockOpen = ""
		return writeEvent("content_block_stop", gin.H{"type": "content_block_stop", "index": blockIndex})
	}
	openBlock := func(kind string, block gin.H) error {
		if blockOpen == kind && kind != "tool_use" {
			return nil
		}
		if err := closeBlock(); err != nil {
			return err
		}
		blockIndex++
		blockOpen = kind
		return writeEvent("content_block_start", gin.H{
			"type": "content_block_start", "index": blockIndex, "content_block": block,
		})
	}

	started := false
	var inputUsage aidomain.Usage
	ensureStart := func() error {
		if started {
			return nil
		}
		started = true
		return writeEvent("message_start", gin.H{
			"type": "message_start",
			"message": gin.H{
				"id": id, "type": "message", "role": "assistant", "model": model,
				"content": []gin.H{}, "stop_reason": nil, "stop_sequence": nil,
				"usage": anthropicGatewayUsage(inputUsage),
			},
		})
	}

	result, err := run(stream.Begin,
		func(event aidomain.StreamEvent) error {
			inputUsage = event.Usage
			if err := ensureStart(); err != nil {
				return err
			}
			switch event.Type {
			case aidomain.StreamText:
				if err := openBlock("text", gin.H{"type": "text", "text": ""}); err != nil {
					return err
				}
				return writeEvent("content_block_delta", gin.H{
					"type": "content_block_delta", "index": blockIndex,
					"delta": gin.H{"type": "text_delta", "text": event.Delta},
				})
			case aidomain.StreamReasoning:
				if err := openBlock("thinking", gin.H{"type": "thinking", "thinking": ""}); err != nil {
					return err
				}
				return writeEvent("content_block_delta", gin.H{
					"type": "content_block_delta", "index": blockIndex,
					"delta": gin.H{"type": "thinking_delta", "thinking": event.Delta},
				})
			case aidomain.StreamToolStart:
				openTool = event.ToolIndex
				return openBlock("tool_use", gin.H{
					"type": "tool_use", "id": event.ToolID, "name": event.ToolName, "input": gin.H{},
				})
			case aidomain.StreamToolDelta:
				// 内容块不能交错：只接当前打开的那个工具块的入参。
				if blockOpen != "tool_use" || event.ToolIndex != openTool {
					return nil
				}
				return writeEvent("content_block_delta", gin.H{
					"type": "content_block_delta", "index": blockIndex,
					"delta": gin.H{"type": "input_json_delta", "partial_json": event.Delta},
				})
			}
			return nil
		})
	// 上游结束了：先停心跳再写收尾帧，免得 [DONE] / message_stop 之后又冒出一行 ping。
	stream.Finish()
	if err != nil {
		status, body := errorBody(err)
		if stream.failBeforeStart(status, body) {
			return
		}
		_ = writeEvent("error", aiStreamErrorEvent(status, body))
		return
	}
	_ = ensureStart()
	_ = closeBlock()
	_ = writeEvent("message_delta", gin.H{
		"type":  "message_delta",
		"delta": gin.H{"stop_reason": anthropicGatewayFinish(result), "stop_sequence": nil},
		"usage": anthropicGatewayUsage(result.Usage),
	})
	_ = writeEvent("message_stop", gin.H{"type": "message_stop"})
}
