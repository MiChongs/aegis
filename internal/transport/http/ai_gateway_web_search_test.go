package httptransport

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	aidomain "aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"aegis/internal/service"

	"github.com/tidwall/gjson"
)

func TestOpenAIGatewayWebSearch(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"普通对话", "", "null"},
		{"未指定搜索选项", `"web_search_options":null,`, "null"},
		{"默认搜索", `"web_search_options":{},`, "{}"},
		{"搜索工具", `"tools":[{"type":"web_search"}],`, "{}"},
		{"搜索工具扩展", `"tools":[{"type":"web_search","extension":{"n":9007199254740993}}],`, `{"extension":{"n":9007199254740993}}`},
		{"搜索工具参数", `"tools":[{"type":"web_search","search_context_size":"low","user_location":{"type":"approximate","approximate":{"country":"CN"}}}],`, `{"search_context_size":"low","user_location":{"type":"approximate","approximate":{"country":"CN"}}}`},
		{"显式选项优先", `"web_search_options":{},"tools":[{"type":"web_search","search_context_size":"high"}],`, "{}"},
		{"兼容扩展", `"web_search_options":{"vendor":[false,9007199254740993,null]},`, `{"vendor":[false,9007199254740993,null]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request openAIGatewayRequest
			if err := json.Unmarshal([]byte(`{`+tc.fields+`"messages":[{"role":"user","content":"新闻"}]}`), &request); err != nil {
				t.Fatal(err)
			}
			out, err := openAIGatewayToChatRequest(request)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(out.WebSearchOptions)
			if err != nil || string(raw) != tc.want || len(out.Tools) != 0 {
				t.Fatalf("搜索选项 %s，工具 %+v，错误 %v", raw, out.Tools, err)
			}
		})
	}
	var mixed openAIGatewayRequest
	if err := json.Unmarshal([]byte(`{"tools":[{"type":"function","function":{"name":"before"}},{"type":"web_search"},{"type":"function","function":{"name":"after"}}],"messages":[{"role":"user","content":"搜索"}]}`), &mixed); err != nil {
		t.Fatal(err)
	}
	out, err := openAIGatewayToChatRequest(mixed)
	if err != nil || out.WebSearchOptions == nil || len(out.Tools) != 2 || out.Tools[0].Name != "before" || out.Tools[1].Name != "after" {
		t.Fatalf("工具顺序 %+v %v", out, err)
	}
	for _, bad := range []string{`true`, `"high"`, `[]`, `42`} {
		var request openAIGatewayRequest
		if json.Unmarshal([]byte(`{"web_search_options":`+bad+`}`), &request) == nil {
			t.Fatalf("接受了无效选项 %s", bad)
		}
	}
	plain, err := json.Marshal(openAIGatewayResponse(&aidomain.ChatResponse{Text: "Hello"}))
	if err != nil || gjson.GetBytes(plain, "choices.0.message.annotations").Exists() {
		t.Fatalf("普通对话响应 %s %v", plain, err)
	}
}

const relaySearchCitation = `[{"type":"url_citation","url_citation":{"url":"https://example.org/rates","title":"汇率公告","start_index":0,"end_index":2},"source_id":9007199254740993}]`

// 测试上游核对 SDK 实际写出的搜索参数，在最后一条流式增量中单独返回引用。
func serveRelayWebSearch(w http.ResponseWriter, options json.RawMessage, stream bool) {
	if (!stream && string(options) != "{}") || (stream && (gjson.GetBytes(options, "user_location.approximate.city").Str != "上海" ||
		gjson.GetBytes(options, "search_context_size").Str != "high" || gjson.GetBytes(options, "extension.id").Raw != "9007199254740993")) {
		http.Error(w, `{"error":{"message":"搜索选项与请求不一致"}}`, http.StatusBadRequest)
		return
	}
	const usage = `"usage":{"prompt_tokens":10,"prompt_tokens_details":{"cached_tokens":4},"completion_tokens":5,"total_tokens":15}`
	if !stream {
		_, _ = io.WriteString(w, `{"id":"s","object":"chat.completion","model":"up-search","choices":[{"index":0,"message":{"role":"assistant","content":"公告","annotations":`+relaySearchCitation+`},"finish_reason":"stop"}],`+usage+`}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, `data: {"id":"s","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"公告"}}]}

data: {"id":"s","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"annotations":`+relaySearchCitation+`},"finish_reason":"stop"}]}

data: {"id":"s","object":"chat.completion.chunk","choices":[],`+usage+`}

data: [DONE]

`)
}

func testRelayWebSearch(t *testing.T, gw *service.AIGatewayService, appID int64, send func(string) (*http.Response, []byte)) {
	t.Helper()
	const options = `{"search_context_size":"high","user_location":{"type":"approximate","approximate":{"country":"CN","city":"上海"}},"extension":{"id":9007199254740993}}`
	for _, stream := range []bool{false, true} {
		search := "{}"
		if stream {
			search = options
		}
		resp, body := send(fmt.Sprintf(`{"model":"search","web_search_options":%s,"messages":[{"role":"user","content":"今天的人民币对美元中间价是多少？附上来源"}],"stream":%t}`, search, stream))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTP %d %s", resp.StatusCode, body)
		}
		if stream {
			text := string(body)
			if strings.Count(text, `"annotations":`) != 1 || !strings.Contains(text, `"delta":{"annotations":`+relaySearchCitation+`}`) ||
				!strings.Contains(text, `"content":"公告"`) || !strings.Contains(text, `"cached_tokens":4`) ||
				!strings.HasSuffix(strings.TrimSpace(text), "data: [DONE]") {
				t.Fatalf("搜索增量或用量不完整 %s", text)
			}
		} else if gjson.GetBytes(body, "choices.0.message.annotations").Raw != relaySearchCitation ||
			gjson.GetBytes(body, "choices.0.message.content").Str != "公告" || gjson.GetBytes(body, "model").Str != "search" {
			t.Fatalf("搜索响应不完整 %s", body)
		}
		// 每次 2 额度，加上普通输入 6、缓存读取 4 和输出 5 个 token 的费用。
		rec, err := gw.GetRequest(t.Context(), appID, resp.Header.Get("X-Aegis-Request-No"))
		if err != nil {
			t.Fatal(err)
		}
		if rec.Status != aigateway.StatusSucceeded || rec.Charged.String() != "2.012" || rec.CacheReadTokens != 4 || rec.UsageEstimated ||
			rec.Trace == nil || rec.Trace.Request["webSearchRequested"] != true || rec.Trace.Response["annotationCount"] != float64(1) {
			t.Fatalf("搜索结算或追踪异常 %+v", rec)
		}
		if trace, err := json.Marshal(rec.Trace); err != nil || strings.Contains(string(trace), "上海") || strings.Contains(string(trace), "example.org/rates") {
			t.Fatalf("追踪额外保存了位置或引用 %s %v", trace, err)
		}
		t.Logf("流式=%t，输入 %d，缓存读取 %d，输出 %d，每次价格 %s，实际扣除 %s 额度", stream, rec.InputTokens, rec.CacheReadTokens, rec.OutputTokens, rec.Price.RequestPrice, rec.Charged)
	}
	rejected, _ := send(`{"model":"search","web_search_options":{"unsupported":true},"messages":[{"role":"user","content":"公告"}]}`)
	rec, err := gw.GetRequest(t.Context(), appID, rejected.Header.Get("X-Aegis-Request-No"))
	if err != nil || rejected.StatusCode != http.StatusBadRequest || rec.Status != aigateway.StatusFailed || !rec.Charged.IsZero() {
		t.Fatalf("上游拒绝搜索时的结算异常 HTTP %d %+v %v", rejected.StatusCode, rec, err)
	}
	resp, _ := send(`{"model":"search","web_search_options":[],"messages":[{"role":"user","content":"公告"}]}`)
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("X-Aegis-Request-No") != "" {
		t.Fatal("应在暂扣之前拒绝无效搜索选项")
	}
}
