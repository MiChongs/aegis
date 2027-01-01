package httptransport

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"aegis/internal/service"
	apperrors "aegis/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type responseLane struct {
	cancel context.CancelFunc
}
type responseFrame struct {
	lane  string
	data  []byte
	final bool
	err   error
}

func (h *Handler) responseWebSocket(c *gin.Context, in service.AIResponseInput) {
	if !websocket.IsWebSocketUpgrade(c.Request) {
		writeAIRelayError(c, ai.ProtocolOpenAI, apperrors.New(40223, 426, "请使用 WebSocket 连接或 POST 请求"))
		return
	}
	ctx, stop := context.WithTimeout(c.Request.Context(), time.Hour)
	upgrade := websocket.Upgrader{HandshakeTimeout: 10 * time.Second}
	conn, err := upgrade.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		stop()
		return
	}
	conn.SetReadLimit(h.aiRelayJSONLimit())
	_ = conn.SetReadDeadline(time.Now().Add(time.Hour))
	lanes := map[string]*responseLane{}
	var wg sync.WaitGroup
	var socket service.AIResponseSocket
	defer func() {
		stop()
		_ = conn.Close()
		wg.Wait()
		socket.Close()
	}()
	messages := make(chan []byte)
	frames := make(chan responseFrame)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer stop()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.TextMessage {
				return
			}
			select {
			case <-ctx.Done():
				return
			case messages <- data:
			}
		}
	}()
	auth := aiRelayToken(c)
	if in.Principal == nil && strings.TrimSpace(c.GetHeader("X-Aegis-Function-Key")) != "" {
		auth = strings.TrimSpace(c.GetHeader("X-Aegis-Function-Key"))
	}
	send := func(id string, data []byte, err error) {
		if err != nil {
			shape := aiRelayErrorOf(err)
			data, _ = json.Marshal(gin.H{"type": "error", "status": shape.status, "error": aiRelayErrorBody(ai.ProtocolOpenAI, shape)["error"]})
		}
		if id != "" {
			var event map[string]json.RawMessage
			if json.Unmarshal(data, &event) != nil || event == nil {
				stop()
				return
			}
			event["stream_id"], _ = json.Marshal(id)
			data, _ = json.Marshal(event)
		}
		_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if conn.WriteMessage(websocket.TextMessage, data) != nil {
			stop()
		}
	}

	type queuedTurn struct {
		id      string
		payload map[string]json.RawMessage
		size    int64
	}
	var queue []queuedTurn
	var queuedBytes int64
	active, named := 0, 0
	launch := func(id string, payload map[string]json.RawMessage, size int64, lane *responseLane) bool {
		turn := in
		if in.Principal != nil {
			principal, err := h.aiGateway.Authenticate(ctx, auth, c.ClientIP(), c.GetHeader("User-Agent"))
			if err != nil {
				send(id, nil, err)
				return false
			}
			turn.Principal = principal
		} else {
			if _, err := h.appFunction.AuthenticateKey(ctx, in.AppID, auth); err != nil {
				send(id, nil, err)
				return false
			}
		}
		delete(payload, "type")
		payload["stream"] = json.RawMessage("true")
		turn.Operation = aigateway.EndpointResponses
		turn.RequestBytes = size
		turn.Body = payload
		turn.Socket = &socket
		turn.StreamID = id
		run, cancel := context.WithCancel(ctx)
		lane.cancel = cancel
		wg.Add(1)
		go func() {
			defer wg.Done()
			var last []byte
			turn.OnEvent = func(name string, raw []byte) error {
				switch name {
				case "response.completed", "response.incomplete", "response.failed", "response.cancelled", "response.canceled":
					last = raw
					return nil
				}
				select {
				case frames <- responseFrame{lane: id, data: raw}:
					return nil
				case <-run.Done():
					return run.Err()
				}
			}
			_, err := h.aiGateway.Responses(run, turn)
			if errors.Is(run.Err(), context.Canceled) && ctx.Err() == nil {
				last = []byte(`{"type":"response.cancelled","response":{"status":"cancelled"}}`)
				err = nil
			}
			select {
			case frames <- responseFrame{lane: id, data: last, final: true, err: err}:
			case <-ctx.Done():
			}
		}()
		return true
	}
	for {
		// 同名流按发送顺序执行，其他流可以并行。
		for i := 0; i < len(queue) && active < 16; {
			q := queue[i]
			lane := lanes[q.id]
			if lane.cancel != nil {
				i++
				continue
			}
			queue = append(queue[:i], queue[i+1:]...)
			queuedBytes -= q.size
			if !launch(q.id, q.payload, q.size, lane) {
				return
			}
			active++
		}
		select {
		case <-ctx.Done():
			return
		case f := <-frames:
			if f.final {
				l := lanes[f.lane]
				l.cancel()
				l.cancel = nil
				active--
			}
			send(f.lane, f.data, f.err)
		case data := <-messages:
			var payload map[string]json.RawMessage
			if json.Unmarshal(data, &payload) != nil || payload == nil {
				send("", nil, apperrors.New(40223, 400, "响应事件格式无效"))
				continue
			}
			var id string
			if raw := payload["stream_id"]; raw != nil && (json.Unmarshal(raw, &id) != nil || len(id) > 128) {
				send("", nil, apperrors.New(40223, 400, "流编号无效"))
				continue
			}
			lane := lanes[id]
			switch rawString(payload["type"]) {
			case "response.cancel":
				if lane != nil && lane.cancel != nil {
					lane.cancel()
				} else {
					send(id, nil, apperrors.New(40223, 400, "该流没有进行中的响应"))
				}
				continue
			case "response.create":
			default:
				send(id, nil, apperrors.New(40223, 400, "不支持的响应事件"))
				continue
			}
			if string(payload["background"]) == "true" {
				send(id, nil, apperrors.New(40223, 400, "后台任务请使用 HTTP 接口"))
				continue
			}
			if len(queue) >= 64 || queuedBytes+int64(len(data)) > max(h.aiRelayJSONLimit(), 32<<20) {
				send(id, nil, apperrors.NewPublic(40212, 429, "等待生成的请求过多"))
				continue
			}
			if lane == nil {
				if id != "" {
					if named >= 32 {
						send(id, nil, apperrors.NewPublic(40212, 429, "此连接的命名流数量已达上限"))
						continue
					}
					named++
				}
				lane = &responseLane{}
				lanes[id] = lane
			}
			queue = append(queue, queuedTurn{id, payload, int64(len(data))})
			queuedBytes += int64(len(data))
		}
	}
}
