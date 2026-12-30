package service

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"aegis/internal/cluster"
	systemdomain "aegis/internal/domain/system"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	riskcontrol "aegis/services/risk/control"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.uber.org/zap"
)

// RiskControlService 平台级与应用级风控开关（docs/risk-center.md#风控开关）。
//
// 判定读内存快照，业务热路径不查库。改开关时：写库 → 本实例立即换快照 → 写 etcd（risk-decision、risk-ingest watch）
// → 集群广播，其他实例收到后重读；广播丢了由 30 秒一次的重读兜底。
//
// 平台一份存 platform_settings，应用一份存 apps.settings.riskControl，后者只能经这里写：
// 通用的应用编辑接口带上这个键也不起作用（见 applyAppMutation），否则有应用编辑权限的人就能绕过开关权限。
type RiskControlService struct {
	log  *zap.Logger
	pg   *pgrepo.Repository
	app  *AppService
	etcd *clientv3.Client

	cur     atomic.Pointer[riskcontrol.Snapshot]
	mu      sync.Mutex // 串行化「读库 → 换快照 → 写 etcd」，避免旧的一份盖住新的
	cluster clusterLink
}

const riskControlRefresh = 30 * time.Second

// NewRiskControlService 新建；risk 提供 etcd 连接（没接风控平台时为空，开关仍管主服务里的风控）
func NewRiskControlService(log *zap.Logger, pg *pgrepo.Repository, app *AppService, risk *RiskService) *RiskControlService {
	s := &RiskControlService{log: log, pg: pg, app: app}
	if risk != nil {
		s.etcd = risk.etcd
	}
	return s
}

// SetCluster 订阅其他实例的开关变更
func (s *RiskControlService) SetCluster(c *cluster.Cluster) {
	if c == nil {
		return
	}
	s.cluster.set(c)
	c.Subscribe(cluster.TopicRiskControl, func([]byte) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.Refresh(ctx); err != nil {
			s.log.Warn("按集群广播重读风控开关失败", zap.Error(err))
		}
	})
}

// Start 先读一遍再定时重读，直到 ctx 结束
func (s *RiskControlService) Start(ctx context.Context) {
	if s == nil {
		return
	}
	if err := s.Refresh(ctx); err != nil {
		s.log.Warn("风控开关首次读取失败，暂按全部开启", zap.Error(err))
	}
	go func() {
		t := time.NewTicker(riskControlRefresh)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
					s.log.Warn("风控开关重读失败，沿用上一份", zap.Error(err))
				}
			}
		}
	}()
}

// Refresh 从数据库重读全部开关并换上；etcd 里的不一致时补写
func (s *RiskControlService) Refresh(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshLocked(ctx)
}

func (s *RiskControlService) refreshLocked(ctx context.Context) error {
	platform, err := s.loadPlatform(ctx)
	if err != nil {
		return err
	}
	rows, err := s.pg.ListAppRiskControls(ctx)
	if err != nil {
		return err
	}
	snap := &riskcontrol.Snapshot{Platform: platform, Apps: make(map[int64]riskcontrol.Settings, len(rows))}
	for id, raw := range rows {
		app, err := riskcontrol.Parse(raw)
		if err != nil {
			s.log.Warn("应用的风控开关无法解析，按全部开启", zap.Int64("appid", id), zap.Error(err))
			continue
		}
		snap.Apps[id] = app
	}
	s.cur.Store(snap)
	if s.etcd != nil {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := riskcontrol.Publish(cctx, s.etcd, snap); err != nil {
			s.log.Warn("风控开关写入 etcd 失败，下次重读时补写", zap.Error(err))
		}
	}
	return nil
}

func (s *RiskControlService) loadPlatform(ctx context.Context) (riskcontrol.Settings, error) {
	record, err := s.pg.GetPlatformSetting(ctx, riskcontrol.PlatformSettingKey)
	if err != nil || record == nil {
		return riskcontrol.Default(), err
	}
	return riskcontrol.Parse(record.Value)
}

// Snapshot 当前快照；没读到过时为 nil（判定方法在 nil 上全部放开）
func (s *RiskControlService) Snapshot() *riskcontrol.Snapshot {
	if s == nil {
		return nil
	}
	return s.cur.Load()
}

// Allow 某应用的某个模块是否生效；appID 为 0 时只看平台
func (s *RiskControlService) Allow(appID int64, module string) bool {
	return s.Snapshot().Allow(appID, module)
}

// RiskControlView 开关与判定结果
type RiskControlView struct {
	AppID    int64                          `json:"appId,omitempty"`
	Settings riskcontrol.Settings           `json:"settings"`
	Platform *RiskControlPlatformBrief      `json:"platform,omitempty"`
	Modules  []riskcontrol.ModuleSpec       `json:"modules"`
	Verdicts map[string]riskcontrol.Verdict `json:"verdicts"`
	// Apps 平台视图才有：改过开关的应用
	Apps []RiskControlApp `json:"apps,omitempty"`
	// Connected 风控平台是否接上；没接上时场景决策与行为分析不工作
	Connected bool `json:"connected"`
}

// RiskControlPlatformBrief 应用侧看到的平台开关：只有开没开，不带原因与操作人
type RiskControlPlatformBrief struct {
	Enabled bool            `json:"enabled"`
	Modules map[string]bool `json:"modules"`
}

// RiskControlApp 一个应用的开关
type RiskControlApp struct {
	AppID    int64                `json:"appId"`
	Settings riskcontrol.Settings `json:"settings"`
}

// PlatformView 平台开关，连同改过开关的应用
func (s *RiskControlService) PlatformView(ctx context.Context) (*RiskControlView, error) {
	settings, err := s.loadPlatform(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pg.ListAppRiskControls(ctx)
	if err != nil {
		return nil, err
	}
	view := &RiskControlView{Settings: settings, Modules: riskcontrol.Modules(), Verdicts: riskcontrol.Effective(settings, nil), Connected: s.etcd != nil}
	for id, raw := range rows {
		if app, err := riskcontrol.Parse(raw); err == nil && !app.IsDefault() {
			view.Apps = append(view.Apps, RiskControlApp{AppID: id, Settings: app})
		}
	}
	slices.SortFunc(view.Apps, func(a, b RiskControlApp) int { return cmp.Compare(a.AppID, b.AppID) })
	return view, nil
}

// AppView 应用开关，连同平台那一层的结果
func (s *RiskControlService) AppView(ctx context.Context, appID int64) (*RiskControlView, error) {
	platform, err := s.loadPlatform(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := s.pg.GetAppRiskControl(ctx, appID)
	if err != nil {
		return nil, err
	}
	settings, err := riskcontrol.Parse(raw)
	if err != nil {
		return nil, err
	}
	return &RiskControlView{AppID: appID, Settings: settings, Platform: &RiskControlPlatformBrief{Enabled: platform.Enabled, Modules: platform.Modules},
		Modules: riskcontrol.Modules(), Verdicts: riskcontrol.Effective(platform, &settings), Connected: s.etcd != nil}, nil
}

// UpdatePlatform 改平台开关
func (s *RiskControlService) UpdatePlatform(ctx context.Context, adminID *int64, operator string, patch riskcontrol.Patch) (*RiskControlView, error) {
	if patch.ScenesOff != nil {
		return nil, apperrors.New(40000, http.StatusBadRequest, "平台场景请用发布与下线控制")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.loadPlatform(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := nextRiskControl(current, patch, operator)
	if err != nil {
		return nil, err
	}
	if _, err := s.pg.UpsertPlatformSetting(ctx, systemdomain.SettingRecord{Key: riskcontrol.PlatformSettingKey, Value: raw, UpdatedBy: adminID}); err != nil {
		return nil, err
	}
	s.changed(ctx)
	return s.PlatformView(ctx)
}

// UpdateApp 改应用开关
func (s *RiskControlService) UpdateApp(ctx context.Context, appID int64, operator string, patch riskcontrol.Patch) (*RiskControlView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.pg.GetAppRiskControl(ctx, appID)
	if err != nil {
		return nil, err
	}
	current, err := riskcontrol.Parse(stored)
	if err != nil {
		return nil, err
	}
	raw, err := nextRiskControl(current, patch, operator)
	if err != nil {
		return nil, err
	}
	if err := s.pg.SaveAppRiskControl(ctx, appID, raw); err != nil {
		return nil, err
	}
	if s.app != nil {
		s.app.invalidateAppCache(ctx, appID)
	}
	s.changed(ctx)
	return s.AppView(ctx, appID)
}

func nextRiskControl(current riskcontrol.Settings, patch riskcontrol.Patch, operator string) (json.RawMessage, error) {
	next, err := current.Apply(patch)
	if err != nil {
		return nil, apperrors.New(40000, http.StatusBadRequest, err.Error())
	}
	now := time.Now().UTC()
	next.UpdatedBy, next.UpdatedAt = operator, &now
	return json.Marshal(next)
}

// changed 写库之后换快照并通知其他实例。换快照失败不算这次修改失败：已经落库，下次重读会跟上
func (s *RiskControlService) changed(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)
	if err := s.refreshLocked(ctx); err != nil {
		s.log.Warn("风控开关已保存，换上新快照失败", zap.Error(err))
	}
	s.cluster.publish(s.log, cluster.TopicRiskControl, struct{}{})
}
