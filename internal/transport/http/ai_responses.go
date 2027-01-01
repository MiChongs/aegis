package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"aegis/internal/service"
	apperrors "aegis/pkg/errors"
	"github.com/gin-gonic/gin"
)

func registerResponseRoutes(group *gin.RouterGroup, handle gin.HandlerFunc) {
	group.POST("/responses", handle)
	group.GET("/responses", handle)
	group.POST("/responses/compact", handle)
	group.POST("/responses/input_tokens", handle)
	group.GET("/responses/:responseId", handle)
	group.GET("/responses/:responseId/input_items", handle)
	group.POST("/responses/:responseId/cancel", handle)
	group.DELETE("/responses/:responseId", handle)
	group.POST("/conversations", handle)
	conv := group.Group("/conversations/:conversationId")
	conv.GET("", handle)
	conv.POST("", handle)
	conv.DELETE("", handle)
	conv.GET("/items", handle)
	conv.POST("/items", handle)
	conv.GET("/items/:itemId", handle)
	conv.DELETE("/items/:itemId", handle)
}

func (h *Handler) AIRelayResponses(c *gin.Context) {
	p, ok := h.aiRelayPrincipal(c, ai.ProtocolOpenAI)
	if !ok {
		return
	}
	h.serveResponses(c, service.AIResponseInput{Principal: p})
}

func (h *Handler) AppAIResponses(c *gin.Context) {
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	secret := strings.TrimSpace(c.GetHeader("X-Aegis-Function-Key"))
	if secret == "" {
		secret = aiRelayToken(c)
	}
	if secret == "" {
		writeAIRelayError(c, ai.ProtocolOpenAI, apperrors.New(40100, 401, "请提供应用调用凭据"))
		return
	}
	key, err := h.appFunction.AuthenticateKey(c.Request.Context(), appID, secret)
	if err != nil {
		writeAIRelayError(c, ai.ProtocolOpenAI, err)
		return
	}
	h.serveResponses(c, service.AIResponseInput{AppID: appID, FunctionKeyID: key.ID})
}

func responseOperation(c *gin.Context) string {
	switch {
	case c.Request.Method == http.MethodDelete:
		return service.ResponseDelete
	case strings.HasSuffix(c.FullPath(), "/input_items"):
		return service.ResponseInputs
	case strings.HasSuffix(c.FullPath(), "/cancel"):
		return service.ResponseCancel
	case strings.HasSuffix(c.FullPath(), "/compact"):
		return aigateway.EndpointCompact
	case strings.HasSuffix(c.FullPath(), "/input_tokens"):
		return aigateway.EndpointInputTokens
	case c.Request.Method == http.MethodGet:
		return service.ResponseRetrieve
	default:
		return aigateway.EndpointResponses
	}
}

func (h *Handler) serveResponses(c *gin.Context, in service.AIResponseInput) {
	if h.aiGateway == nil {
		writeAIRelayError(c, ai.ProtocolOpenAI, apperrors.NewPublic(40202, 503, "AI 服务未开启"))
		return
	}
	in.Operation = responseOperation(c)
	if c.Request.Method == http.MethodGet && strings.HasSuffix(c.FullPath(), "/responses") {
		h.responseWebSocket(c, in)
		return
	}
	in.ID = c.Param("responseId")
	if strings.Contains(c.FullPath(), "/conversations") {
		in.Operation = service.ResponseConversation
		in.ID = c.Param("conversationId")
		in.ConversationMethod = c.Request.Method
		in.Items = strings.Contains(c.FullPath(), "/items")
		in.ItemID = c.Param("itemId")
	}
	in.Query = c.Request.URL.Query()
	in.IdempotencyKey = aiRelayIdempotencyKey(c)
	in.RequestBytes = aiRelayRequestBytes(c)
	streaming := false
	if in.Operation == service.ResponseConversation && c.Request.ContentLength == 0 && c.Request.Method == http.MethodPost {
		in.Body = make(map[string]json.RawMessage)
	} else if c.Request.Method == http.MethodPost && in.Operation != service.ResponseCancel {
		body, ok := h.readAIRelayJSON(c, ai.ProtocolOpenAI)
		if !ok {
			return
		}
		in.Body = body
		streaming = in.Operation == aigateway.EndpointResponses && string(body["stream"]) == "true"
	} else if in.Operation == service.ResponseRetrieve {
		streaming = in.Query.Get("stream") == "true" || in.Query.Get("stream") == "1"
	}
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	if streaming {
		stream := newAISSEStream(c, aiStreamPingOpenAI)
		defer stream.Close()
		in.OnReserved = stream.Begin
		in.OnEvent = func(name string, data []byte) error {
			return stream.write([]byte(fmt.Sprintf("event: %s\ndata: %s\n\n", name, data)))
		}
		_, err := h.aiGateway.Responses(ctx, in)
		stream.Finish()
		if err != nil && ctx.Err() == nil {
			shape := aiRelayErrorOf(err)
			if stream.failBeforeStart(shape.status, aiRelayErrorBody(ai.ProtocolOpenAI, shape)) {
				return
			}
			payload, _ := json.Marshal(gin.H{"type": "error", "message": shape.message, "code": shape.code, "param": nil})
			_ = in.OnEvent("error", payload)
		}
		return
	}
	if in.Operation == aigateway.EndpointResponses && aiRelayKeepaliveEnabled(c) {
		runAIRelayWithKeepalive(c, ai.ProtocolOpenAI, func(begin func(string)) (string, []byte, error) {
			in.OnReserved = begin
			out, err := h.aiGateway.Responses(ctx, in)
			if err != nil {
				return "", nil, err
			}
			return "application/json", out.Body, nil
		})
		return
	}
	in.OnReserved = h.aiRelayOnReserved(c)
	out, err := h.aiGateway.Responses(ctx, in)
	if err != nil {
		writeAIRelayError(c, ai.ProtocolOpenAI, err)
		return
	}
	c.Data(out.Status, "application/json; charset=utf-8", out.Body)
}
