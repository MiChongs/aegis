package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"aegis/internal/domain/aigateway"
	"go.uber.org/zap"
)

func (s *AIGatewayService) rememberResponse(ctx context.Context, t *responseTurn, obj *responseObject, pending bool) error {
	d := &t.route
	d.ConfigID = t.channel.Config.ID
	d.Pending = pending && d.UserID > 0
	if obj != nil {
		var output []struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(obj.Output, &output) == nil {
			d.OutputIDs = nil
			for _, item := range output {
				if responseIDPattern.MatchString(item.ID) {
					d.OutputIDs = append(d.OutputIDs, item.ID)
				}
			}
		}
		meters := obj.Usage.Meters()
		d.ContextTokens = meters.InputTokens + meters.OutputTokens
		if d.ContextTokens == 0 {
			d.ContextTokens = d.InputEstimate + aigateway.EstimateResponseTokens(obj.Output)
		}
	}
	if err := s.pg.SaveAIResponseRoute(context.WithoutCancel(ctx), d); err != nil {
		s.log.Error("保存 AI 响应归属失败", zap.String("requestNo", d.RequestNo), zap.Error(err))
		return responseInternalError()
	}
	t.registered = true
	return nil
}

func (s *AIGatewayService) finishResponse(ctx context.Context, t *responseTurn, result *AIResponseResult, err error) (*AIResponseResult, error) {
	d, obj := &t.route, t.final
	if err != nil {
		if t.call != nil && t.background && t.registered {
			t.call.finish(ctx, nil, aigateway.TraceContent{"id": d.ID, "status": "in_progress"}, "in_progress")
		}
		if t.call != nil && !(t.background && t.registered) {
			cause := err
			if aiGatewayShuttingDown(ctx) {
				cause = aiGatewayShutdownError()
			} else if (t.clientGone || errors.Is(ctx.Err(), context.Canceled)) && t.call.trace.sent.Load() {
				cause = errAIGatewayClientClosed
			}
			var record *aigateway.Request
			if cause == errAIGatewayClientClosed && t.delivered > 0 {
				usage := aigateway.Meters{InputTokens: d.InputEstimate, OutputTokens: (t.delivered + 2) / 3}
				if t.usage.InputTokens > 0 {
					usage = t.usage
					usage.OutputTokens = max(usage.OutputTokens, (t.delivered+2)/3)
				}
				record, _ = s.settle(ctx, d.RequestNo, aigateway.StatusAborted, usage, true, t.channel, d.Upstream, t.started)
			} else {
				record = s.release(ctx, d.RequestNo, cause, t.channel, t.started)
			}
			t.call.finish(ctx, record, nil, "error")
		}
		return nil, err
	}
	if t.in.Operation == ResponseDelete {
		if err := s.pg.DeleteAIResponseRoute(context.WithoutCancel(ctx), d); err != nil {
			return nil, responseInternalError()
		}
		return result, nil
	}
	if obj == nil {
		return result, nil
	}
	creating := t.in.Operation == aigateway.EndpointResponses
	if obj.waiting() {
		if creating && !t.background {
			return s.finishResponse(ctx, t, nil, responseInternalError())
		}
		if creating {
			if err := s.rememberResponse(ctx, t, obj, true); err != nil {
				return s.finishResponse(ctx, t, nil, err)
			}
			if t.call != nil {
				t.call.finish(ctx, nil, aigateway.TraceContent{"id": obj.ID, "status": obj.Status}, obj.Status)
			}
		}
		return result, nil
	}

	// 查询、取消、流式续传和后台轮询可能同时看到终态。结算在账务事务里锁定原调用。
	bill := t.call != nil || (t.source != nil && t.source.Pending)
	var record *aigateway.Request
	if bill {
		meters := obj.Usage.Meters()
		if t.in.Operation == aigateway.EndpointInputTokens {
			meters = aigateway.Meters{}
		}
		estimated := !obj.hasUsage && t.in.Operation != aigateway.EndpointInputTokens
		if estimated && t.usage.InputTokens > 0 {
			meters = t.usage
			meters.OutputTokens = max(meters.OutputTokens, aigateway.EstimateResponseTokens(obj.Output), (t.delivered+2)/3)
		}
		switch {
		case obj.Status == "failed":
			record = s.release(ctx, d.RequestNo, responseInternalError(), t.channel, t.started)
		case obj.failed() && meters.InputTokens == 0 && meters.OutputTokens == 0 && t.delivered == 0 && aigateway.EstimateResponseTokens(obj.Output) == 0:
			record = s.release(ctx, d.RequestNo, errAIGatewayClientClosed, t.channel, t.started)
		default:
			if estimated && meters.InputTokens == 0 {
				meters = aigateway.Meters{InputTokens: d.InputEstimate, OutputTokens: max(aigateway.EstimateResponseTokens(obj.Output), (t.delivered+2)/3)}
			}
			status := aigateway.StatusSucceeded
			if obj.failed() {
				status = aigateway.StatusAborted
			}
			record, err = s.settle(ctx, d.RequestNo, status, meters, estimated, t.channel, d.Upstream, t.started)
		}
		if err != nil || record == nil {
			return nil, responseInternalError()
		}
		if t.call != nil {
			trace := aigateway.TraceContent{"id": obj.ID, "status": obj.Status}
			if !t.call.hide {
				trace = aigateway.SanitizeJSON(result.Body, "application/json", aigateway.SanitizeOptions{})
			}
			t.call.finish(ctx, record, trace, obj.Status)
		} else {
			if err := s.pg.FinishAIResponseTrace(context.WithoutCancel(ctx), d.RequestNo, obj.Status); err != nil {
				s.log.Warn("更新后台响应状态失败", zap.Error(err))
			}
			record.TraceSummary.FinishReason = obj.Status
			s.publishFinished(record)
		}
	}
	if (creating && (t.store || t.registered)) || (t.source != nil && (t.source.Pending || d.UserID == 0)) {
		if err := s.rememberResponse(ctx, t, obj, false); err != nil {
			return nil, err
		}
	}
	if creating && t.conversation != nil && !obj.failed() {
		m := obj.Usage.Meters()
		n := m.InputTokens + m.OutputTokens
		if n == 0 {
			n = d.InputEstimate + aigateway.EstimateResponseTokens(obj.Output)
		}
		if err := s.pg.TouchAIResponseConversation(context.WithoutCancel(ctx), t.conversation, n, false); err != nil {
			s.log.Warn("更新会话用量失败", zap.Error(err))
		}
	}
	if t.stream {
		if t.peer != nil && !obj.failed() {
			last := *d
			last.ConfigID = t.channel.Config.ID
			last.ContextTokens = obj.Usage.Meters().InputTokens + obj.Usage.Meters().OutputTokens
			t.peer.remember(t.in.StreamID, last)
		}
		if err := t.in.OnEvent("response."+obj.Status, result.Body); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// 上游后台任务独立于调用方连接。即使调用方从不查询，网关也会按最终用量结算。
func (s *AIGatewayService) watchResponses(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-ticker.C:
			if err := s.pollResponses(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("检查后台 AI 响应失败", zap.Error(err))
			}
		}
	}
}

func (s *AIGatewayService) pollResponses(ctx context.Context) error {
	routes, err := s.pg.ClaimAIResponses(ctx)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, d := range routes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-s.stop:
			return nil
		default:
		}
		wg.Go(func() { s.pollOneResponse(ctx, d) })
	}
	return nil
}

func (s *AIGatewayService) pollOneResponse(ctx context.Context, d *aigateway.ResponseRoute) {
	t := &responseTurn{route: *d, source: d, started: d.CreatedAt, in: AIResponseInput{Operation: ResponseRetrieve, ID: d.ID}}
	poll, cancel := context.WithTimeout(ctx, 15*time.Second)
	res, err := s.dispatchResponse(poll, t)
	if err == nil {
		_, err = s.finishResponse(poll, t, res, nil)
	}
	cancel()
	if err != nil || (t.final != nil && t.final.waiting()) {
		if time.Since(d.CreatedAt) < 24*time.Hour {
			return
		}
		if record := s.release(ctx, d.RequestNo, context.DeadlineExceeded, t.channel, d.CreatedAt); record != nil {
			s.publishFinished(record)
			d.Pending = false
			if err := s.pg.SaveAIResponseRoute(ctx, d); err != nil {
				s.log.Warn("保存超时响应状态失败", zap.Error(err))
			}
		}
	}
}
