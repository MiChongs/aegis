package httptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	authdomain "aegis/internal/domain/auth"
	pgrepo "aegis/internal/repository/postgres"
	"aegis/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func TestAIResponsesIntegration(t *testing.T) {
	dsn := os.Getenv("AEGIS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	resetRelayTestDatabase(t, ctx, pool)
	pg := pgrepo.New(pool)
	log := zap.NewNop()
	provider := service.NewAIProviderService(log, pg, "responses-test-master-key")
	gw := service.NewAIGatewayService(log, pg, nil, provider)
	defer gw.Stop()
	const appID = int64(32001)
	var user int64
	if _, err := pool.Exec(ctx, `INSERT INTO apps(id,name) VALUES ($1,'responses-test')`, appID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users(appid,account,enabled) VALUES($1,'response-user',TRUE) RETURNING id`, appID).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_wallets(user_id,appid,balance) VALUES($1,$2,100.00)`, user, appID); err != nil {
		t.Fatal(err)
	}
	var attempts, calls atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { attempts.Add(1); http.Error(w, "busy", 503) }))
	defer down.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer upstream-test" {
			t.Error("上游鉴权头错误")
		}
		if websocket.IsWebSocketUpgrade(r) {
			u := websocket.Upgrader{}
			conn, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			for i := 1; i <= 3; i++ {
				var fields map[string]json.RawMessage
				if err := conn.ReadJSON(&fields); err != nil {
					t.Error(err)
					return
				}
				if rawString(fields["type"]) != "response.create" || rawString(fields["model"]) != "native" || fields["stream"] != nil || (i == 2 && rawString(fields["previous_response_id"]) != "resp_ws1") {
					t.Error("上游连接未复用或请求字段错误")
				}
				if i == 3 && (rawString(fields["stream_id"]) != "fork" || rawString(fields["previous_response_id"]) != "resp_ws2") {
					t.Error("跨流续接参数错误")
				}
				raw := fmt.Sprintf(`{"type":"response.completed","stream_id":%q,"response":{"id":"resp_ws%d","model":"native","status":"completed","store":false,"output":[],"usage":{"input_tokens":10,"output_tokens":2}}}`, rawString(fields["stream_id"]), i)
				if err := conn.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
					t.Error(err)
					return
				}
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/v1/conversations") {
			if r.Method == "POST" {
				var params map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&params) != nil || params["model"] != nil {
					t.Error("会话请求参数错误")
				}
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/items"):
				fmt.Fprint(w, `{"object":"list","data":[{"id":"msg_1"}]}`)
			case strings.HasSuffix(r.URL.Path, "/items/msg_1") && r.Method == "GET":
				fmt.Fprint(w, `{"id":"msg_1","type":"message"}`)
			case r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/conv_1"):
				fmt.Fprint(w, `{"id":"conv_1","object":"conversation.deleted","deleted":true}`)
			default:
				fmt.Fprint(w, `{"id":"conv_1","object":"conversation","metadata":{}}`)
			}
			return
		}
		var payload map[string]json.RawMessage
		if r.Method == "POST" && !strings.HasSuffix(r.URL.Path, "/cancel") {
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
				return
			}
			if rawString(payload["model"]) != "native" {
				t.Errorf("上游模型 %s", payload["model"])
			}
		}
		input := rawString(payload["input"])
		id := strings.TrimPrefix(r.URL.Path, "/v1/responses/")
		switch r.URL.Path {
		case "/v1/responses":
			id = "resp_" + input
			switch input {
			case "upstream_auth":
				w.WriteHeader(401)
				fmt.Fprint(w, `{"error":{"message":"upstream-test"}}`)
				return
			case "no_usage":
				fmt.Fprint(w, `{"id":"resp_no_usage","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"reply"}]}]}`)
				return
			case "zero_usage":
				fmt.Fprint(w, `{"id":"resp_zero_usage","status":"completed","output":[],"usage":{"input_tokens":0,"output_tokens":0}}`)
				return
			case "failed":
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_failed\",\"status\":\"failed\",\"error\":{\"code\":\"server_error\"}}}\n\n")
				return
			}
			if input == "initial" {
				if string(payload["max_output_tokens"]) != "60" || rawString(payload["prompt_cache_key"]) != "cache" || !strings.Contains(string(payload["tools"]), "web_search") || !strings.Contains(string(payload["text"]), "json_schema") || !strings.Contains(string(payload["reasoning"]), "high") {
					t.Errorf("上游参数 %v", payload)
				}
			}
			if input == "next" && rawString(payload["previous_response_id"]) != "resp_initial" {
				t.Error("续轮参数丢失")
			}
			if input == "continued" && !strings.Contains(string(payload["conversation"]), "conv_1") {
				t.Error("会话参数丢失")
			}
			if string(payload["background"]) == "true" {
				fmt.Fprintf(w, `{"id":%q,"object":"response","model":"native","status":"queued","output":[]}`, id)
				return
			}
		case "/v1/responses/compact":
			fmt.Fprint(w, `{"id":"cmp_1","object":"response.compaction","output":[{"type":"compaction","encrypted_content":"opaque"}],"usage":{"input_tokens":19,"output_tokens":3,"total_tokens":22}}`)
			return
		case "/v1/responses/input_tokens":
			fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":123}`)
			return
		case "/v1/responses/resp_initial/input_items":
			if r.Method != "GET" || r.URL.Query().Get("after") != "item_1" || r.URL.Query().Get("limit") != "3" || r.URL.Query().Has("api-key") {
				t.Error("输入分页参数错误")
			}
			fmt.Fprint(w, `{"object":"list","data":[{"id":"input_1"}],"has_more":false}`)
			return
		case "/v1/responses/resp_cancel/cancel":
			if r.Method != "POST" {
				t.Error("取消方法错误")
			}
			fmt.Fprint(w, `{"id":"resp_cancel","object":"response","status":"cancelled","output":[]}`)
			return
		default:
			if r.Method == "DELETE" {
				fmt.Fprintf(w, `{"id":%q,"object":"response.deleted","deleted":true}`, id)
				return
			}
			if r.Method != "GET" {
				t.Errorf("未知操作 %s %s", r.Method, r.URL.Path)
			}
		}
		status := "completed"
		if input == "limited" {
			status = "incomplete"
		}
		result := fmt.Sprintf(`{"id":%q,"object":"response","model":"native","status":%q,"output":[{"id":"item_%s","type":"message","content":[{"type":"output_text","text":"答案","annotations":[{"type":"url_citation","url":"https://unit.invalid"}]}]}],"usage":{"input_tokens":1000,"input_tokens_details":{"cached_tokens":600,"cache_write_tokens":100},"output_tokens":200,"output_tokens_details":{"reasoning_tokens":70},"total_tokens":1200}}`, id, status, id)
		if string(payload["stream"]) == "true" || r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			if r.Method == "GET" && r.URL.Query().Get("starting_after") != "7" {
				t.Error("缺少续传序号")
			}
			fmt.Fprintf(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":%q,\"model\":\"native\",\"status\":\"in_progress\"}}\n\n", id)
			fmt.Fprint(w, "data: {\"type\":\"response.function_call_arguments.delta\",\"sequence_number\":8,\"delta\":\"abc\"}\n\n")
			if input == "cut" {
				return
			}
			fmt.Fprintf(w, "data: {\"type\":\"response.%s\",\"response\":%s,\"sequence_number\":9}\n\n", status, result)
			return
		}
		fmt.Fprint(w, result)
	}))
	defer up.Close()
	for i, url := range []string{down.URL, up.URL} {
		name, key, enabled, priority := fmt.Sprintf("channel%d", i), ai.ProviderCustomOpenAI, true, i+1
		if _, err := provider.Save(ctx, ai.ConfigMutation{AppID: appID, Name: &name, Provider: &key, Enabled: &enabled, Priority: &priority, Settings: map[string]string{ai.KeyBaseURL: url + "/v1"}, Secrets: map[string]string{ai.KeyAPIKey: "upstream-test"}}); err != nil {
			t.Fatal(err)
		}
	}
	settings := aigateway.DefaultSettings()
	settings.Enabled = true
	settings.Sources = []string{aigateway.SourceWallet}
	settings.WalletRate = decimal.RequireFromString("0.01")
	settings.RPM = 0
	if _, err := gw.SaveSettings(ctx, appID, settings, "test"); err != nil {
		t.Fatal(err)
	}
	read, write := decimal.NewFromInt(250), decimal.NewFromInt(1500)
	if _, err := gw.CreateModel(ctx, appID, aigateway.ModelInput{Model: "alias", UpstreamModel: "native", Kind: aigateway.KindChat, MaxOutputTokens: 60, RequestPrice: decimal.NewFromInt(1), InputPrice: decimal.NewFromInt(1000), OutputPrice: decimal.NewFromInt(2000), CacheReadPrice: &read, CacheWritePrice: &write}); err != nil {
		t.Fatal(err)
	}
	makeKey := func() string {
		k, err := gw.CreateKey(ctx, &authdomain.Session{AppID: appID, UserID: user}, aigateway.KeyInput{})
		if err != nil {
			t.Fatal(err)
		}
		return k.Secret
	}
	userKey, other := makeKey(), makeKey()
	h := &Handler{aiGateway: gw, aiProvider: provider, app: service.NewAppService(log, pg, nil), appFunction: service.NewAppFunctionService(log, pg, "responses-test-master-key")}
	appKey, err := h.appFunction.CreateKey(ctx, appID, "responses", nil)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	registerResponseRoutes(router.Group("/api/ai/v1"), h.AIRelayResponses)
	registerResponseRoutes(router.Group("/api/apps/:appkey/ai/v1"), h.AppAIResponses)
	server := httptest.NewServer(router)
	defer server.Close()
	request := func(key, method, path, body string, code int) (string, string) {
		t.Helper()
		base := "/api/ai/v1/responses"
		if key == appKey.Secret {
			base = "/api/apps/32001/ai/v1/responses"
		}
		if strings.HasPrefix(path, "/conversations") {
			base = strings.TrimSuffix(base, "/responses")
		}
		req, _ := http.NewRequest(method, server.URL+base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != code {
			t.Fatalf("%s %s 状态 %d %v %s", method, path, resp.StatusCode, err, data)
		}
		return resp.Header.Get("X-Aegis-Request-No"), string(data)
	}
	check := func(no, status string) *aigateway.Request {
		t.Helper()
		r, err := gw.GetRequest(ctx, appID, no)
		if err != nil || r.Status != status {
			t.Fatalf("调用 %s 状态应为 %s，得到 %+v %v", no, status, r, err)
		}
		return r
	}
	no, body := request(userKey, "POST", "", `{"model":"alias","input":"initial","max_output_tokens":90,"prompt_cache_key":"cache","tools":[{"type":"web_search"}],"reasoning":{"effort":"high"},"text":{"format":{"type":"json_schema"}}}`, 200)
	rec := check(no, "succeeded")
	if !strings.Contains(body, "url_citation") || strings.Contains(body, "native") || rec.InputTokens != 1000 || rec.CacheReadTokens != 600 || rec.CacheWriteTokens != 100 || rec.OutputTokens != 200 || !rec.Cost.Equal(decimal.NewFromInt(2)) || rec.UsageEstimated {
		t.Fatalf("响应或计费错误 %s %+v", body, rec)
	}
	before := attempts.Load()
	request(userKey, "GET", "/resp_initial/input_items?limit=3&after=item_1&api-key=ignore", "", 200)
	request(userKey, "POST", "/input_tokens", `{"model":"alias","input":[{"type":"item_reference","id":"input_1"}]}`, 200)
	request(other, "POST", "/input_tokens", `{"model":"alias","input":[{"type":"item_reference","id":"input_1"}]}`, 404)
	got, body := request(userKey, "GET", "/resp_initial", "", 200)
	if got != no || strings.Contains(body, "native") {
		t.Fatal("查询未沿用原编号或模型")
	}
	request(userKey, "POST", "", `{"model":"alias","previous_response_id":"resp_initial","input":"next"}`, 200)
	if attempts.Load() != before {
		t.Fatal("有状态请求切换了通道")
	}
	seen := calls.Load()
	request(other, "GET", "/resp_initial", "", 404)
	request(other, "POST", "", `{"model":"alias","previous_response_id":"resp_initial","input":"next"}`, 404)
	request(other, "POST", "", `{"model":"alias","input":[{"type":"item_reference","id":"item_resp_initial"}]}`, 404)
	request(appKey.Secret, "DELETE", "/resp_initial", "", 404)
	if calls.Load() != seen {
		t.Fatal("越权访问到达上游")
	}
	request(userKey, "POST", "/conversations", `{}`, 200)
	before = attempts.Load()
	seen = calls.Load()
	request(other, "GET", "/conversations/conv_1", "", 404)
	request(other, "POST", "", `{"model":"alias","conversation":"conv_1","input":"continued"}`, 404)
	request(userKey, "POST", "", `{"model":"alias","conversation":"conv_1","previous_response_id":"resp_initial"}`, 400)
	if calls.Load() != seen {
		t.Fatal("会话归属校验失败")
	}
	request(userKey, "POST", "", `{"model":"alias","conversation":{"id":"conv_1"},"input":"continued"}`, 200)
	request(userKey, "GET", "/conversations/conv_1", "", 200)
	request(userKey, "POST", "/conversations/conv_1", `{"metadata":{"label":"test"}}`, 200)
	request(userKey, "POST", "/conversations/conv_1/items", `{"items":[{"role":"user","content":"test"}]}`, 200)
	request(userKey, "GET", "/conversations/conv_1/items?limit=1", "", 200)
	request(userKey, "GET", "/conversations/conv_1/items/msg_1", "", 200)
	request(userKey, "POST", "/input_tokens", `{"model":"alias","input":[{"type":"item_reference","id":"msg_1"}]}`, 200)
	request(userKey, "DELETE", "/conversations/conv_1/items/msg_1", "", 200)
	request(userKey, "POST", "/input_tokens", `{"model":"alias","input":[{"type":"item_reference","id":"msg_1"}]}`, 404)
	request(userKey, "DELETE", "/conversations/conv_1", "", 200)
	request(userKey, "GET", "/conversations/conv_1", "", 404)
	if attempts.Load() != before {
		t.Fatal("会话未固定通道")
	}
	no, body = request(userKey, "POST", "", `{"model":"alias","input":"limited","stream":true}`, 200)
	if strings.Contains(body, "native") || !strings.Contains(body, "event: response.incomplete") || !strings.Contains(body, "function_call_arguments.delta") || strings.Contains(body, "[DONE]") {
		t.Fatal(body)
	}
	if check(no, "succeeded").CacheReadTokens != 600 {
		t.Fatal("流式缓存用量错误")
	}
	no, body = request(userKey, "POST", "", `{"model":"alias","input":"cut","stream":true}`, 200)
	if !strings.Contains(body, "event: error") || strings.Contains(body, "response.completed") {
		t.Fatal(body)
	}
	check(no, "failed")
	no, body = request(userKey, "POST", "", `{"model":"alias","input":"failed","stream":true}`, 200)
	if !strings.Contains(body, "event: response.failed") || strings.Contains(body, "event: error") {
		t.Fatal(body)
	}
	check(no, "failed")
	no, body = request(userKey, "POST", "", `{"model":"alias","input":"upstream_auth"}`, 502)
	if strings.Contains(body, "upstream-test") {
		t.Fatal("错误信息泄露通道鉴权详情")
	}
	check(no, "failed")
	no, _ = request(userKey, "POST", "", `{"model":"alias","input":"no_usage"}`, 200)
	if r := check(no, "succeeded"); !r.UsageEstimated || r.InputTokens == 0 || r.OutputTokens == 0 {
		t.Fatal("缺失用量时估算错误")
	}
	no, _ = request(userKey, "POST", "", `{"model":"alias","input":"zero_usage"}`, 200)
	if r := check(no, "succeeded"); r.UsageEstimated || r.InputTokens != 0 || r.OutputTokens != 0 {
		t.Fatal("已报告零用量时重复估算")
	}
	request(userKey, "POST", "", `{"model":"alias","input":"bg","background":true,"store":false}`, 400)
	no, _ = request(userKey, "POST", "/input_tokens", `{"model":"alias","input":"count"}`, 200)
	if !check(no, "succeeded").Cost.IsZero() {
		t.Fatal("计数产生了费用")
	}
	no, _ = request(userKey, "POST", "/compact", `{"model":"alias","input":[]}`, 200)
	if check(no, "succeeded").InputTokens != 19 {
		t.Fatal("压缩用量错误")
	}
	no, _ = request(userKey, "POST", "", `{"model":"alias","input":"bg","background":true}`, 200)
	check(no, "reserved")
	request(userKey, "DELETE", "/resp_bg", "", 409)
	if _, err := pool.Exec(ctx, "UPDATE ai_gateway_requests SET expires_at=NOW()-interval '1 minute' WHERE request_no=$1", no); err != nil {
		t.Fatal(err)
	}
	if n, err := gw.SweepExpiredHolds(ctx); err != nil || n != 0 {
		t.Fatalf("后台任务暂扣提前释放 %d %v", n, err)
	}
	request(userKey, "GET", "/resp_bg?stream=true&starting_after=7", "", 200)
	balance := func() string {
		t.Helper()
		var amount string
		if err := pool.QueryRow(ctx, "SELECT balance::text FROM user_wallets WHERE user_id=$1", user).Scan(&amount); err != nil {
			t.Fatal(err)
		}
		return amount
	}
	paid := balance()
	request(userKey, "GET", "/resp_bg", "", 200)
	if paid != balance() || check(no, "succeeded").TraceSummary.FinishReason != "completed" {
		t.Fatal("后台重复查询的账务或追踪状态错误")
	}
	if !check(no, "succeeded").Cost.Equal(decimal.NewFromInt(2)) {
		t.Fatal("后台结算错误")
	}
	no, _ = request(userKey, "POST", "", `{"model":"alias","input":"cancel","background":true}`, 200)
	request(userKey, "POST", "/resp_cancel/cancel", "", 200)
	check(no, "failed")
	request(userKey, "POST", "", `{"model":"alias","input":"private","store":false}`, 200)
	request(userKey, "GET", "/resp_private", "", 404)
	request(userKey, "DELETE", "/resp_initial", "", 200)
	request(userKey, "GET", "/resp_initial", "", 404)
	if no, _ = request(appKey.Secret, "POST", "", `{"model":"native","input":"app"}`, 200); no != "" {
		t.Fatal("应用网关产生用户费用")
	}
	request(appKey.Secret, "GET", "/resp_app", "", 200)
	request(userKey, "GET", "/resp_app", "", 404)
	t.Run("OpenAIGo", func(t *testing.T) {
		client := openai.NewClient(option.WithBaseURL(server.URL+"/api/ai/v1/"), option.WithAPIKey(userKey), option.WithMaxRetries(0))
		params := responses.ResponseNewParams{Model: "alias", Input: responses.ResponseNewParamsInputUnion{OfString: openai.String("sdk")}}
		reply, err := client.Responses.New(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		if reply.ID != "resp_sdk" || reply.OutputText() != "答案" || reply.Usage.InputTokensDetails.CachedTokens != 600 || reply.Usage.OutputTokensDetails.ReasoningTokens != 70 {
			t.Fatalf("SDK 解析错误 %s", reply.RawJSON())
		}
		params.Input.OfString = openai.String("sdk_stream")
		params.PreviousResponseID = openai.String(reply.ID)
		stream := client.Responses.NewStreaming(ctx, params)
		defer stream.Close()
		var events []string
		for stream.Next() {
			event := stream.Current()
			events = append(events, event.Type)
			if event.Type == "response.completed" && (event.Response.ID != "resp_sdk_stream" || event.Response.Model != "alias" || event.SequenceNumber != 9) {
				t.Fatal("SDK 终态格式错误")
			}
		}
		if err := stream.Err(); err != nil || strings.Join(events, ",") != "response.created,response.function_call_arguments.delta,response.completed" {
			t.Fatalf("SDK 流式事件 %v %v", events, err)
		}
	})
	t.Run("WebSocket", func(t *testing.T) {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/ai/v1/responses", http.Header{"Authorization": []string{"Bearer " + userKey}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(12 * time.Second))
		for i := 1; i <= 2; i++ {
			body := map[string]any{"type": "response.create", "stream_id": "main", "model": "alias", "input": "hello", "store": false}
			if i == 2 {
				body["previous_response_id"] = "resp_ws1"
			}
			if err := conn.WriteJSON(body); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 2; i++ {
			_, raw, err := conn.ReadMessage()
			if err != nil || !strings.Contains(string(raw), fmt.Sprintf("resp_ws%d", i)) || !strings.Contains(string(raw), `"stream_id":"main"`) || !strings.Contains(string(raw), `"model":"alias"`) {
				t.Fatalf("连接第 %d 轮 %s %v", i, raw, err)
			}
		}
		if err := conn.WriteJSON(map[string]any{"type": "response.create", "stream_id": "fork", "model": "alias", "previous_response_id": "resp_ws2", "input": "continue", "store": false}); err != nil {
			t.Fatal(err)
		}
		_, fork, err := conn.ReadMessage()
		if err != nil || !strings.Contains(string(fork), "resp_ws3") || !strings.Contains(string(fork), `"stream_id":"fork"`) {
			t.Fatalf("跨流续接失败 %s %v", fork, err)
		}
		request(userKey, "GET", "/resp_ws1", "", 404)
	})
	if attempts.Load() == 0 {
		t.Fatal("没有验证通道回退")
	}
	no, _ = request(userKey, "POST", "", `{"model":"alias","input":"poll","background":true}`, 200)
	if _, err := pool.Exec(ctx, "UPDATE ai_gateway_responses SET next_poll=now() WHERE pending"); err != nil {
		t.Fatal(err)
	}
	watch, cancel := context.WithCancel(ctx)
	defer cancel()
	gw.Start(watch)
	for limit := time.Now().Add(12 * time.Second); time.Now().Before(limit); {
		if r, err := gw.GetRequest(ctx, appID, no); err == nil && r.Status == "succeeded" {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("后台任务未自动结算")
}
