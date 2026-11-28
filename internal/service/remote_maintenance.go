package service

import (
	"context"
	"time"

	"go.uber.org/zap"

	remote "aegis/internal/domain/remote"
	pgrepo "aegis/internal/repository/postgres"
)

// 后台维护（API 进程，多副本下由集群租约 remote.maintain 选一个实例执行）：
//
//	每 30 秒   会合节点 90 秒没心跳 → 它报告在线的设备记为离线（推 remote.devices offline）；
//	           会话收尾推断（remote.SessionClock / InferEnd：双方都没报告时按事件推断结束时间）
//	每 10 分钟 过期禁令删除、封禁到期清空、旧命令与旧事件删除
//
// 节点 45 秒无心跳不再分配新会话，这在选节点时实时判定（remote.NodeCandidate.Fresh），不需要后台改状态。

// Start 启动后台维护。
func (s *RemoteService) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(remoteMaintainEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.closeCh:
				return
			case <-ticker.C:
				if s.maintainTask.owned() {
					s.Maintain(ctx)
				}
			}
		}
	}()
}

// Close 停止后台维护。
func (s *RemoteService) Close(context.Context) { s.closeOnce.Do(func() { close(s.closeCh) }) }

// Maintain 跑一轮维护（测试直接调用）。
func (s *RemoteService) Maintain(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	now := s.clock()
	s.sweepPresence(ctx, now)
	s.inferSessions(ctx, now)
	if s.lastCleanup.IsZero() || now.Sub(s.lastCleanup) >= remoteCleanupEvery {
		s.lastCleanup = now
		res, err := s.pg.CleanupRemote(ctx, now, s.retention, 5000)
		if err != nil {
			s.log.Warn("远控清理失败", zap.Error(err))
		} else if res.Blocks+res.Bans+res.Commands+res.Events > 0 {
			s.log.Info("远控清理", zap.Int64("blocks", res.Blocks), zap.Int64("bans", res.Bans),
				zap.Int64("commands", res.Commands), zap.Int64("events", res.Events))
		}
	}
}

func (s *RemoteService) sweepPresence(ctx context.Context, now time.Time) {
	changes, err := s.pg.SweepRemotePresence(ctx, now, remoteBatch)
	if err != nil {
		s.log.Warn("远控设备离线扫描失败", zap.Error(err))
		return
	}
	for _, c := range changes {
		s.publishDevices(ctx, c.AppID, c.OwnerUserID, c.DeviceID, remote.DeviceOffline)
	}
}

// inferSessions 双方都没报告结束的会话，按事件推断能不能收尾。每轮至多翻 10 页。
func (s *RemoteService) inferSessions(ctx context.Context, now time.Time) {
	after := time.Time{}
	for page := 0; page < 10; page++ {
		sessions, err := s.pg.ListOpenRemoteSessions(ctx, pgrepo.RemoteOpenSessionFilter{After: after, Limit: remoteBatch})
		if err != nil {
			s.log.Warn("远控会话收尾扫描失败", zap.Error(err))
			return
		}
		for _, session := range sessions {
			after = session.CreatedAt
			end, reason, ok := remote.InferEnd(session.Clock(), now)
			if !ok {
				continue
			}
			updated, changed, err := s.pg.EndRemoteSession(ctx, session.AppID, session.SID, remote.EndedByInferred, reason, end)
			if err != nil {
				s.log.Warn("远控会话收尾失败", zap.String("sid", session.SID), zap.Error(err))
				continue
			}
			if changed && updated != nil && updated.StartedAt != nil {
				s.publishSession(ctx, *updated, "ended")
			}
		}
		if len(sessions) < remoteBatch {
			return
		}
	}
}
