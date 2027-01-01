package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strings"

	"aegis/internal/domain/aigateway"
	pgrepo "aegis/internal/repository/postgres"
	"github.com/google/uuid"
)

// 本地索引用独立的前缀区分会话和响应。上游只接收验证过的原始编号。
const conversationPrefix = "conversation:"

func (s *AIGatewayService) ownedConversation(ctx context.Context, t *responseTurn, id string) (*aigateway.ResponseRoute, error) {
	if !responseIDPattern.MatchString(id) {
		return nil, invalidResponseRequest("会话编号无效")
	}
	d, err := s.pg.AIResponseRoute(ctx, t.route.ResponseOwner, conversationPrefix+id, false)
	if errors.Is(err, pgrepo.ErrAIGatewayRequestNotFound) {
		return nil, missingResponse()
	}
	if err != nil {
		return nil, responseInternalError()
	}
	if p := t.in.Principal; p != nil && p.Key != nil && d.Model != "" && !p.Key.AllowsModel(d.Model) {
		return nil, missingResponse()
	}
	return d, nil
}

func (s *AIGatewayService) checkResponseItems(ctx context.Context, t *responseTurn, raw json.RawMessage) error {
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var items []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(raw, &items) != nil {
		return invalidResponseRequest("输入条目格式无效")
	}
	for _, item := range items {
		if item.Type != "item_reference" {
			continue
		}
		parent, err := s.ownedResponse(ctx, t, item.ID, true)
		if err != nil {
			return err
		}
		if t.route.ConfigID != 0 && t.route.ConfigID != parent.ConfigID {
			return invalidResponseRequest("引用的条目来自不同通道")
		}
		t.route.ConfigID = parent.ConfigID
		t.route.InputEstimate = max(t.route.InputEstimate, parent.ContextTokens)
	}
	return nil
}

func (s *AIGatewayService) prepareConversation(ctx context.Context, t *responseTurn) (*responseTurn, error) {
	in := t.in
	if in.ItemID != "" && !responseIDPattern.MatchString(in.ItemID) {
		return nil, invalidResponseRequest("条目编号无效")
	}
	if in.ID != "" {
		d, err := s.ownedConversation(ctx, t, in.ID)
		if err != nil {
			return nil, err
		}
		t.source = d
		t.route = *d
	} else {
		if in.ConversationMethod != http.MethodPost || in.Items {
			return nil, invalidResponseRequest("缺少会话编号")
		}
		t.route.RequestNo = uuid.NewString()
		var name string
		if raw := in.Body["model"]; raw != nil && json.Unmarshal(raw, &name) != nil {
			return nil, invalidResponseRequest("模型名称无效")
		}
		name = strings.TrimSpace(name)
		if p := in.Principal; p != nil {
			if name == "" {
				models, err := s.RelayModels(ctx, p)
				if err != nil {
					return nil, err
				}
				for _, m := range models {
					if m.Kind != aigateway.KindChat {
						continue
					}
					if _, err := s.ai.openAIChannels(ctx, p.AppID, m.ConfigID, m.Upstream()); err == nil {
						name = m.Model
						break
					}
				}
			}
			m, err := s.resolveModel(ctx, p, name, aigateway.EndpointResponses)
			if err != nil {
				return nil, err
			}
			t.route.ConfigID, t.route.Model, t.route.Upstream = m.ConfigID, m.Model, m.Upstream()
			t.model = m
		} else {
			t.route.Model, t.route.Upstream = name, name
		}
	}
	if err := s.checkResponseItems(ctx, t, in.Body["items"]); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *responseTurn) conversationRequest() (string, string, []byte, error) {
	in := t.in
	path := "conversations"
	if in.ID != "" {
		path += "/" + in.ID
	}
	if in.Items {
		path += "/items"
	}
	if in.ItemID != "" {
		path += "/" + in.ItemID
	}
	switch in.ConversationMethod {
	case http.MethodGet, http.MethodDelete:
		return in.ConversationMethod, path, nil, nil
	case http.MethodPost:
		body := maps.Clone(in.Body)
		delete(body, "model")
		data, err := json.Marshal(body)
		return http.MethodPost, path, data, err
	default:
		return "", "", nil, invalidResponseRequest("会话操作无效")
	}
}

func (s *AIGatewayService) finishConversation(ctx context.Context, t *responseTurn, result *AIResponseResult) (*AIResponseResult, error) {
	in, d := t.in, &t.route
	var obj struct {
		ID      string            `json:"id"`
		Data    []json.RawMessage `json:"data"`
		Deleted bool              `json:"deleted"`
	}
	if result.Status != http.StatusNoContent && json.Unmarshal(result.Body, &obj) != nil {
		return nil, responseInternalError()
	}
	ctx = context.WithoutCancel(ctx)
	switch {
	case in.Items:
		if in.ItemID == "" && obj.Data == nil {
			return nil, responseInternalError()
		}
		if in.ItemID != "" && in.ConversationMethod == http.MethodGet && obj.ID != in.ItemID {
			return nil, responseInternalError()
		}
		ids := responseItemIDs(obj.Data)
		remove := ""
		if in.ItemID != "" {
			if in.ConversationMethod == http.MethodDelete {
				remove = in.ItemID
			} else {
				ids = append(ids, in.ItemID)
			}
		}
		if err := s.pg.UpdateAIResponseItems(ctx, d, ids, remove); err != nil {
			return nil, responseInternalError()
		}
	case in.ID == "":
		if !responseIDPattern.MatchString(obj.ID) {
			return nil, responseInternalError()
		}
		d.ID = conversationPrefix + obj.ID
		d.ConfigID = t.channel.Config.ID
		d.ContextTokens = aigateway.EstimateResponseTokens(in.Body["items"])
		if err := s.pg.SaveAIResponseRoute(ctx, d); err != nil {
			return nil, responseInternalError()
		}
		return result, nil
	case in.ConversationMethod == http.MethodDelete:
		if result.Status != http.StatusNoContent && (obj.ID != in.ID || !obj.Deleted) {
			return nil, responseInternalError()
		}
		if err := s.pg.DeleteAIResponseRoute(ctx, d); err != nil {
			return nil, responseInternalError()
		}
		return result, nil
	case obj.ID != in.ID:
		return nil, responseInternalError()
	}
	if err := s.pg.TouchAIResponseConversation(ctx, d, aigateway.EstimateResponseTokens(in.Body["items"]), true); err != nil {
		return nil, responseInternalError()
	}
	return result, nil
}

func responseItemIDs(items []json.RawMessage) []string {
	var ids []string
	for _, raw := range items {
		var item struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &item) == nil && responseIDPattern.MatchString(item.ID) {
			ids = append(ids, item.ID)
		}
	}
	return ids
}
