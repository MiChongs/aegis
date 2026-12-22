package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 分阶段放量与失败率熔断。推进规则是纯函数 planReleaseStep，后台循环只负责认领、执行与留痕。

const (
	releaseRolloutInterval = 30 * time.Second
	releasePurgeInterval   = 6 * time.Hour
	releaseClientRetention = 90 * 24 * time.Hour
)

// Start 拉起后台循环：落库计数、推进放量计划、清理过期客户端、接收其余实例的失效通知。只在 API 进程里跑。
func (s *ReleaseService) Start(ctx context.Context) {
	if s.pg == nil || s.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.stop, s.lifetime = cancel, ctx
	loop := func(interval time.Duration, run func(context.Context)) {
		s.background.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					run(ctx)
				}
			}
		})
	}
	loop(releaseFlushInterval, s.flush)
	loop(releaseRolloutInterval, func(ctx context.Context) { s.AdvanceRollouts(ctx, time.Now()) })
	loop(releaseUploadPurge, s.purgeUploads)
	loop(releasePurgeInterval, func(ctx context.Context) {
		if _, err := s.pg.PurgeReleaseClients(ctx, time.Now().Add(-releaseClientRetention)); err != nil {
			s.log.Warn("purge release clients failed", zap.Error(err))
		}
	})
	if s.redis != nil {
		s.background.Go(func() { s.watchInvalidations(ctx) })
	}
}

// Stop 停掉后台循环，并把还没落库的计数写完。
func (s *ReleaseService) Stop() {
	if s.stop == nil {
		return
	}
	s.stop()
	s.background.Wait()
	s.stop = nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.flush(ctx)
}

// AdvanceRollouts 处理一轮：到点的进入下一阶段，失败率越线的暂停。
func (s *ReleaseService) AdvanceRollouts(ctx context.Context, now time.Time) {
	// 先写掉本实例积压的失败上报，熔断看到的才是最新数字
	s.flush(ctx)
	changed, err := s.pg.ProcessReleaseRollouts(ctx, now.In(s.location), func(rel *appdomain.Release, outcomes func(string) (int64, int64, error)) (pgrepo.ReleaseRolloutStep, error) {
		return planReleaseStep(rel, now.In(s.location), outcomes)
	})
	if err != nil {
		s.log.Warn("advance release rollouts failed", zap.Error(err))
	}
	for i := range changed {
		rel := &changed[i]
		s.Invalidate(rel.AppID)
		action := "updated"
		if rel.Status == appdomain.ReleaseStatusPaused {
			action = "paused"
			s.log.Warn("release paused by guard", zap.Int64("release_id", rel.ID), zap.String("version", rel.Version), zap.String("reason", rel.StatusReason))
		}
		s.publishEvent(ctx, rel, action)
	}
}

// planReleaseStep 一个下发中的版本此刻该做什么。outcomes 返回从某天起的安装成功与失败数。
// 熔断先于推进：失败率越线的版本不能因为同一轮刚好到点就先放大一档。
func planReleaseStep(rel *appdomain.Release, now time.Time, outcomes func(sinceDay string) (int64, int64, error)) (pgrepo.ReleaseRolloutStep, error) {
	plan := rel.RolloutPlan
	if plan == nil {
		return pgrepo.ReleaseRolloutStep{}, nil
	}
	if guard := plan.Guard; guard.Enabled {
		since := now.AddDate(0, 0, 1-guard.WindowDays).Format(time.DateOnly)
		if guard.SinceDay > since {
			since = guard.SinceDay
		}
		installed, failed, err := outcomes(since)
		if err != nil {
			return pgrepo.ReleaseRolloutStep{}, err
		}
		if since == guard.SinceDay {
			installed, failed = max(installed-guard.BaseInstalled, 0), max(failed-guard.BaseFailed, 0)
		}
		if tripped, rate := guard.Tripped(installed, failed); tripped {
			reason := fmt.Sprintf("失败率 %s%% 超过 %s%%（%d 次安装）", trimFloat(rate), trimFloat(guard.MaxFailurePct), installed+failed)
			return pgrepo.ReleaseRolloutStep{PauseReason: reason, Action: appdomain.ReleaseActionGuardPaused,
				Detail: map[string]any{"installed": installed, "failed": failed, "failurePct": rate, "maxFailurePct": guard.MaxFailurePct}}, nil
		}
	}
	if !plan.Enabled || len(plan.Stages) == 0 {
		return pgrepo.ReleaseRolloutStep{}, nil
	}
	stage := min(rel.RolloutStage, len(plan.Stages)-1)
	switch {
	case rel.RolloutStageAt == nil:
		// 定时发布刚到点，计划从这里开始计时
		state := releaseStageState(plan, stage, now)
		return pgrepo.ReleaseRolloutStep{State: &state}, nil
	case rel.RolloutNextAt != nil && !rel.RolloutNextAt.After(now) && stage < len(plan.Stages)-1:
		state := releaseStageState(plan, stage+1, now)
		return pgrepo.ReleaseRolloutStep{State: &state, Action: appdomain.ReleaseActionStage,
			Detail: map[string]any{"stage": stage + 1, "fromBps": rel.RolloutBps, "bps": state.Bps}}, nil
	}
	return pgrepo.ReleaseRolloutStep{}, nil
}

func trimFloat(value float64) string {
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}

func releaseStageState(plan *appdomain.ReleaseRolloutPlan, stage int, now time.Time) pgrepo.ReleaseRolloutState {
	return pgrepo.ReleaseRolloutState{Bps: plan.Stages[stage].Bps, Plan: plan, Stage: stage, StageAt: &now, NextAt: plan.NextAt(stage, now)}
}

// applyReleasePlan 把放量计划写进版本。阶段没变时不重置进度（编辑表单总是整份提交）。
// 已在下发的版本从不低于当前比例的那一阶段接着走，不会把已经收到的人撤回去。
func applyReleasePlan(item *appdomain.Release, plan appdomain.ReleaseRolloutPlan, now time.Time) error {
	if plan.Stages == nil {
		plan.Stages = []appdomain.ReleaseRolloutStage{}
	}
	if msg := plan.Validate(); msg != "" {
		return apperrors.New(40045, http.StatusBadRequest, msg)
	}
	current := item.RolloutPlan
	plan.Guard.SinceDay, plan.Guard.BaseInstalled, plan.Guard.BaseFailed = "", 0, 0
	if current != nil {
		plan.Guard.SinceDay, plan.Guard.BaseInstalled, plan.Guard.BaseFailed = current.Guard.SinceDay, current.Guard.BaseInstalled, current.Guard.BaseFailed
	}
	if !plan.Enabled && !plan.Guard.Enabled && len(plan.Stages) == 0 {
		item.RolloutPlan, item.RolloutStage, item.RolloutStageAt, item.RolloutNextAt = nil, 0, nil, nil
		return nil
	}
	same := current != nil && current.Enabled == plan.Enabled && reflect.DeepEqual(current.Stages, plan.Stages)
	item.RolloutPlan = &plan
	if same {
		return nil
	}
	item.RolloutStage, item.RolloutStageAt, item.RolloutNextAt = 0, nil, nil
	if !plan.Enabled {
		return nil
	}
	if item.PublishedAt != nil && (item.IsLive(now) || item.Status == appdomain.ReleaseStatusPaused) {
		index := slices.IndexFunc(plan.Stages, func(stage appdomain.ReleaseRolloutStage) bool { return stage.Bps >= item.RolloutBps })
		if index < 0 {
			index = len(plan.Stages) - 1
		}
		item.RolloutStage = index
		if item.IsLive(now) {
			item.RolloutStageAt, item.RolloutNextAt = &now, plan.NextAt(index, now)
		}
	}
	item.RolloutBps = max(plan.Stages[item.RolloutStage].Bps, 0)
	item.RolloutPct = appdomain.ReleaseBpsToPct(item.RolloutBps)
	return nil
}

// setManualBps 手动改比例：计划随之停下（熔断保留），否则下一次到点又会把手动值盖掉。
func setManualBps(item *appdomain.Release, bps int) {
	item.RolloutBps, item.RolloutPct = bps, appdomain.ReleaseBpsToPct(bps)
	if item.RolloutPlan != nil && item.RolloutPlan.Enabled {
		plan := *item.RolloutPlan
		plan.Enabled = false
		item.RolloutPlan = &plan
	}
	item.RolloutStageAt, item.RolloutNextAt = nil, nil
}

func releaseRolloutState(item *appdomain.Release) pgrepo.ReleaseRolloutState {
	return pgrepo.ReleaseRolloutState{Bps: item.RolloutBps, Plan: item.RolloutPlan, Stage: item.RolloutStage, StageAt: item.RolloutStageAt, NextAt: item.RolloutNextAt}
}

// SetRollout 手动调整比例（万分位）。
func (s *ReleaseService) SetRollout(ctx context.Context, appID int64, releaseID int64, bps int, baseURL string) (*appdomain.Release, error) {
	if bps < 0 || bps > appdomain.ReleaseRolloutFull {
		return nil, apperrors.New(40045, http.StatusBadRequest, "灰度比例应在 0% 到 100% 之间")
	}
	return s.updateRollout(ctx, appID, releaseID, baseURL, func(item *appdomain.Release, _ time.Time) (string, map[string]any, error) {
		from := item.RolloutBps
		stopped := item.RolloutPlan != nil && item.RolloutPlan.Enabled
		setManualBps(item, bps)
		return appdomain.ReleaseActionRollout, map[string]any{"fromBps": from, "bps": bps, "planStopped": stopped}, nil
	})
}

// SetRolloutPlan 设置、修改或停用放量计划与熔断。
func (s *ReleaseService) SetRolloutPlan(ctx context.Context, appID, releaseID int64, plan appdomain.ReleaseRolloutPlan, baseURL string) (*appdomain.Release, error) {
	return s.updateRollout(ctx, appID, releaseID, baseURL, func(item *appdomain.Release, now time.Time) (string, map[string]any, error) {
		if err := applyReleasePlan(item, plan, now); err != nil {
			return "", nil, err
		}
		return appdomain.ReleaseActionPlan, map[string]any{"enabled": plan.Enabled, "stages": len(plan.Stages), "guard": plan.Guard.Enabled, "bps": item.RolloutBps}, nil
	})
}

// AdvanceStage 不等停留时间，立即进入下一阶段。
func (s *ReleaseService) AdvanceStage(ctx context.Context, appID, releaseID int64, baseURL string) (*appdomain.Release, error) {
	return s.updateRollout(ctx, appID, releaseID, baseURL, func(item *appdomain.Release, now time.Time) (string, map[string]any, error) {
		plan := item.RolloutPlan
		if plan == nil || !plan.Enabled {
			return "", nil, apperrors.New(40938, http.StatusConflict, "这个版本没有进行中的放量计划")
		}
		if !item.IsLive(now) {
			return "", nil, apperrors.New(40938, http.StatusConflict, "只有下发中的版本可以推进放量")
		}
		if item.RolloutStage >= len(plan.Stages)-1 {
			return "", nil, apperrors.New(40938, http.StatusConflict, "已经是最后一个阶段")
		}
		from, state := item.RolloutBps, releaseStageState(plan, item.RolloutStage+1, now)
		item.RolloutBps, item.RolloutStage, item.RolloutStageAt, item.RolloutNextAt = state.Bps, state.Stage, state.StageAt, state.NextAt
		return appdomain.ReleaseActionStage, map[string]any{"stage": state.Stage, "fromBps": from, "bps": state.Bps, "manual": true}, nil
	})
}

func (s *ReleaseService) updateRollout(ctx context.Context, appID, releaseID int64, baseURL string,
	change func(*appdomain.Release, time.Time) (string, map[string]any, error)) (*appdomain.Release, error) {
	item, err := s.pg.GetRelease(ctx, appID, releaseID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, releaseNotFound()
	}
	action, detail, err := change(item, time.Now())
	if err != nil {
		return nil, err
	}
	if _, err := s.pg.SetReleaseRollout(ctx, appID, releaseID, releaseRolloutState(item)); err != nil {
		return nil, err
	}
	s.history(ctx, item, action, detail)
	s.Invalidate(appID)
	saved, err := s.Detail(ctx, appID, releaseID, baseURL)
	if err == nil && saved.IsLive(time.Now()) {
		s.publishEvent(ctx, saved, "updated")
	}
	return saved, err
}

// resumeRollout 发布或恢复时让计划重新计时。熔断从此刻起重新计数，否则窗口里的旧失败会让版本刚恢复就再次暂停。
func (s *ReleaseService) resumeRollout(ctx context.Context, item *appdomain.Release, now time.Time) error {
	if item.RolloutPlan == nil {
		return nil
	}
	plan := *item.RolloutPlan
	item.RolloutPlan = &plan
	if err := s.rebaseGuard(ctx, item.ID, &plan, now); err != nil {
		return err
	}
	if plan.Enabled && len(plan.Stages) > 0 {
		stage := min(item.RolloutStage, len(plan.Stages)-1)
		item.RolloutStage, item.RolloutStageAt, item.RolloutNextAt = stage, &now, plan.NextAt(stage, now)
	}
	_, err := s.pg.SetReleaseRollout(ctx, item.AppID, item.ID, releaseRolloutState(item))
	return err
}

// rebaseGuard 把熔断的起算点移到此刻，之前的失败不再计入。
func (s *ReleaseService) rebaseGuard(ctx context.Context, releaseID int64, plan *appdomain.ReleaseRolloutPlan, now time.Time) error {
	if !plan.Guard.Enabled {
		return nil
	}
	s.flush(ctx)
	today := now.In(s.location)
	stats, err := s.pg.ReleaseStats(ctx, releaseID, today)
	if err != nil {
		return err
	}
	plan.Guard.SinceDay, plan.Guard.BaseInstalled, plan.Guard.BaseFailed = today.Format(time.DateOnly), 0, 0
	for _, day := range stats.Daily {
		if day.Day == plan.Guard.SinceDay {
			plan.Guard.BaseInstalled, plan.Guard.BaseFailed = day.Installed, day.Failed
		}
	}
	return nil
}

// scheduleRollout 改成定时发布：停表，并让熔断重新起算，到点后不会因为上一轮的失败立刻再暂停。
func (s *ReleaseService) scheduleRollout(ctx context.Context, item *appdomain.Release, now time.Time) error {
	if item.RolloutPlan == nil {
		return nil
	}
	plan := *item.RolloutPlan
	item.RolloutPlan = &plan
	if err := s.rebaseGuard(ctx, item.ID, &plan, now); err != nil {
		return err
	}
	return s.holdRollout(ctx, item)
}

// holdRollout 停表。
func (s *ReleaseService) holdRollout(ctx context.Context, item *appdomain.Release) error {
	if item.RolloutPlan == nil {
		return nil
	}
	item.RolloutStageAt, item.RolloutNextAt = nil, nil
	_, err := s.pg.SetReleaseRollout(ctx, item.AppID, item.ID, releaseRolloutState(item))
	return err
}

// sortReleaseBatch 按主键排序：多个实例同时落库时加锁顺序一致，不会互相死锁。
func sortReleaseBatch(batch *pgrepo.ReleaseCountBatch, clients []pgrepo.ReleaseClientRow) {
	slices.SortFunc(batch.Counts, func(a, b pgrepo.ReleaseCountRow) int {
		return cmp.Or(cmp.Compare(a.ReleaseID, b.ReleaseID), cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(a.Day, b.Day), cmp.Compare(a.Value, b.Value))
	})
	slices.SortFunc(batch.Downloads, func(a, b pgrepo.ReleaseAssetDownload) int {
		return cmp.Or(cmp.Compare(a.ReleaseID, b.ReleaseID), cmp.Compare(a.AssetID, b.AssetID))
	})
	slices.SortFunc(batch.Issues, func(a, b pgrepo.ReleaseIssueRow) int {
		return cmp.Or(cmp.Compare(a.ReleaseID, b.ReleaseID), cmp.Compare(a.Day, b.Day), cmp.Compare(a.Event, b.Event), cmp.Compare(a.Method, b.Method),
			cmp.Compare(a.Stage, b.Stage), cmp.Compare(a.Status, b.Status), cmp.Compare(a.Message, b.Message), cmp.Compare(a.SDK, b.SDK), cmp.Compare(a.Brand, b.Brand))
	})
	slices.SortFunc(clients, func(a, b pgrepo.ReleaseClientRow) int {
		return cmp.Or(cmp.Compare(a.AppID, b.AppID), cmp.Compare(a.Subject, b.Subject))
	})
}

// ReleaseBulkMax 一次批量操作的版本数上限。
const ReleaseBulkMax = 50

// Bulk 对多个版本做同一个操作，逐个执行、逐个给结果。
func (s *ReleaseService) Bulk(ctx context.Context, appID int64, ids []int64, action, reason, baseURL string) ([]appdomain.ReleaseBulkResult, error) {
	if len(ids) == 0 || len(ids) > ReleaseBulkMax {
		return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("一次选择 1 到 %d 个版本", ReleaseBulkMax))
	}
	if !slices.Contains([]string{"publish", "pause", "resume", "revoke"}, action) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "未知操作")
	}
	out := make([]appdomain.ReleaseBulkResult, 0, len(ids))
	for _, id := range ids {
		var err error
		if action == "publish" {
			_, err = s.Publish(ctx, appID, id, nil, baseURL)
		} else {
			_, err = s.Transition(ctx, appID, id, action, reason, baseURL)
		}
		result := appdomain.ReleaseBulkResult{ID: id, OK: err == nil}
		if err != nil {
			result.Message = "操作失败"
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) {
				result.Message = appErr.Message
			} else {
				s.log.Warn("bulk release action failed", zap.Int64("release_id", id), zap.String("action", action), zap.Error(err))
			}
		}
		out = append(out, result)
	}
	return out, nil
}
