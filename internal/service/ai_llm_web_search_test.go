package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	aidomain "aegis/internal/domain/ai"

	"github.com/tidwall/gjson"
)

func TestOpenAIWebSearchOptions(t *testing.T) {
	req := aidomain.ChatRequest{
		Model: "chat", Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, "今天的公告")},
		PromptCacheKey: "prefix", PromptCacheRetention: "24h",
		Reasoning: &aidomain.ReasoningConfig{Effort: aidomain.ReasoningHigh},
		Tools:     []aidomain.Tool{{Name: "lookup"}}, ToolChoice: aidomain.ToolChoiceRequired,
	}
	encode := func(provider string) gjson.Result {
		t.Helper()
		body, err := json.Marshal(buildOpenAIParams(req, provider))
		if err != nil {
			t.Fatal(err)
		}
		return gjson.ParseBytes(body)
	}
	if body := encode(aidomain.ProviderOpenAI); body.Get("web_search_options").Exists() {
		t.Fatalf("普通请求带上了搜索选项 %s", body.Raw)
	}
	req.WebSearchOptions = map[string]json.RawMessage{}
	for _, provider := range []string{aidomain.ProviderOpenAI, aidomain.ProviderCustomOpenAI, aidomain.ProviderAzureOpenAI, aidomain.ProviderOpenRouter, aidomain.ProviderQwen} {
		body := encode(provider)
		if body.Get("web_search_options").Raw != "{}" || body.Get("prompt_cache_key").Str != "prefix" ||
			body.Get("prompt_cache_retention").Str != "24h" || body.Get("tools.0.function.name").Str != "lookup" ||
			body.Get("tool_choice").Str != "required" {
			t.Fatalf("%s 搜索、缓存或工具参数缺失 %s", provider, body.Raw)
		}
	}
	const options = `{"search_context_size":"high","user_location":{"type":"approximate","approximate":{"country":"CN","city":"上海"}},"vendor":{"n":9007199254740993,"list":[false,0,null]}}`
	if err := json.Unmarshal([]byte(options), &req.WebSearchOptions); err != nil {
		t.Fatal(err)
	}
	for provider, want := range map[string]string{
		aidomain.ProviderCustomOpenAI: "reasoning_effort", aidomain.ProviderOpenRouter: "reasoning.effort",
		aidomain.ProviderDeepSeek: "thinking.type", aidomain.ProviderQwen: "thinking_budget",
	} {
		body := encode(provider)
		got := body.Get("web_search_options")
		if !body.Get(want).Exists() || got.Get("search_context_size").Str != "high" ||
			got.Get("user_location.approximate.city").Str != "上海" || got.Get("vendor.n").Raw != "9007199254740993" ||
			got.Get("vendor.list").Raw != "[false,0,null]" {
			t.Fatalf("%s 选项被改写 %s", provider, body.Raw)
		}
	}
	for _, native := range []any{buildAnthropicParams(req), buildGeminiConfig(req)} {
		body, err := json.Marshal(native)
		if err != nil || gjson.GetBytes(body, "web_search_options").Exists() || gjson.GetBytes(body, "webSearchOptions").Exists() {
			t.Fatalf("原生协议 %s %v", body, err)
		}
	}
}

func TestOpenAIWebSearchAnnotations(t *testing.T) {
	const first = `{"type":"url_citation","url_citation":{"start_index":0,"end_index":2,"title":"公告","url":"https://example.org/a?x=1&y=2","extra":false},"index":9007199254740993}`
	const last = `{"type":"source","source":{"rank":2,"url":"https://example.org/b"}}`
	const annotations = "[" + first + "," + last + "]"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"c","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"公告","reasoning_content":"思考","annotations":`+annotations+`},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	client := newAILLMClient(nil)
	req := aidomain.ChatRequest{Model: "m", Messages: []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, "查询")}, WebSearchOptions: map[string]json.RawMessage{}}
	result, err := client.Chat(context.Background(), streamConfig(aidomain.ProviderCustomOpenAI, upstream.URL), req)
	if err != nil || result.Text != "公告" || result.Reasoning != "思考" || len(result.Annotations) != 2 ||
		string(result.Annotations[0]) != first || string(result.Annotations[1]) != last {
		t.Fatalf("完整消息引用 %+v %v", result, err)
	}
	stream := sseServer(t, func(w http.ResponseWriter, flush func()) {
		_, _ = io.WriteString(w, openAIChunk(`{"index":0,"delta":{"reasoning":"思考","annotations":null}}`))
		_, _ = io.WriteString(w, openAIChunk(`{"index":0,"delta":{"content":"公","annotations":{"invalid":true}}}`))
		_, _ = io.WriteString(w, openAIChunk(`{"index":0,"delta":{"content":"告","annotations":[`+first+`]}}`))
		flush()
		_, _ = io.WriteString(w, openAIChunk(`{"index":0,"delta":{"annotations":[`+last+`]},"finish_reason":"stop"}`))
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	events, final, err := collectStream(t, client, streamConfig(aidomain.ProviderCustomOpenAI, stream.URL))
	if err != nil || final.Text != "公告" || final.Reasoning != "思考" || len(final.Annotations) != 2 || string(final.Annotations[0]) != first || string(final.Annotations[1]) != last {
		t.Fatalf("聚合引用 %+v %v", final, err)
	}
	if len(events) != 5 || events[0].Type != aidomain.StreamReasoning || events[3].Type != aidomain.StreamAnnotations || events[4].Type != aidomain.StreamAnnotations ||
		len(events[3].Annotations) != 1 || string(events[3].Annotations[0]) != first || len(events[4].Annotations) != 1 || string(events[4].Annotations[0]) != last {
		t.Fatalf("引用增量 %+v", events)
	}
}
