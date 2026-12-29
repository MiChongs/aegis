package service

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	aidomain "aegis/internal/domain/ai"
	apperrors "aegis/pkg/errors"
	"go.uber.org/zap"
)

const aiChannelBusy = 40519

func validateAIChannelLimits(config aidomain.Config) error {
	for _, field := range []struct {
		key, label string
		max        int
	}{
		{aidomain.KeyRPM, "每分钟请求上限", 1_000_000},
		{aidomain.KeyMaxConcurrent, "并发请求上限", 10_000},
	} {
		if raw := config.Setting(field.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > field.max {
				return apperrors.New(40512, http.StatusBadRequest, field.label+"应为 0 到 "+strconv.Itoa(field.max)+" 之间的整数")
			}
		}
	}
	return nil
}

func aiChannelLimited(err error) bool {
	var appErr *apperrors.AppError
	return errors.As(err, &appErr) && appErr.Code == aiChannelBusy
}

// 每次尝试独立计数。长连接定期续期，进程异常退出后由数据库计时释放名额。
func runAIProviderAttempt[T any](ctx context.Context, s *AIProviderService, config aidomain.Config, call func(context.Context) (*T, error)) (*T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rpm, concurrent := config.SettingInt(aidomain.KeyRPM, 0), config.SettingInt(aidomain.KeyMaxConcurrent, 0)
	if config.ID == 0 || (rpm == 0 && concurrent == 0) {
		return call(ctx)
	}
	id, err := s.pg.AcquireAIProviderLease(ctx, config.ID, rpm, concurrent)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log.Error("检查 AI 通道限额失败", zap.Int64("configId", config.ID), zap.Error(err))
		return nil, apperrors.NewPublic(40520, http.StatusServiceUnavailable, "AI 服务暂时不可用，请稍后重试")
	}
	if id == 0 {
		return nil, apperrors.NewPublic(aiChannelBusy, http.StatusTooManyRequests, "AI 服务繁忙，请稍后重试")
	}
	if concurrent == 0 {
		return call(ctx)
	}
	attempt, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-attempt.Done():
				return
			case <-ticker.C:
				renew, stop := context.WithTimeout(attempt, 5*time.Second)
				err := s.pg.RenewAIProviderLease(renew, id)
				stop()
				if err != nil {
					if attempt.Err() == nil {
						s.log.Warn("AI 通道并发名额续期失败", zap.Int64("configId", config.ID), zap.Error(err))
					}
					cancel()
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-done
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err := s.pg.ReleaseAIProviderLease(cleanup, id, rpm > 0); err != nil {
			s.log.Warn("AI 通道并发名额将按到期时间释放", zap.Int64("configId", config.ID), zap.Error(err))
		}
	}()
	return call(attempt)
}
