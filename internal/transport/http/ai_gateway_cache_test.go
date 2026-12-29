package httptransport

import (
	"encoding/json"
	"testing"

	aidomain "aegis/internal/domain/ai"
)

func TestAICacheGatewayProtocols(t *testing.T) {
	var req anthropicGatewayRequest
	if err := json.Unmarshal([]byte(`{
 "model":"chat","cache_control":{"type":"ephemeral"},
 "system":[{"type":"text","text":"rules","cache_control":{"type":"ephemeral","ttl":"1h"}}],
 "tools":[{"name":"search","input_schema":{"type":"object"},"cache_control":{"type":"ephemeral"}}],
 "messages":[{"role":"user","content":[{"type":"text","text":"question","cache_control":{"type":"ephemeral"}}]}]
 }`), &req); err != nil {
		t.Fatal(err)
	}
	chat, err := anthropicGatewayToChatRequest(req)
	if err != nil || chat.CacheTTL != "5m" || chat.System != "rules" || chat.SystemBlocks[0].CacheTTL != "1h" || chat.Tools[0].CacheTTL != "5m" || chat.Messages[0].Content[0].CacheTTL != "5m" {
		t.Fatalf("%+v %v", chat, err)
	}
	req.CacheControl.TTL = "invalid"
	if _, err := anthropicGatewayToChatRequest(req); err == nil {
		t.Fatal("接受了错误的缓存有效期")
	}
	var openai openAIGatewayRequest
	if err := json.Unmarshal([]byte(`{"model":"chat","prompt_cache_key":"shared-prefix","prompt_cache_retention":"24h","messages":[{"role":"user","content":"ok"}]}`), &openai); err != nil {
		t.Fatal(err)
	}
	chat, err = openAIGatewayToChatRequest(openai)
	if err != nil || chat.PromptCacheKey != "shared-prefix" || chat.PromptCacheRetention != "24h" {
		t.Fatalf("%+v %v", chat, err)
	}
	u := aidomain.Usage{InputTokens: 15, OutputTokens: 5, TotalTokens: 20, CacheReadTokens: 10, CacheWriteTokens: 2}
	a := anthropicGatewayUsage(u)
	if a["input_tokens"] != int64(3) || a["cache_read_input_tokens"] != int64(10) || a["cache_creation_input_tokens"] != int64(2) {
		t.Fatal(a)
	}
	o := openAIGatewayUsage(u)
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var details aidomain.OpenAICacheUsage
	if err := json.Unmarshal(data, &details); err != nil {
		t.Fatal(err)
	}
	if o["prompt_tokens"] != int64(15) || details.Prompt.Cached != 10 || details.Prompt.Write != 2 {
		t.Fatal(o)
	}
}
