package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"aegis/internal/domain/aigateway"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"github.com/google/uuid"
)

// 两种网关共用 Responses 协议，函数调用密钥仅在应用作用域内使用。
type AIResponseInput struct {
	Principal            *AIGatewayPrincipal
	AppID, FunctionKeyID int64
	Operation            string
	ID                   string
	ConversationMethod   string
	Items                bool
	ItemID               string
	Body                 map[string]json.RawMessage
	Query                url.Values
	IdempotencyKey       string
	RequestBytes         int64
	OnReserved           func(string)
	OnEvent              func(string, []byte) error
	Socket               *AIResponseSocket
	StreamID             string
}

const (
	ResponseRetrieve     = "retrieve"
	ResponseCancel       = "cancel"
	ResponseDelete       = "delete"
	ResponseInputs       = "input_items"
	ResponseConversation = "conversations"
)

type AIResponseResult struct {
	Body   []byte
	Status int
}

type responseTurn struct {
	in                           AIResponseInput
	route                        aigateway.ResponseRoute
	source                       *aigateway.ResponseRoute
	conversation                 *aigateway.ResponseRoute
	model                        *aigateway.Model
	channel                      *resolvedChannel
	call                         *aiGatewayCall
	started                      time.Time
	stream, background, store    bool
	maxOutput                    int
	delivered                    int64
	sent, clientGone, registered bool
	final                        *responseObject
	usage                        aigateway.Meters
	peer                         *responsePeer
}

var responseIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func invalidResponseRequest(message string) error {
	return aiGatewayError(40223, http.StatusBadRequest, message)
}
func missingResponse() error {
	return aiGatewayError(40217, http.StatusNotFound, "响应不存在或已过期")
}
func responseInternalError() error {
	return apperrors.NewPublic(50201, 502, "AI 服务暂时不可用，请稍后重试")
}

func (s *AIGatewayService) ownedResponse(ctx context.Context, t *responseTurn, id string, item bool) (*aigateway.ResponseRoute, error) {
	if !responseIDPattern.MatchString(id) {
		return nil, invalidResponseRequest("响应或条目编号不正确")
	}
	if socket := t.in.Socket; !item && socket != nil {
		if last := socket.previous(t.route.ResponseOwner, id); last != nil {
			if p := t.in.Principal; p != nil && p.Key != nil && !p.Key.AllowsModel(last.Model) {
				return nil, missingResponse()
			}
			return last, nil
		}
	}
	route, err := s.pg.AIResponseRoute(ctx, t.route.ResponseOwner, id, item)
	if errors.Is(err, pgrepo.ErrAIGatewayRequestNotFound) {
		return nil, missingResponse()
	}
	if err != nil {
		return nil, responseInternalError()
	}
	if p := t.in.Principal; p != nil && p.Key != nil && !p.Key.AllowsModel(route.Model) {
		return nil, missingResponse()
	}
	return route, nil
}

func (s *AIGatewayService) prepareResponse(ctx context.Context, in AIResponseInput) (*responseTurn, error) {
	t := &responseTurn{in: in, started: time.Now(), store: true}
	d := &t.route
	if p := in.Principal; p != nil {
		d.AppID, d.UserID = p.AppID, p.UserID
		if p.Key != nil {
			d.CredentialID = p.Key.ID
		}
	} else {
		if in.AppID <= 0 || in.FunctionKeyID <= 0 {
			return nil, missingResponse()
		}
		d.AppID, d.CredentialID = in.AppID, in.FunctionKeyID
	}
	switch in.Operation {
	case ResponseConversation:
		return s.prepareConversation(ctx, t)
	case ResponseRetrieve, ResponseCancel, ResponseDelete, ResponseInputs:
		route, err := s.ownedResponse(ctx, t, in.ID, false)
		if err != nil {
			return nil, err
		}
		t.source = route
		t.route = *route
		if route.Pending {
			t.started = route.CreatedAt
		}
		if in.Operation == ResponseDelete && route.Pending {
			return nil, aiGatewayError(40213, 409, "请先取消正在生成的响应")
		}
		if in.Operation == ResponseRetrieve {
			switch in.Query.Get("stream") {
			case "true", "1":
				t.stream = true
			case "false", "0", "":
			default:
				return nil, invalidResponseRequest("stream 参数无效")
			}
		}
		return t, nil
	case aigateway.EndpointResponses, aigateway.EndpointCompact, aigateway.EndpointInputTokens:
	default:
		return nil, invalidResponseRequest("不支持的响应操作")
	}
	var name, previous string
	for key, target := range map[string]any{"model": &name, "previous_response_id": &previous, "stream": &t.stream, "background": &t.background, "store": &t.store, "max_output_tokens": &t.maxOutput} {
		if raw := in.Body[key]; raw != nil && json.Unmarshal(raw, target) != nil {
			return nil, invalidResponseRequest(key + " 参数无效")
		}
	}
	if t.maxOutput < 0 || (t.maxOutput == 0 && in.Body["max_output_tokens"] != nil && string(in.Body["max_output_tokens"]) != "null") {
		return nil, invalidResponseRequest("max_output_tokens 必须为正数")
	}
	if in.Operation != aigateway.EndpointResponses && (t.stream || t.background) {
		return nil, invalidResponseRequest("此接口只支持同步请求")
	}
	if t.background && !t.store {
		return nil, invalidResponseRequest("后台生成需要开启 store")
	}
	if raw := in.Body["conversation"]; raw != nil && string(raw) != "null" {
		if previous != "" {
			return nil, invalidResponseRequest("conversation 与 previous_response_id 只能指定其中一个")
		}
		var ref struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &ref.ID) != nil && json.Unmarshal(raw, &ref) != nil {
			return nil, invalidResponseRequest("会话编号无效")
		}
		parent, err := s.ownedConversation(ctx, t, ref.ID)
		if err != nil {
			return nil, err
		}
		t.conversation = parent
		d.ConfigID, d.InputEstimate = parent.ConfigID, parent.ContextTokens
		if name == "" {
			name = parent.Model
		}
	}
	if previous != "" {
		parent, err := s.ownedResponse(ctx, t, previous, false)
		if err != nil {
			return nil, err
		}
		d.ConfigID = parent.ConfigID
		d.InputEstimate = parent.ContextTokens
		if name == "" {
			name = parent.Model
		}
	}
	if err := s.checkResponseItems(ctx, t, in.Body["input"]); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, invalidResponseRequest("缺少 model 字段")
	}
	d.Model, d.Upstream = name, name
	for _, k := range []string{"input", "instructions", "tools", "text", "prompt"} {
		d.InputEstimate += aigateway.EstimateResponseTokens(in.Body[k])
	}
	if in.Principal != nil {
		m, err := s.resolveModel(ctx, in.Principal, name, in.Operation)
		if err != nil {
			return nil, err
		}
		if m.ConfigID > 0 && d.ConfigID > 0 && m.ConfigID != d.ConfigID {
			return nil, invalidResponseRequest("该模型与已有响应的通道不同")
		}
		if m.ConfigID > 0 {
			d.ConfigID = m.ConfigID
		}
		d.Upstream = m.Upstream()
		t.model = m
		if in.Operation == aigateway.EndpointInputTokens {
			// 计数的结果是预计的用量，不能作为已经消耗的用量扣费。
			m.Price = aigateway.Price{Free: true}
		}
		if in.Operation == aigateway.EndpointResponses && m.MaxOutputTokens > 0 && (t.maxOutput <= 0 || t.maxOutput > m.MaxOutputTokens) {
			t.maxOutput = m.MaxOutputTokens
		}
	}
	return t, nil
}

func (s *AIGatewayService) Responses(ctx context.Context, in AIResponseInput) (*AIResponseResult, error) {
	t, err := s.prepareResponse(ctx, in)
	if err != nil {
		return nil, err
	}
	if t.stream && in.OnEvent == nil {
		return nil, invalidResponseRequest("缺少流式输出处理器")
	}
	d := &t.route
	if in.Operation == ResponseConversation {
		ctx, done := s.inflight.track(ctx)
		defer done()
		result, err := s.dispatchResponse(ctx, t)
		if err != nil {
			return nil, err
		}
		return s.finishConversation(ctx, t, result)
	}
	if t.source == nil {
		d.RequestNo = uuid.NewString()
		if p := in.Principal; p != nil {
			output := t.maxOutput
			if output <= 0 {
				output = p.Settings.DefaultMaxTokens
			}
			estimate := aigateway.Meters{InputTokens: d.InputEstimate, OutputTokens: int64(output)}
			if in.Operation == aigateway.EndpointInputTokens {
				estimate = aigateway.Meters{}
			}
			reserved, err := s.reserve(ctx, p, t.model, in.Operation, t.stream, estimate, in.Operation == aigateway.EndpointResponses, in.IdempotencyKey)
			if err != nil {
				return nil, err
			}
			if reserved.ClampMaxTokens > 0 {
				t.maxOutput = reserved.ClampMaxTokens
			}
			d.RequestNo = reserved.RequestNo
			if in.OnReserved != nil {
				in.OnReserved(d.RequestNo)
			}
			opts := aigateway.SanitizeOptions{HideContent: p.Settings.RedactContent}
			var trace aigateway.TraceContent
			if opts.HideContent {
				trace = aigateway.TraceContent{"model": d.Model, "stream": t.stream, "background": t.background}
			} else {
				trace = aigateway.SanitizeMap(in.Body, opts)
			}
			ctx, t.call = s.beginCall(ctx, p, d.RequestNo, trace, in.RequestBytes)
		}
	} else if in.Principal != nil && in.OnReserved != nil {
		in.OnReserved(d.RequestNo)
	}
	ctx, done := s.inflight.track(ctx)
	defer done()
	result, err := s.dispatchResponse(ctx, t)
	return s.finishResponse(ctx, t, result, err)
}
