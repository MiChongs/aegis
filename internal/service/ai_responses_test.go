package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"github.com/openai/openai-go/v3/option"
)

func TestResponseEndpointClient(t *testing.T) {
	for _, tc := range []struct{ provider, base, path, auth, azure string }{
		{ai.ProviderCustomOpenAI, "/api/v1/chat/completions", "/api/v1/responses", "Bearer k", ""},
		{ai.ProviderOpenAI, "/v1/responses/", "/v1/responses", "Bearer k", ""},
		{ai.ProviderAzureOpenAI, "/openai/v1/responses", "/openai/v1/responses", "", "k"},
		{ai.ProviderAzureOpenAI, "", "/openai/v1/responses", "", "k"},
	} {
		t.Run(tc.provider+tc.base, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != tc.path || r.Header.Get("Authorization") != tc.auth || r.Header.Get("api-key") != tc.azure {
					t.Errorf("通道路径或鉴权错误 %s", r.URL.RequestURI())
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()
			cfg := streamConfig(tc.provider, server.URL+tc.base)
			client := newAILLMClient(nil).openAIEndpointClient(cfg, ai.ProviderMeta{Provider: tc.provider}, "custom", true)
			var out struct {
				OK bool `json:"ok"`
			}
			if err := client.Execute(context.Background(), http.MethodPost, "responses", nil, &out, option.WithRequestBody("application/json", []byte("{}"))); err != nil || !out.OK {
				t.Fatalf("请求失败 %v", err)
			}
		})
	}
}

func TestResponseValidation(t *testing.T) {
	turn := &responseTurn{in: AIResponseInput{Operation: aigateway.EndpointResponses}, route: aigateway.ResponseRoute{ID: "resp_1", Model: "alias"}}
	for _, raw := range []string{
		`null`,
		`{"id":"resp_2","status":"completed","output":[]}`,
		`{"id":"resp_1","status":"completed","output":{}}`,
		`{"id":"resp_1","status":"unknown"}`,
		`{"id":"resp_1","status":"completed","output":[],"usage":{"input_tokens":"bad"}}`,
	} {
		if _, _, err := turn.decodeObject([]byte(raw), ""); err == nil {
			t.Errorf("接受了无效响应 %s", raw)
		}
	}
	data, _, err := turn.decodeObject([]byte(`{"id":"resp_1","model":"native","status":"completed","output":[],"vendor":{"count":9007199254740993}}`), "")
	var obj struct {
		Model  string          `json:"model"`
		Vendor json.RawMessage `json:"vendor"`
	}
	if err != nil || json.Unmarshal(data, &obj) != nil || obj.Model != "alias" || string(obj.Vendor) != `{"count":9007199254740993}` {
		t.Fatalf("响应字段错误 %s %v", data, err)
	}
}
