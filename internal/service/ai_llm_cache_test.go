package service

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	aidomain "aegis/internal/domain/ai"
	"google.golang.org/genai"
)

func TestAICacheSDKParameters(t *testing.T) {
	req := aidomain.ChatRequest{Model: "m", System: "rules", SystemBlocks: []aidomain.ContentPart{{Type: aidomain.PartText, Text: "rules", CacheTTL: "1h"}},
		Messages:       []aidomain.ChatMessage{aidomain.TextMessage(aidomain.RoleUser, "question")},
		PromptCacheKey: "prefix", PromptCacheRetention: "24h", CacheTTL: "5m"}
	req.Messages[0].Content[0].CacheTTL = "5m"
	raw, err := json.Marshal(buildAnthropicParams(req))
	if err != nil {
		t.Fatal(err)
	}
	type control struct {
		TTL string `json:"ttl"`
	}
	type block struct {
		Cache *control `json:"cache_control"`
	}
	var a struct {
		Cache    *control `json:"cache_control"`
		System   []block  `json:"system"`
		Messages []struct {
			Content []block `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &a); err != nil || a.Cache == nil || a.Cache.TTL != "5m" || a.System[0].Cache == nil || a.System[0].Cache.TTL != "1h" || a.Messages[0].Content[0].Cache == nil {
		t.Fatalf("Anthropic %s %v", raw, err)
	}
	raw, err = json.Marshal(buildOpenAIParams(req, aidomain.ProviderCustomOpenAI))
	if err != nil {
		t.Fatal(err)
	}
	var o struct {
		Key       string `json:"prompt_cache_key"`
		Retention string `json:"prompt_cache_retention"`
	}
	if err := json.Unmarshal(raw, &o); err != nil || o.Key != "prefix" || o.Retention != "24h" {
		t.Fatalf("OpenAI %s %v", raw, err)
	}
}

func TestAICacheStream(t *testing.T) {
	openai := sseServer(t, func(w http.ResponseWriter, flush func()) {
		_, _ = io.WriteString(w, openAIChunk(`{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}`))
		_, _ = io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[],"usage":{"prompt_tokens":15,"completion_tokens":5,"total_tokens":20,"prompt_tokens_details":{"cached_tokens":10,"cache_write_tokens":2}}}`+"\n\ndata: [DONE]\n\n")
	})
	anthropic := sseServer(t, func(w http.ResponseWriter, flush func()) {
		_, _ = io.WriteString(w, anthropicEvent("message_start", `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":10,"cache_creation_input_tokens":2,"output_tokens":0}}}`))
		_, _ = io.WriteString(w, anthropicEvent("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`))
		_, _ = io.WriteString(w, anthropicEvent("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`))
		_, _ = io.WriteString(w, anthropicEvent("content_block_stop", `{"type":"content_block_stop","index":0}`))
		_, _ = io.WriteString(w, anthropicEvent("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`))
		_, _ = io.WriteString(w, anthropicEvent("message_stop", `{"type":"message_stop"}`))
	})
	for provider, url := range map[string]string{aidomain.ProviderCustomOpenAI: openai.URL, aidomain.ProviderCustomAnthropic: anthropic.URL} {
		events, result, err := collectStream(t, newAILLMClient(nil), streamConfig(provider, url))
		if err != nil || result.Usage.InputTokens != 15 || result.Usage.OutputTokens != 5 || result.Usage.CacheReadTokens != 10 || result.Usage.CacheWriteTokens != 2 || len(events) == 0 {
			t.Fatalf("%s 用量 %+v %v", provider, result, err)
		}
	}
	result := &aidomain.ChatResponse{}
	for range 2 {
		aggregateGeminiChunk(result, &genai.GenerateContentResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 15, CachedContentTokenCount: 10, CandidatesTokenCount: 5}}, nil, nil, nil)
	}
	if result.Usage.InputTokens != 15 || result.Usage.CacheReadTokens != 10 || result.Usage.OutputTokens != 5 {
		t.Fatal(result.Usage)
	}
}
