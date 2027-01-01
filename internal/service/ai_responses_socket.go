package service

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aegis/internal/domain/ai"
	"aegis/internal/domain/aigateway"
	"aegis/pkg/egress"
	"github.com/gorilla/websocket"
	"github.com/openai/openai-go/v3/packages/ssestream"
)

// 同一个客户端连接在每条通道上复用一条上游连接。stream_id 决定事件归属，
// previous_response_id 决定上下文，因此可以从另一条流的最新响应继续。
type AIResponseSocket struct {
	mu    sync.Mutex
	peers map[int64]*responsePeer
}
type responsePeer struct {
	conn      *websocket.Conn
	updated   time.Time
	write     sync.Mutex
	mu        sync.Mutex
	streams   map[string]*responseStream
	draining  map[string]bool
	last      map[string]aigateway.ResponseRoute
	done      chan struct{}
	closeOnce sync.Once
}
type responseStream struct {
	events chan []byte
	done   chan struct{}
}

func (p *responsePeer) close() {
	p.closeOnce.Do(func() { close(p.done); _ = p.conn.Close() })
}

func (ws *AIResponseSocket) Close() {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for _, p := range ws.peers {
		p.close()
	}
	ws.peers = nil
}

func (ws *AIResponseSocket) previous(owner aigateway.ResponseOwner, id string) *aigateway.ResponseRoute {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	for _, p := range ws.peers {
		select {
		case <-p.done:
			continue
		default:
		}
		p.mu.Lock()
		for _, last := range p.last {
			if last.ID == id && last.ResponseOwner == owner {
				p.mu.Unlock()
				return &last
			}
		}
		p.mu.Unlock()
	}
	return nil
}

func (p *responsePeer) remember(lane string, d aigateway.ResponseRoute) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last[lane] = d
}

func (p *responsePeer) read() {
	defer p.close()
	for {
		kind, data, err := p.conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage {
			return
		}
		var event struct {
			StreamID string `json:"stream_id"`
			Type     string `json:"type"`
		}
		if json.Unmarshal(data, &event) != nil {
			return
		}
		p.mu.Lock()
		if p.draining[event.StreamID] {
			switch event.Type {
			case "error", "response.completed", "response.failed", "response.incomplete", "response.cancelled", "response.canceled":
				delete(p.draining, event.StreamID)
			}
			p.mu.Unlock()
			continue
		}
		stream := p.streams[event.StreamID]
		// 仅有一条命名流时兼容未回传 stream_id 的通道。
		if stream == nil && event.StreamID == "" && len(p.streams) == 1 && len(p.draining) == 0 {
			for _, only := range p.streams {
				stream = only
			}
		}
		p.mu.Unlock()
		if stream == nil {
			if event.Type == "error" {
				return
			}
			continue
		}
		select {
		case stream.events <- data:
		case <-stream.done:
		case <-p.done:
			return
		}
	}
}

func (s *AIGatewayService) connectResponsePeer(ctx context.Context, ch *resolvedChannel) (*responsePeer, error) {
	cfg := ch.Config
	base := responseBaseURL(s.ai.client.baseURL(cfg, ch.Meta))
	headers := make(http.Header)
	key := cfg.Secret(ai.KeyAPIKey)
	if cfg.Provider == ai.ProviderAzureOpenAI {
		base = strings.TrimSuffix(strings.TrimSuffix(base, "/openai/v1"), "/openai") + "/openai/v1"
		headers.Set("api-key", key)
	} else if key != "" {
		headers.Set("Authorization", "Bearer "+key)
	}
	for name, val := range cfg.SettingMap(ai.KeyExtraHeaders) {
		if strings.TrimSpace(name) != "" {
			headers.Set(name, val)
		}
	}
	endpoint, err := url.Parse(base + "/responses")
	if err != nil || endpoint.Host == "" {
		return nil, responseInternalError()
	}
	switch endpoint.Scheme {
	case "http":
		endpoint.Scheme = "ws"
	case "https":
		endpoint.Scheme = "wss"
	default:
		return nil, responseInternalError()
	}
	dialer := websocket.Dialer{HandshakeTimeout: 20 * time.Second, NetDialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return egress.Dial(ctx, egress.Profile{Name: "ai." + cfg.Provider, DialTimeout: 15 * time.Second}, network, address)
	}}
	conn, res, err := dialer.DialContext(ctx, endpoint.String(), headers)
	if err != nil {
		status := 0
		if res != nil {
			status = res.StatusCode
			_ = res.Body.Close()
		}
		return nil, &aiUpstreamError{Provider: cfg.Provider, Status: status, Message: "上游未能建立响应连接", Retryable: true}
	}
	conn.SetReadLimit(responseByteLimit)

	p := &responsePeer{conn: conn, updated: cfg.UpdatedAt, streams: make(map[string]*responseStream), last: make(map[string]aigateway.ResponseRoute), done: make(chan struct{})}
	go p.read()
	return p, nil
}

func (s *AIGatewayService) responseConnection(ctx context.Context, ws *AIResponseSocket, ch *resolvedChannel) (*responsePeer, error) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.peers == nil {
		ws.peers = make(map[int64]*responsePeer)
	}
	id := ch.Config.ID
	if p := ws.peers[id]; p != nil {
		select {
		case <-p.done:
		default:
			if p.updated.Equal(ch.Config.UpdatedAt) {
				return p, nil
			}
			p.close()
		}
		delete(ws.peers, id)
	}
	p, err := s.connectResponsePeer(ctx, ch)
	if err != nil {
		return nil, err
	}
	ws.peers[id] = p
	return p, nil
}

func (s *AIGatewayService) socketResponse(ctx context.Context, t *responseTurn) (*AIResponseResult, error) {
	p, err := s.responseConnection(ctx, t.in.Socket, t.channel)
	if err != nil {
		return nil, err
	}

	t.peer = p
	_, _, raw, err := t.request()
	if err != nil {
		return nil, invalidResponseRequest("请求格式无效")
	}
	lane := t.in.StreamID
	stream := &responseStream{events: make(chan []byte), done: make(chan struct{})}
	p.mu.Lock()
	if p.draining[lane] {
		p.mu.Unlock()
		return nil, aiGatewayError(40213, 409, "该流正在结束上一轮响应")
	}
	p.streams[lane] = stream
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.streams, lane)
		close(stream.done)
		if len(p.streams) == 0 && len(p.draining) > 0 {
			p.close()
		}
		p.mu.Unlock()
	}()
	p.write.Lock()
	if err := ctx.Err(); err != nil {
		p.write.Unlock()
		return nil, err
	}
	t.sent = true
	if t.call != nil {
		t.call.trace.sent.Store(true)
	}
	_ = p.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	err = p.conn.WriteMessage(websocket.TextMessage, raw)
	p.write.Unlock()
	if err != nil {
		p.close()
		return nil, responseInternalError()
	}
	idle := s.ai.client.idleTimeout
	if idle <= 0 {
		idle = time.Hour
	}
	timer := time.NewTimer(idle)
	defer timer.Stop()
	result, err := s.consumeResponseEvents(ctx, t, func() (ssestream.Event, bool) {
		timer.Reset(idle)
		select {
		case data := <-stream.events:
			return ssestream.Event{Data: data}, true
		case <-p.done:
		case <-timer.C:
		case <-ctx.Done():
		}
		return ssestream.Event{}, false
	})
	if err != nil {
		p.mu.Lock()
		if p.draining == nil {
			p.draining = make(map[string]bool)
		}
		p.draining[lane] = true
		delete(p.last, lane)
		p.mu.Unlock()
	}
	return result, err
}
