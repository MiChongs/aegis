package service

import (
	"context"
	"net/http"
	"time"

	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"
)

// 存储中心的两个作用域。
//
// 平台级管理平台存储源、存储池与全部应用的文件；应用级只管理该应用自有的存储源、
// 该应用的文件（含写在平台存储源里的那些）与它自己的规则。下面统一用 appID 表示作用域：
// nil 为平台级。按 ID 操作前都先经 RequireConfig / RequireMigration 核对归属，
// 不归它管的一律按不存在处理，不透露那个 ID 是否存在。

func storageScopeOf(appID *int64) string {
	if appID == nil {
		return storagedomain.ScopeGlobal
	}
	return storagedomain.ScopeApp
}

func configOwnedBy(cfg *storagedomain.Config, appID *int64) bool {
	if cfg == nil || cfg.Scope != storageScopeOf(appID) {
		return false
	}
	return appID == nil || (cfg.AppID != nil && *cfg.AppID == *appID)
}

// RequireConfig 取一个归该作用域管的存储配置。
func (s *StorageService) RequireConfig(ctx context.Context, appID *int64, id int64) (*storagedomain.Config, error) {
	cfg, err := s.pg.GetStorageConfigByScopeID(ctx, storageScopeOf(appID), appID, id)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, apperrors.New(40480, http.StatusNotFound, "存储配置不存在")
	}
	return cfg, nil
}

// AppStorageOverview 应用级存储总览。
type AppStorageOverview struct {
	AppID int64 `json:"appId"`
	// Configs 应用自有的存储源；Shared 应用还能写入的平台存储源与存储池，只列名称与能力。
	Configs []storagedomain.ConfigOverview `json:"configs"`
	Shared  []StorageWriteOption           `json:"shared"`
	// WriteTarget 不指定配置名时该应用的上传实际写到哪里。
	WriteTarget *storagedomain.WriteTargetInfo `json:"writeTarget,omitempty"`
	Migrations  []storagedomain.Migration      `json:"migrations"`
	Totals      storagedomain.Totals           `json:"totals"`
	// Files 该应用的全部文件，含写在平台存储源里的。
	Files       storagedomain.ObjectListSummary `json:"files"`
	GeneratedAt time.Time                       `json:"generatedAt"`
}

// AppOverview 应用级总览：自有存储源的用量与健康、可用的平台存储、写入目标与文件汇总。
func (s *StorageService) AppOverview(ctx context.Context, appID int64) (*AppStorageOverview, error) {
	configs, err := s.pg.ListStorageConfigs(ctx, storagedomain.ListQuery{Scope: storagedomain.ScopeApp, AppID: &appID})
	if err != nil {
		return nil, err
	}
	options, err := s.ListWriteOptions(ctx, appID)
	if err != nil {
		return nil, err
	}
	migrations, err := s.pg.ListStorageMigrations(ctx, &appID, 20)
	if err != nil {
		return nil, err
	}
	files, err := s.pg.SummarizeStorageObjects(ctx, storagedomain.ObjectListQuery{AppID: &appID})
	if err != nil {
		return nil, err
	}
	overview := &AppStorageOverview{
		AppID: appID, Shared: []StorageWriteOption{}, Migrations: migrations, Files: *files, GeneratedAt: time.Now(),
	}
	overview.Configs, overview.Totals = s.configOverviews(configs, nil, nil)
	for _, option := range options {
		if option.Scope == storagedomain.ScopeGlobal && option.Enabled {
			overview.Shared = append(overview.Shared, option)
		}
	}
	if target, err := s.DescribeWriteTarget(ctx, appID, ""); err == nil {
		overview.WriteTarget = target
	}
	return overview, nil
}
