package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/ssestream"
)

const responseByteLimit = 64 << 20

func (s *AIGatewayService) dispatchResponse(ctx context.Context, t *responseTurn) (*AIResponseResult, error) {
	d := &t.route
	chain, err := s.ai.openAIChannels(ctx, d.AppID, d.ConfigID, d.Upstream)
	if err != nil {
		return nil, err
	}
	trace := aiTraceFrom(ctx)
	for i := range chain {
		channel := &chain[i]
		if d.ConfigID != 0 && t.source == nil && d.Upstream != "" && (t.model == nil || t.model.ConfigID == 0) && !channel.Config.HasModel(d.Upstream) {
			return nil, invalidResponseRequest("原通道未提供所选模型")
		}
		t.channel = channel
		trace.beginAttempt(channel, d.Upstream)
		out, attemptErr := runAIProviderAttempt(ctx, s.ai, channel.Config, func(attempt context.Context) (*AIResponseResult, error) {
			if t.in.Socket != nil {
				return s.socketResponse(attempt, t)
			}
			return s.executeResponse(attempt, t)
		})
		trace.endAttempt(ctx, attemptErr)
		if attemptErr == nil {
			return out, nil
		}
		err = attemptErr
		// 已收到上游成功响应时，不再重发可能产生费用的请求。
		if t.sent || ctx.Err() != nil || t.source != nil {
			break
		}
		var up *aiUpstreamError
		if !aiChannelLimited(err) && (!errors.As(err, &up) || !up.Retryable) {
			break
		}
	}
	var up *aiUpstreamError
	if errors.As(err, &up) {
		switch up.Status {
		case 400, 413, 422:
			return nil, aiGatewayError(40223, up.Status, up.Message)
		case 429:
			return nil, aiGatewayError(40211, 429, "上游请求频率已达上限")
		default:
			return nil, responseInternalError()
		}
	}
	return nil, err
}

func (t *responseTurn) request() (string, string, []byte, error) {
	method, path := http.MethodPost, "responses"
	switch t.in.Operation {
	case ResponseConversation:
		return t.conversationRequest()
	case ResponseRetrieve:
		return http.MethodGet, path + "/" + t.route.ID, nil, nil
	case ResponseCancel:
		return method, path + "/" + t.route.ID + "/cancel", []byte("{}"), nil
	case ResponseDelete:
		return http.MethodDelete, path + "/" + t.route.ID, nil, nil
	case ResponseInputs:
		return http.MethodGet, path + "/" + t.route.ID + "/input_items", nil, nil
	case aigateway.EndpointCompact:
		path += "/compact"
	case aigateway.EndpointInputTokens:
		path += "/input_tokens"
	}
	body := maps.Clone(t.in.Body)
	if t.in.Socket != nil {
		delete(body, "stream")
		delete(body, "background")
		body["type"] = json.RawMessage(`"response.create"`)
	}
	body["model"], _ = json.Marshal(t.route.Upstream)
	if t.maxOutput > 0 && t.in.Operation == aigateway.EndpointResponses {
		body["max_output_tokens"], _ = json.Marshal(t.maxOutput)
	}
	raw, err := json.Marshal(body)
	return method, path, raw, err
}

func (s *AIGatewayService) executeResponse(ctx context.Context, t *responseTurn) (*AIResponseResult, error) {
	ch := t.channel
	client := s.ai.client.openAIEndpointClient(ch.Config, ch.Meta, t.route.Upstream, true)
	method, path, body, err := t.request()
	if err != nil {
		return nil, invalidResponseRequest("请求格式无效")
	}
	var res *http.Response
	opts := []option.RequestOption{option.WithResponseBodyInto(&res)}
	if body != nil {
		opts = append(opts, option.WithRequestBody("application/json", body))
	}
	if t.stream {
		opts = append(opts, option.WithHeader("Accept", "text/event-stream"))
	}
	for key, values := range t.in.Query {
		if key == "stream" && t.in.Operation != ResponseRetrieve {
			continue
		}
		switch key {
		case "include", "include[]", "after", "before", "order", "limit", "stream", "starting_after", "include_obfuscation":
		default:
			continue
		}
		for _, val := range values {
			opts = append(opts, option.WithQueryAdd(key, val))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, aiPassthroughTimeout)
	defer cancel()
	if err := client.Execute(ctx, method, path, nil, nil, opts...); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var up *aiUpstreamError
		if errors.As(err, &up) {
			if t.source != nil && up.Status == 404 {
				return nil, missingResponse()
			}
			return nil, up
		}
		return nil, &aiUpstreamError{Provider: ch.Meta.Provider, Message: "无法连接上游 AI 服务", Retryable: true}
	}
	if res == nil || res.Body == nil {
		return nil, responseInternalError()
	}
	defer res.Body.Close()
	t.sent = true
	if t.stream {
		if !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
			return nil, responseInternalError()
		}
		return s.consumeResponseStream(ctx, t, res)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, responseByteLimit+1))
	if err != nil || len(raw) > responseByteLimit {
		return nil, responseInternalError()
	}
	result := &AIResponseResult{Status: res.StatusCode, Body: raw}
	if res.StatusCode == 204 && method == http.MethodDelete {
		return result, nil
	}
	if !json.Valid(raw) {
		return nil, responseInternalError()
	}
	switch t.in.Operation {
	case ResponseConversation:
		return result, nil
	case ResponseInputs:
		var list struct {
			Data []json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &list) != nil || list.Data == nil {
			return nil, responseInternalError()
		}
		if err := s.pg.UpdateAIResponseItems(ctx, &t.route, responseItemIDs(list.Data), ""); err != nil {
			return nil, responseInternalError()
		}
	case ResponseDelete:
		var deletion struct {
			ID      string `json:"id"`
			Deleted bool   `json:"deleted"`
		}
		if json.Unmarshal(raw, &deletion) != nil || !deletion.Deleted || deletion.ID != t.route.ID {
			return nil, responseInternalError()
		}
	case aigateway.EndpointInputTokens:
		var count struct {
			Tokens *int64 `json:"input_tokens"`
		}
		if json.Unmarshal(raw, &count) != nil || count.Tokens == nil || *count.Tokens < 0 {
			return nil, responseInternalError()
		}
		t.final = &responseObject{Status: "completed"}
	default:
		data, obj, err := t.decodeObject(raw, "")
		if err != nil {
			return nil, err
		}
		result.Body = data
		t.final = obj
	}
	return result, nil
}

type responseObject struct {
	ID       string                  `json:"id"`
	Status   string                  `json:"status"`
	Object   string                  `json:"object"`
	Output   json.RawMessage         `json:"output"`
	Usage    aigateway.ResponseUsage `json:"usage"`
	hasUsage bool
	Store    *bool `json:"store"`
}

func (o *responseObject) waiting() bool { return o.Status == "in_progress" || o.Status == "queued" }
func (o *responseObject) failed() bool {
	return o.Status == "failed" || o.Status == "cancelled" || o.Status == "canceled"
}

func (t *responseTurn) decodeObject(raw []byte, event string) ([]byte, *responseObject, error) {
	var obj responseObject
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil || !responseIDPattern.MatchString(obj.ID) {
		return nil, nil, responseInternalError()
	}
	if t.route.ID != "" && obj.ID != t.route.ID {
		return nil, nil, responseInternalError()
	}
	var usage map[string]json.RawMessage
	if json.Unmarshal(fields["usage"], &usage) == nil {
		for _, key := range []string{"input_tokens", "output_tokens", "total_tokens"} {
			if v := usage[key]; len(v) > 0 && string(v) != "null" {
				obj.hasUsage = true
				break
			}
		}
	}
	if t.in.Operation == aigateway.EndpointCompact {
		if len(obj.Output) == 0 || obj.Output[0] != '[' {
			return nil, nil, responseInternalError()
		}
		obj.Status = "completed"
	}
	if obj.Status == "" && event != "" {
		obj.Status = strings.TrimPrefix(event, "response.")
	}
	if obj.Status == "" && len(obj.Output) > 0 && obj.Output[0] == '[' {
		obj.Status = "completed"
	}
	if obj.Status == "created" {
		obj.Status = "in_progress"
	}
	if !obj.waiting() && !obj.failed() && obj.Status != "completed" && obj.Status != "incomplete" {
		return nil, nil, responseInternalError()
	}
	if (obj.Status == "completed" || obj.Status == "incomplete") && (len(obj.Output) == 0 || obj.Output[0] != '[') {
		return nil, nil, responseInternalError()
	}
	if obj.Store != nil && !*obj.Store {
		t.store = false
	}
	t.route.ID = obj.ID
	if _, ok := fields["model"]; ok {
		fields["model"], _ = json.Marshal(t.route.Model)
	}
	out, err := json.Marshal(fields)
	return out, &obj, err
}

var eventNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,160}$`)

func (s *AIGatewayService) consumeResponseStream(ctx context.Context, t *responseTurn, res *http.Response) (*AIResponseResult, error) {
	decoder := ssestream.NewDecoder(res)
	return s.consumeResponseEvents(ctx, t, func() (ssestream.Event, bool) {
		if !decoder.Next() {
			return ssestream.Event{}, false
		}
		return decoder.Event(), true
	})
}

func (s *AIGatewayService) consumeResponseEvents(ctx context.Context, t *responseTurn, next func() (ssestream.Event, bool)) (*AIResponseResult, error) {
	for {
		ev, ok := next()
		if !ok {
			break
		}
		raw := bytes.TrimSpace(ev.Data)
		if bytes.Equal(raw, []byte("[DONE]")) {
			break
		}
		var fields map[string]json.RawMessage
		var header struct {
			Type  string          `json:"type"`
			Delta json.RawMessage `json:"delta"`
		}
		if json.Unmarshal(raw, &header) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, responseInternalError()
		}
		if header.Type == "" {
			header.Type = ev.Type
			fields["type"], _ = json.Marshal(ev.Type)
		}
		if !eventNamePattern.MatchString(header.Type) {
			return nil, responseInternalError()
		}
		if header.Type == "error" {
			return nil, responseInternalError()
		}
		if _, ok := fields["model"]; ok {
			fields["model"], _ = json.Marshal(t.route.Model)
		}
		terminal := false
		switch header.Type {
		case "response.completed", "response.incomplete", "response.failed", "response.cancelled", "response.canceled":
			terminal = true
		}
		if r := fields["response"]; len(r) > 0 && r[0] == '{' {
			clean, obj, err := t.decodeObject(r, header.Type)
			if err != nil {
				return nil, err
			}
			fields["response"] = clean
			if m := obj.Usage.Meters(); m.InputTokens > 0 {
				t.usage = m
			}
			if terminal {
				if obj.waiting() || obj.Status != strings.TrimPrefix(header.Type, "response.") {
					return nil, responseInternalError()
				}
				t.final = obj
			} else if t.background && t.source == nil && !t.registered {
				if err := s.rememberResponse(ctx, t, obj, true); err != nil {
					return nil, err
				}
			}
		}
		if terminal && t.final == nil {
			return nil, responseInternalError()
		}
		if strings.HasSuffix(header.Type, ".delta") && len(header.Delta) > 0 {
			var text string
			if json.Unmarshal(header.Delta, &text) == nil && text != "" {
				t.delivered += int64(len(text))
				if t.call != nil {
					t.call.observeStream(ai.StreamEvent{Delta: text})
				}
			}
		}
		data, err := json.Marshal(fields)
		if err != nil {
			return nil, responseInternalError()
		}
		if terminal {
			// 调用方收到终态时，暂扣及响应索引必须已完成更新。
			return &AIResponseResult{Body: data, Status: http.StatusOK}, nil
		}
		if err := t.in.OnEvent(header.Type, data); err != nil {
			t.clientGone = true
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, responseInternalError()
}
