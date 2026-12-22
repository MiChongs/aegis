package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	authdomain "aegis/internal/domain/auth"
	platformdomain "aegis/internal/domain/platform"
	plugindomain "aegis/internal/domain/plugin"
	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

type storageProvider interface {
	Name() string
	HealthCheck(ctx context.Context, cfg *storagedomain.Config) (map[string]any, error)
	Upload(ctx context.Context, cfg *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error)
	Open(ctx context.Context, cfg *storagedomain.Config, objectKey string) (*storagedomain.ObjectReader, error)
	PublicURL(ctx context.Context, cfg *storagedomain.Config, objectKey string, expiresIn time.Duration) (string, error)
}

type StorageService struct {
	log        *zap.Logger
	pg         *pgrepo.Repository
	redis      *redislib.Client
	keyPrefix  string
	httpClient *http.Client
	plugin     *PluginService
	// governance 平台治理判定：只挡写入，读取与下载始终放行
	governance *PlatformGovernanceService
	// links 代理地址的签名器，见 storage_link_token.go
	links *storageLinkSigner
	// pools 存储池运行时：健康记录、退避、用量缓存，见 storage_pool.go
	pools *storagePoolEngine
	// s3 / r2 常驻：它们按配置指纹缓存 SDK 客户端，每次新建 provider 缓存就白存了。
	s3 *s3StorageProvider
	r2 *s3StorageProvider
	// migrations 进行中的迁移任务，见 storage_migration.go
	migrations *storageMigrationRunner
	// cloudflareBaseURL / cloudflareHTTP Cloudflare API 的地址与客户端；空即官方地址与出海网关（测试注入假服务）。
	cloudflareBaseURL string
	cloudflareHTTP    *http.Client

	// credentials 网盘登录凭据的缓存与续期写回；drives 常驻，保留接口限速与账号信息缓存
	credentials *storageCredentials
	drives      map[string]storageProvider

	stopOnce sync.Once
	stop     chan struct{}

	// clusterState 多副本协调：后台任务判定、迁移控制广播，见 storage_cluster.go
	clusterState storageClusterState
}

// SetLinkSigningKey 注入平台主密钥（bootstrap 中调用）。不注入时用进程内随机密钥，
// 签出的地址重启即失效 —— 只适合测试。
func (s *StorageService) SetLinkSigningKey(masterKey string) {
	if strings.TrimSpace(masterKey) != "" {
		s.links = newStorageLinkSigner(masterKey)
	}
}

// SetGovernanceService 注入平台治理服务（bootstrap 中调用）。
func (s *StorageService) SetGovernanceService(g *PlatformGovernanceService) { s.governance = g }

// SetPluginService 注入插件服务
func (s *StorageService) SetPluginService(p *PluginService) {
	s.plugin = p
}

func NewStorageService(log *zap.Logger, pg *pgrepo.Repository, redis *redislib.Client, keyPrefix string) *StorageService {
	service := &StorageService{
		log:       log,
		pg:        pg,
		redis:     redis,
		keyPrefix: keyPrefix,
		links:     newEphemeralStorageLinkSigner(),
		pools:     newStoragePoolEngine(),
		s3:        newS3StorageProvider(nil),
		r2:        newR2Provider(),
		stop:      make(chan struct{}),
		httpClient: &http.Client{
			// 不设总时限：安装包的上传下载可能要几十分钟，时限由每次调用的上下文给。
			Transport: newStorageOutboundTransport(),
		},
	}
	service.credentials = newStorageCredentials(log, pg, redis, keyPrefix)
	service.credentials.invalidate = service.invalidateResolvedCache
	service.drives = map[string]storageProvider{
		storagedomain.ProviderOpenList: newOpenListProvider(service.httpClient, service.credentials),
		storagedomain.ProviderYun139:   newDriveProvider(newYun139Driver(service.httpClient, service.credentials), service.httpClient, redis, keyPrefix),
		storagedomain.ProviderPan123:   newDriveProvider(newPan123Driver(service.httpClient, service.credentials), service.httpClient, redis, keyPrefix),
		storagedomain.ProviderAlipan:   newDriveProvider(newAlipanDriver(service.httpClient, service.credentials), service.httpClient, redis, keyPrefix),
	}
	service.migrations = newStorageMigrationRunner(service)
	return service
}

// EnsureDefaultLocalConfig 确保存在至少一个可用的全局存储配置，如果没有则自动创建本地存储
func (s *StorageService) EnsureDefaultLocalConfig(ctx context.Context, baseURL string) error {
	// 检查是否已有全局默认配置
	existing, err := s.pg.ResolveStorageConfig(ctx, 0, "", "")
	if err == nil && existing != nil {
		return nil // 已有可用配置，无需创建
	}

	rootDir := "data/storage"
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return fmt.Errorf("创建本地存储目录失败: %w", err)
	}

	storageBaseURL := strings.TrimRight(baseURL, "/") + "/api/storage/proxy"

	item := storagedomain.Config{
		Scope:         storagedomain.ScopeGlobal,
		Provider:      storagedomain.ProviderLocal,
		ConfigName:    "local-default",
		AccessMode:    storagedomain.AccessPrivate,
		Enabled:       true,
		IsDefault:     true,
		ProxyDownload: true,
		BaseURL:       storageBaseURL,
		Description:   "系统自动创建的本地存储（启动时无可用存储配置时生成）",
		ConfigData:    map[string]any{"root_dir": rootDir},
	}

	_, err = s.pg.UpsertStorageConfig(ctx, item)
	if err != nil {
		return fmt.Errorf("创建默认本地存储配置失败: %w", err)
	}

	s.log.Info("已自动创建默认本地存储配置",
		zap.String("root_dir", rootDir),
		zap.String("config_name", "local-default"),
	)
	return nil
}

func (s *StorageService) ListConfigs(ctx context.Context, scope string, appID *int64, provider string) ([]storagedomain.Config, error) {
	if err := s.validateScopeApp(scope, appID); err != nil {
		return nil, err
	}
	if scope == storagedomain.ScopeApp && appID != nil {
		if _, err := s.requireApp(ctx, *appID); err != nil {
			return nil, err
		}
	}
	return s.pg.ListStorageConfigs(ctx, storagedomain.ListQuery{Scope: scope, AppID: appID, Provider: provider})
}

func (s *StorageService) Detail(ctx context.Context, scope string, appID *int64, id int64) (*storagedomain.Config, error) {
	if err := s.validateScopeApp(scope, appID); err != nil {
		return nil, err
	}
	if scope == storagedomain.ScopeApp && appID != nil {
		if _, err := s.requireApp(ctx, *appID); err != nil {
			return nil, err
		}
	}
	item, err := s.pg.GetStorageConfigByScopeID(ctx, scope, appID, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, apperrors.New(40480, http.StatusNotFound, "存储配置不存在")
	}
	return item, nil
}

func (s *StorageService) Save(ctx context.Context, mutation storagedomain.ConfigMutation) (*storagedomain.Config, error) {
	scope := strings.TrimSpace(mutation.Scope)
	if scope == "" {
		scope = storagedomain.ScopeApp
	}
	if err := s.validateScopeApp(scope, mutation.AppID); err != nil {
		return nil, err
	}
	if scope == storagedomain.ScopeApp && mutation.AppID != nil {
		if _, err := s.requireApp(ctx, *mutation.AppID); err != nil {
			return nil, err
		}
	}

	if mutation.ID > 0 {
		// 与网盘凭据的续期互斥，免得把刚换新的凭据改回旧值。
		lockCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		unlock := s.credentials.lockConfig(lockCtx, mutation.ID)
		defer cancel()
		defer unlock()
	}
	current, err := s.pg.GetStorageConfigByScopeID(ctx, scope, mutation.AppID, mutation.ID)
	if err != nil {
		return nil, err
	}
	if mutation.ID > 0 && current == nil {
		return nil, apperrors.New(40480, http.StatusNotFound, "存储配置不存在")
	}
	item := storagedomain.Config{
		ID:            mutation.ID,
		Scope:         scope,
		AppID:         mutation.AppID,
		Provider:      storagedomain.ProviderS3,
		ConfigName:    "default",
		AccessMode:    storagedomain.AccessPublic,
		Enabled:       true,
		IsDefault:     mutation.ID == 0,
		ProxyDownload: true,
		RootPath:      "",
		ConfigData:    map[string]any{},
	}
	if current != nil {
		item = *current
	}
	if mutation.Provider != nil {
		item.Provider = strings.TrimSpace(*mutation.Provider)
	}
	if mutation.ConfigName != nil {
		item.ConfigName = strings.TrimSpace(*mutation.ConfigName)
	}
	if mutation.AccessMode != nil {
		item.AccessMode = strings.TrimSpace(*mutation.AccessMode)
	}
	if mutation.Enabled != nil {
		item.Enabled = *mutation.Enabled
	}
	if mutation.IsDefault != nil {
		item.IsDefault = *mutation.IsDefault
	}
	if mutation.ProxyDownload != nil {
		item.ProxyDownload = *mutation.ProxyDownload
	}
	if mutation.BaseURL != nil {
		item.BaseURL = strings.TrimSpace(*mutation.BaseURL)
	}
	if mutation.RootPath != nil {
		item.RootPath = normalizeRootPath(*mutation.RootPath)
	}
	if mutation.Description != nil {
		item.Description = strings.TrimSpace(*mutation.Description)
	}
	if mutation.ConfigData != nil {
		// 密钥字段留空表示不修改：编辑表单拿不到密钥原值（出网已抹除），提交时也就不会带。
		if current != nil && current.Provider == item.Provider {
			item.ConfigData = storagedomain.MergeSecrets(item.Provider, mutation.ConfigData, current.ConfigData)
		} else {
			item.ConfigData = mutation.ConfigData
		}
	}
	if item.Scope == storagedomain.ScopeGlobal {
		item.AppID = nil
	}
	if strings.TrimSpace(item.ConfigName) == "" {
		return nil, apperrors.New(40080, http.StatusBadRequest, "存储配置名称不能为空")
	}
	if !isSupportedStorageProvider(item.Provider) {
		return nil, apperrors.New(40081, http.StatusBadRequest, "存储提供商不受支持")
	}
	if !isSupportedAccessMode(item.AccessMode) {
		return nil, apperrors.New(40082, http.StatusBadRequest, "存储访问模式无效")
	}
	if err := applyDownloadMode(&item, mutation, current == nil); err != nil {
		return nil, err
	}
	if item.ConfigData == nil {
		item.ConfigData = map[string]any{}
	}
	if _, err := s.buildProvider(&item); err != nil {
		return nil, err
	}
	if item.Provider == storagedomain.ProviderR2 && item.AccessMode == storagedomain.AccessPublic &&
		!item.ProxyDownload && strings.TrimSpace(item.BaseURL) == "" {
		return nil, apperrors.New(42284, http.StatusUnprocessableEntity,
			"R2 的 S3 端点不对外公开：公开地址需要填写公开访问域名（自定义域名或 r2.dev 子域），否则请选择直链跳转或代理转发")
	}
	saved, err := s.pg.UpsertStorageConfig(ctx, item)
	if err != nil {
		return nil, err
	}
	s.invalidateResolvedCache(ctx, saved)
	return saved, nil
}

// applyDownloadMode 定下载方式。mutation.DownloadMode 优先；只给了 ProxyDownload 时，
// true 保留已有的直链跳转，false 表示公开地址；新建且都没给时用提供商的默认方式。
func applyDownloadMode(item *storagedomain.Config, mutation storagedomain.ConfigMutation, creating bool) error {
	meta, _ := storagedomain.ProviderByName(item.Provider)
	switch {
	case mutation.DownloadMode != nil:
		if !item.SetDownloadMode(strings.TrimSpace(*mutation.DownloadMode)) {
			return apperrors.New(42301, http.StatusUnprocessableEntity, "下载方式无效：可选代理转发、直链跳转；公开地址只用于公开访问的存储")
		}
	case creating && mutation.ProxyDownload == nil && meta.DefaultDownloadMode != "":
		item.SetDownloadMode(meta.DefaultDownloadMode)
	default:
		item.NormalizeDownload()
	}
	if item.DownloadMode == storagedomain.DownloadRedirect && !meta.Capabilities.DirectLink {
		return apperrors.New(42300, http.StatusUnprocessableEntity, meta.Name+"不支持直链跳转，请选择代理转发")
	}
	if item.DownloadMode == storagedomain.DownloadPublic && meta.NoPublicURL {
		return apperrors.New(42300, http.StatusUnprocessableEntity, meta.Name+"没有公开文件地址，请选择直链跳转或代理转发")
	}
	return nil
}

func (s *StorageService) Delete(ctx context.Context, scope string, appID *int64, id int64) error {
	if err := s.validateScopeApp(scope, appID); err != nil {
		return err
	}
	item, err := s.pg.GetStorageConfigByScopeID(ctx, scope, appID, id)
	if err != nil {
		return err
	}
	if item == nil {
		return apperrors.New(40480, http.StatusNotFound, "存储配置不存在")
	}
	deleted, err := s.pg.DeleteStorageConfig(ctx, scope, appID, id)
	if err != nil {
		return err
	}
	if !deleted {
		return apperrors.New(40480, http.StatusNotFound, "存储配置不存在")
	}
	s.invalidateResolvedCache(ctx, item)
	if s.plugin != nil {
		go s.plugin.ExecuteHook(context.Background(), HookFileDeleted, map[string]any{
			"configId": id, "scope": scope, "provider": item.Provider,
		}, plugindomain.HookMetadata{})
	}
	return nil
}

func (s *StorageService) TestConfig(ctx context.Context, scope string, appID *int64, id int64) (*storagedomain.TestResult, error) {
	item, err := s.Detail(ctx, scope, appID, id)
	if err != nil {
		return nil, err
	}
	provider, err := s.buildProvider(item)
	if err != nil {
		return nil, err
	}
	meta, err := provider.HealthCheck(ctx, item)
	if err != nil {
		return nil, apperrors.New(50080, http.StatusBadGateway, "存储配置测试失败")
	}
	return &storagedomain.TestResult{
		Success:  true,
		Provider: item.Provider,
		Scope:    item.Scope,
		AppID:    item.AppID,
		Message:  "存储配置可用",
		Metadata: meta,
	}, nil
}

func (s *StorageService) Upload(ctx context.Context, session *authdomain.Session, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	if session == nil {
		return nil, apperrors.New(40180, http.StatusUnauthorized, "未认证")
	}
	return s.UploadForApp(ctx, session.AppID, input)
}

func (s *StorageService) UploadForApp(ctx context.Context, appID int64, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	// 治理判定放在 UploadForApp 而不是 Upload：所有上传入口（用户上传 / 头像 /
	// 管理端代传）最终都收口到这里，挂在这里才不会漏。
	if s.governance != nil {
		if err := s.governance.EnsureCapability(appID, platformdomain.CapabilityStorage); err != nil {
			return nil, err
		}
	}
	target, err := s.resolveWriteTarget(ctx, appID, input.ConfigName)
	if err != nil {
		return nil, err
	}
	if target.pool != nil {
		return s.uploadToPool(ctx, appID, target.pool, input)
	}
	return s.uploadWithConfig(ctx, appID, target.config, input)
}

func (s *StorageService) CreateObjectLink(ctx context.Context, session *authdomain.Session, req storagedomain.LinkRequest) (*storagedomain.LinkResult, string, error) {
	if session == nil {
		return nil, "", apperrors.New(40180, http.StatusUnauthorized, "未认证")
	}
	return s.CreateObjectLinkForApp(ctx, session.AppID, req)
}

func (s *StorageService) CreateObjectLinkForApp(ctx context.Context, appID int64, req storagedomain.LinkRequest) (*storagedomain.LinkResult, string, error) {
	target, err := s.resolveWriteTarget(ctx, appID, req.ConfigName)
	if err != nil {
		return nil, "", err
	}
	// 写入目标是池时，对象可能落在任何一个成员里：逐个成员按索引找。
	candidates := []*storagedomain.Config{target.config}
	if target.pool != nil {
		configs, err := s.poolConfigs(ctx, target.pool)
		if err != nil {
			return nil, "", err
		}
		candidates = candidates[:0]
		for _, member := range target.pool.Members {
			if cfg := configs[member.ConfigID]; cfg != nil {
				candidates = append(candidates, cfg)
			}
		}
	}
	for _, cfg := range candidates {
		objectKey := normalizeObjectKey(cfg.RootPath, req.ObjectKey)
		if err := validateStorageObjectKey(objectKey); err != nil {
			return nil, "", err
		}
		indexed, err := s.pg.GetStorageObjectByKey(ctx, cfg.ID, appID, objectKey)
		if err != nil {
			return nil, "", err
		}
		if indexed != nil && indexed.Status == "active" {
			return s.signObjectLink(ctx, appID, cfg, objectKey, req.Download, strings.TrimSpace(req.FileName), req.ExpiresIn)
		}
	}
	return nil, "", apperrors.New(40482, http.StatusNotFound, "存储对象不存在")
}

func (s *StorageService) uploadWithConfig(ctx context.Context, appID int64, cfg *storagedomain.Config, input storagedomain.UploadInput) (*storagedomain.StoredObject, error) {
	provider, err := s.buildProvider(cfg)
	if err != nil {
		return nil, err
	}
	input.AppID = appID
	input.ObjectKey = strings.TrimSpace(input.ObjectKey)
	if input.ObjectKey == "" {
		input.ObjectKey = buildUploadedObjectKey(input.FileName)
	}
	input.ObjectKey = normalizeObjectKey(cfg.RootPath, input.ObjectKey)
	if err := validateStorageObjectKey(input.ObjectKey); err != nil {
		return nil, err
	}
	// 类型以魔数为准。声明值只在识别不出来时兜底 —— content_type 这一列
	// 被筛选、图标、缩略图与代理下载的 Content-Type 一起消费，
	// 信调用方等于让上传方决定这些行为。
	var masqueradedAs string
	input.Content, input.ContentType, masqueradedAs = resolveUploadContentType(input.Content, input.ContentType, input.FileName)
	if masqueradedAs != "" {
		s.log.Warn("上传内容的真实类型与声明不符，以魔数为准",
			zap.Int64("appid", appID), zap.Int64("config_id", cfg.ID),
			zap.String("declared", masqueradedAs), zap.String("detected", input.ContentType),
			zap.String("file_name", input.FileName))
	}
	if !input.SkipRules {
		if err := s.enforceUploadRules(ctx, appID, cfg, input); err != nil {
			return nil, err
		}
	}

	started := time.Now()
	item, err := provider.Upload(ctx, cfg, input)
	s.forgetDirectLink(ctx, cfg.ID, input.ObjectKey)
	if err != nil {
		s.log.Warn("storage upload failed", zap.Int64("appid", appID), zap.Int64("config_id", cfg.ID), zap.String("provider", cfg.Provider), zap.Error(err))
		s.recordBackendFailure(ctx, cfg, err)
		// 503 而不是 502：Cloudflare 会把源站的 502 换成自己的 HTML 错误页，客户端拿不到错误码。
		return nil, &storageBackendError{AppError: apperrors.New(50081, http.StatusServiceUnavailable, "文件上传失败"), cause: err}
	}
	s.recordBackendSuccess(ctx, cfg, time.Since(started))
	if item.Size <= 0 && input.ContentLength > 0 {
		item.Size = input.ContentLength
	}
	item.ConfigID = cfg.ID
	item.Provider = cfg.Provider
	item.AccessMode = cfg.AccessMode
	item.ProxyRequired = cfg.AccessMode == storagedomain.AccessPrivate || cfg.ProxyDownload
	if item.ProxyRequired {
		// 提供商给的 URL 在这里没用：本地存储拼的是 BaseURL+对象键（打到 :ticket 路由上必然 404），
		// 私有桶的直链没有凭证读不了。上传方会把这个地址存下来，所以交永久地址。
		token, err := s.links.Encode(storageLinkClaims{ConfigID: cfg.ID, ObjectKey: item.Key, AppID: appID})
		if err != nil {
			return nil, err
		}
		item.URL = StorageProxyPath(token)
	}

	// 写入文件索引表（storage_objects），用于文件管理、用量统计
	meta := make(map[string]any, len(input.Metadata)+1)
	for k, v := range input.Metadata {
		meta[k] = v
	}
	if masqueradedAs != "" {
		// 留证而不只是打日志：控制台的文件详情会把它显示成一条告警。
		// 只记日志的话，事后没法回答「哪些文件谎报过类型」。
		meta["aegis:declaredContentType"] = masqueradedAs
	}
	uploaderType := input.UploaderType
	if uploaderType == "" {
		uploaderType = "user"
	}
	_, _ = s.pg.IndexStorageObject(ctx, storagedomain.StorageObject{
		ConfigID:     cfg.ID,
		AppID:        &appID,
		ObjectKey:    item.Key,
		FileName:     item.FileName,
		ContentType:  item.ContentType,
		Size:         item.Size,
		ETag:         item.ETag,
		UploadedBy:   input.UploadedBy,
		UploaderType: uploaderType,
		Status:       "active",
		Metadata:     meta,
	})

	if s.plugin != nil {
		go s.plugin.ExecuteHook(context.Background(), HookFileUploaded, map[string]any{
			"appId": appID, "objectKey": item.Key, "configId": cfg.ID, "provider": cfg.Provider,
		}, plugindomain.HookMetadata{AppID: &appID})
	}
	return item, nil
}

// CreateIndexedObjectLink 为索引表（storage_objects）里的对象签发访问链接。
//
// 与 CreateObjectLinkForApp 的区别只有一点，但很关键：那条链路收的是**相对**
// 对象键，要先拼上配置的 root_path；这里收的是索引表里存的键，**已经含**
// root_path。再走一次 normalizeObjectKey 会把前缀重复一遍，签出来的地址必然 404。
func (s *StorageService) CreateIndexedObjectLink(ctx context.Context, appID int64, configID int64, objectKey string, download bool, fileName string, expiresIn time.Duration) (*storagedomain.LinkResult, string, error) {
	cfg, err := s.pg.GetStorageConfigByID(ctx, configID)
	if err != nil {
		return nil, "", err
	}
	if cfg == nil || !cfg.Enabled {
		return nil, "", apperrors.New(40482, http.StatusNotFound, "未配置可用存储服务")
	}
	return s.signObjectLink(ctx, appID, cfg, objectKey, download, fileName, expiresIn)
}

// signObjectLink 为**已归一化**的对象键签发访问链接（公开直链或代理票据）
func (s *StorageService) signObjectLink(ctx context.Context, appID int64, cfg *storagedomain.Config, objectKey string, download bool, fileName string, expiresIn time.Duration) (*storagedomain.LinkResult, string, error) {
	if objectKey == "" {
		return nil, "", apperrors.New(40083, http.StatusBadRequest, "对象路径不能为空")
	}
	if err := validateStorageObjectKey(objectKey); err != nil {
		return nil, "", err
	}
	if expiresIn <= 0 {
		expiresIn = 10 * time.Minute
	}
	if expiresIn > storageLinkMaxTTL {
		expiresIn = storageLinkMaxTTL
	}

	result := &storagedomain.LinkResult{
		ConfigID:      cfg.ID,
		Provider:      cfg.Provider,
		Key:           objectKey,
		AccessMode:    cfg.AccessMode,
		ProxyRequired: cfg.AccessMode == storagedomain.AccessPrivate || cfg.ProxyDownload,
		ExpiresAt:     time.Now().Add(expiresIn),
	}
	if cfg.AccessMode == storagedomain.AccessPublic && !cfg.ProxyDownload {
		provider, err := s.buildProvider(cfg)
		if err != nil {
			return nil, "", err
		}
		link, err := s.publicObjectURL(ctx, cfg, provider, objectKey, expiresIn, false)
		if err != nil {
			return nil, "", apperrors.New(50082, http.StatusServiceUnavailable, "生成文件地址失败")
		}
		result.URL = link
		result.ProxyRequired = false
		return result, "", nil
	}

	ticketID, err := s.links.Encode(storageLinkClaims{
		ConfigID:  cfg.ID,
		ObjectKey: objectKey,
		AppID:     appID,
		Download:  download,
		FileName:  fileName,
		ExpiresAt: result.ExpiresAt.Unix(),
	})
	if err != nil {
		return nil, "", err
	}
	return result, ticketID, nil
}

// PermanentObjectLink 为 storage:// 引用里的对象给出**永久**访问地址。
//
// 横幅、发布包、工单附件这些地址会被客户端、缓存和人存下来，所以不能有时效。
// objectKey 是引用里存的完整键（已含 root_path），与 CreateIndexedObjectLink 同一口径 ——
// 原来这几处走的 CreateObjectLinkByConfigID 会把 root_path 再拼一遍，配了 root_path 就 404。
//
// 公开且不走代理的配置直接给提供商直链；其余给相对路径 `/api/storage/proxy/{token}`，
// 需要绝对地址的调用方自己拼 baseURL。
func (s *StorageService) PermanentObjectLink(ctx context.Context, appID int64, configID int64, objectKey string, download bool, fileName string) (string, error) {
	cfg, err := s.pg.GetStorageConfigByID(ctx, configID)
	if err != nil {
		return "", err
	}
	// 停用但设了读取转向的配置（迁移走了）照样给代理地址：读取会转去目标配置。
	if cfg == nil || (!cfg.Enabled && cfg.RedirectConfigID == nil) {
		return "", apperrors.New(40482, http.StatusNotFound, "未配置可用存储服务")
	}
	if err := validateStorageObjectKey(objectKey); err != nil {
		return "", err
	}
	if cfg.Enabled && cfg.AccessMode == storagedomain.AccessPublic && !cfg.ProxyDownload {
		provider, err := s.buildProvider(cfg)
		if err != nil {
			return "", err
		}
		link, err := s.publicObjectURL(ctx, cfg, provider, objectKey, 0, true)
		if err != nil {
			return "", apperrors.New(50082, http.StatusServiceUnavailable, "生成文件地址失败")
		}
		if link != "" {
			return link, nil
		}
		// 开了 CDN 签名：直链有时效，永久地址只能走代理。
	}
	token, err := s.links.Encode(storageLinkClaims{
		ConfigID:  cfg.ID,
		ObjectKey: objectKey,
		AppID:     appID,
		Download:  download,
		FileName:  strings.TrimSpace(fileName),
	})
	if err != nil {
		return "", err
	}
	return StorageProxyPath(token), nil
}

// StorageProxyPath 代理地址的相对路径。
func StorageProxyPath(token string) string {
	return "/api/storage/proxy/" + url.PathEscape(token)
}

// OpenProxyObject 解析代理令牌并打开对象（不做防盗链判定，内部调用用）。
func (s *StorageService) OpenProxyObject(ctx context.Context, ticketID string) (*storagedomain.ProxyTicket, *storagedomain.Config, *storagedomain.ObjectReader, error) {
	ticket, cfg, err := s.resolveProxyTicket(ctx, ticketID, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	reader, servedBy, err := s.openProxyTicket(ctx, cfg, ticket)
	if err != nil {
		return nil, nil, nil, err
	}
	return ticket, servedBy, reader, nil
}

// resolveProxyTicket 解出代理地址指向的对象与存储配置；request 非空时执行防盗链判定。
func (s *StorageService) resolveProxyTicket(ctx context.Context, ticketID string, request *ProxyRequest) (*storagedomain.ProxyTicket, *storagedomain.Config, error) {
	var ticket *storagedomain.ProxyTicket
	if isStorageLinkToken(ticketID) {
		decoded, ok := s.links.Decode(ticketID, time.Now())
		if !ok {
			return nil, nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
		}
		ticket = decoded
	} else {
		legacy, err := s.readProxyTicket(ctx, ticketID)
		if err != nil {
			return nil, nil, err
		}
		ticket = legacy
	}
	if err := validateStorageObjectKey(ticket.ObjectKey); err != nil {
		return nil, nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	cfg, err := s.pg.GetStorageConfigByID(ctx, ticket.ConfigID)
	if err != nil {
		return nil, nil, err
	}
	if cfg == nil {
		return nil, nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	if request != nil {
		if err := checkProxyAccess(s.cdnConfig(ctx, cfg.ID), *request); err != nil {
			return nil, nil, err
		}
	}
	return ticket, cfg, nil
}

func (s *StorageService) openProxyTicket(ctx context.Context, cfg *storagedomain.Config, ticket *storagedomain.ProxyTicket) (*storagedomain.ObjectReader, *storagedomain.Config, error) {
	reader, servedBy, err := s.openStoredObject(ctx, cfg, ticket.ObjectKey)
	if err == nil {
		cfg = servedBy
	}
	if err != nil {
		s.log.Warn("storage proxy open failed", zap.Int64("config_id", cfg.ID), zap.String("provider", cfg.Provider), zap.String("key", ticket.ObjectKey), zap.Error(err))
		return nil, nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	if reader.FileName == "" {
		reader.FileName = ticket.FileName
	}
	return reader, cfg, nil
}

// ReadObjectBytes 直接把对象读进内存，不签票据、不生成任何链接。
//
// 给的是「服务端自己要用这份字节」的场景（头像代理就是），与 OpenProxyObject
// 的区别是那条链路要先有一个 Redis 票据 —— 而票据是会过期的，
// 拿它来实现一个**永久**地址等于把过期问题又搬了一遍。
//
// limit 是必须的：对象的大小由上传方决定，无界读入等于把内存交给别人管。
func (s *StorageService) ReadObjectBytes(ctx context.Context, configID int64, objectKey string, limit int64) ([]byte, string, error) {
	cfg, err := s.pg.GetStorageConfigByID(ctx, configID)
	if err != nil {
		return nil, "", err
	}
	if cfg == nil {
		return nil, "", apperrors.New(40482, http.StatusNotFound, "未配置可用存储服务")
	}
	if err := validateStorageObjectKey(objectKey); err != nil {
		return nil, "", err
	}
	reader, _, err := s.openStoredObject(ctx, cfg, objectKey)
	if err != nil {
		unavailable := apperrors.New(40481, http.StatusNotFound, "资源不可用")
		if isStorageObjectNotFound(err) {
			return nil, "", storageObjectMissingError{unavailable}
		}
		return nil, "", unavailable
	}
	defer closeSilently(reader.Body)
	if limit <= 0 {
		limit = 32 << 20
	}
	data, err := io.ReadAll(io.LimitReader(reader.Body, limit+1))
	if err != nil {
		return nil, "", apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	if int64(len(data)) > limit {
		return nil, "", apperrors.New(41381, http.StatusRequestEntityTooLarge, "对象超过读取上限")
	}
	return data, reader.ContentType, nil
}

func (s *StorageService) resolveConfig(ctx context.Context, opts storagedomain.ResolveOptions) (*storagedomain.Config, error) {
	cacheKey := s.resolvedConfigKey(opts.AppID, opts.ConfigName, opts.Provider)
	if s.redis != nil {
		if raw, err := s.redis.Get(ctx, cacheKey).Bytes(); err == nil && len(raw) > 0 {
			var item storagedomain.Config
			if json.Unmarshal(raw, &item) == nil && item.ID > 0 && item.Enabled {
				return &item, nil
			}
		}
	}
	item, err := s.pg.ResolveStorageConfig(ctx, opts.AppID, opts.ConfigName, opts.Provider)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, apperrors.New(40482, http.StatusNotFound, "未配置可用存储服务")
	}
	if !item.Enabled {
		return nil, apperrors.New(40084, http.StatusBadRequest, "存储配置未启用")
	}
	if s.redis != nil {
		if raw, err := json.Marshal(item); err == nil {
			_ = s.redis.Set(ctx, cacheKey, raw, 5*time.Minute).Err()
		}
	}
	return item, nil
}

func (s *StorageService) buildProvider(cfg *storagedomain.Config) (storageProvider, error) {
	var provider storageProvider
	switch cfg.Provider {
	case storagedomain.ProviderS3:
		if _, err := decodeS3StorageConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.s3
	case storagedomain.ProviderR2:
		if _, err := decodeR2Config(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.r2
	case storagedomain.ProviderMinIO:
		if _, err := decodeMinIOConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newMinIOProvider(s.httpClient)
	case storagedomain.ProviderRustFS:
		if _, err := decodeMinIOConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newRustFSProvider(s.httpClient)
	case storagedomain.ProviderAliyunOSS:
		if _, err := decodeAliyunOSSConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newAliyunOSSProvider(s.httpClient)
	case storagedomain.ProviderTencentCOS:
		if _, err := decodeTencentCOSConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newTencentCOSProvider(s.httpClient)
	case storagedomain.ProviderQiniuKodo:
		if _, err := decodeQiniuKodoConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newQiniuKodoProvider(s.httpClient)
	case storagedomain.ProviderWebDAV:
		if _, err := decodeWebDAVConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newWebDAVProvider()
	case storagedomain.ProviderOneDrive:
		if _, err := decodeOneDriveConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newOneDriveProvider(s.httpClient, s.redis, s.keyPrefix)
	case storagedomain.ProviderDropbox:
		if _, err := decodeDropboxConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newDropboxProvider(s.httpClient, s.redis, s.keyPrefix)
	case storagedomain.ProviderGoogleDrive:
		if _, err := decodeGoogleDriveConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newGoogleDriveProvider(s.redis, s.keyPrefix)
	case storagedomain.ProviderAzureBlob:
		if _, err := decodeAzureBlobConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newAzureBlobProvider()
	case storagedomain.ProviderOpenList:
		if _, err := decodeOpenListConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.drives[cfg.Provider]
	case storagedomain.ProviderYun139:
		if _, err := decodeYun139Config(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.drives[cfg.Provider]
	case storagedomain.ProviderPan123:
		if _, err := decodePan123Config(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.drives[cfg.Provider]
	case storagedomain.ProviderAlipan:
		if _, err := decodeAlipanConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = s.drives[cfg.Provider]
	case storagedomain.ProviderLocal:
		if cfg.Scope != storagedomain.ScopeGlobal {
			return nil, apperrors.New(40382, http.StatusForbidden, "本地文件系统存储仅允许配置为平台级存储")
		}
		if _, err := decodeLocalConfig(cfg.ConfigData); err != nil {
			return nil, err
		}
		provider = newLocalStorageProvider()
	default:
		return nil, apperrors.New(40081, http.StatusBadRequest, "存储提供商不受支持")
	}
	return wrapStorageProvider(cfg, provider), nil
}

func (s *StorageService) requireApp(ctx context.Context, appID int64) (appNameHolder, error) {
	app, err := s.pg.GetAppByID(ctx, appID)
	if err != nil {
		return appNameHolder{}, err
	}
	if app == nil {
		return appNameHolder{}, apperrors.New(40410, http.StatusNotFound, "无法找到该应用")
	}
	return appNameHolder{Name: app.Name}, nil
}

func (s *StorageService) validateScopeApp(scope string, appID *int64) error {
	scope = strings.TrimSpace(scope)
	switch scope {
	case storagedomain.ScopeGlobal:
		return nil
	case storagedomain.ScopeApp:
		if appID == nil || *appID <= 0 {
			return apperrors.New(40085, http.StatusBadRequest, "缺少有效的应用标识")
		}
		return nil
	default:
		return apperrors.New(40086, http.StatusBadRequest, "存储作用域无效")
	}
}

// readProxyTicket 读取改造前签发的 Redis 票据。它们最长活 1 小时，
// 只为部署切换那一刻已经交出去的地址保留；新地址一律是签名令牌。
func (s *StorageService) readProxyTicket(ctx context.Context, ticketID string) (*storagedomain.ProxyTicket, error) {
	if strings.TrimSpace(ticketID) == "" {
		return nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	if s.redis == nil {
		return nil, apperrors.New(50083, http.StatusInternalServerError, "代理票据服务不可用")
	}
	raw, err := s.redis.Get(ctx, s.proxyTicketKey(ticketID)).Bytes()
	if err != nil {
		if err == redislib.Nil {
			return nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
		}
		return nil, apperrors.New(50084, http.StatusInternalServerError, "代理票据读取失败")
	}
	var ticket storagedomain.ProxyTicket
	if err := json.Unmarshal(raw, &ticket); err != nil {
		return nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	if !ticket.ExpiresAt.IsZero() && time.Now().After(ticket.ExpiresAt) {
		_ = s.redis.Del(ctx, s.proxyTicketKey(ticketID)).Err()
		return nil, apperrors.New(40481, http.StatusNotFound, "资源不可用")
	}
	return &ticket, nil
}

func (s *StorageService) resolvedConfigKey(appID int64, configName string, provider string) string {
	return fmt.Sprintf("%s:storage:resolved:%d:%s:%s", s.keyPrefix, appID, strings.TrimSpace(configName), strings.TrimSpace(provider))
}

func (s *StorageService) proxyTicketKey(ticketID string) string {
	return fmt.Sprintf("%s:storage:proxy:%s", s.keyPrefix, strings.TrimSpace(ticketID))
}

func (s *StorageService) invalidateResolvedCache(ctx context.Context, cfg *storagedomain.Config) {
	if s.redis == nil || cfg == nil {
		return
	}
	keys := []string{
		s.resolvedConfigKey(0, cfg.ConfigName, cfg.Provider),
		s.resolvedConfigKey(0, cfg.ConfigName, ""),
	}
	if cfg.AppID != nil {
		keys = append(keys,
			s.resolvedConfigKey(*cfg.AppID, cfg.ConfigName, cfg.Provider),
			s.resolvedConfigKey(*cfg.AppID, cfg.ConfigName, ""),
			s.resolvedConfigKey(*cfg.AppID, "", cfg.Provider),
			s.resolvedConfigKey(*cfg.AppID, "", ""),
		)
	}
	_ = s.redis.Del(ctx, keys...).Err()
}

func normalizeRootPath(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	value = strings.Trim(value, "/")
	if value == "" {
		return ""
	}
	return value
}

func normalizeObjectKey(rootPath string, objectKey string) string {
	rootPath = normalizeRootPath(rootPath)
	objectKey = strings.Trim(strings.ReplaceAll(strings.TrimSpace(objectKey), "\\", "/"), "/")
	if rootPath == "" {
		return objectKey
	}
	if objectKey == "" {
		return rootPath
	}
	return rootPath + "/" + objectKey
}

// validateStorageObjectKey 保证对象键始终是相对路径，禁止借由对象键逃逸存储根目录。
func validateStorageObjectKey(objectKey string) error {
	objectKey = strings.TrimSpace(strings.ReplaceAll(objectKey, "\\", "/"))
	if objectKey == "" || strings.ContainsRune(objectKey, '\x00') {
		return apperrors.New(40083, http.StatusBadRequest, "对象路径无效")
	}
	// 盘符按字面判断，不用 filepath.VolumeName：它只在 Windows 上认盘符，服务跑在 Linux 上时
	// `C:\Windows\win.ini` 会被当成普通相对路径放过去，而这个键之后可能落到 Windows 上的存储节点
	if path.IsAbs(objectKey) || hasDriveLetter(objectKey) || filepath.VolumeName(filepath.FromSlash(objectKey)) != "" {
		return apperrors.New(40083, http.StatusBadRequest, "对象路径必须是相对路径")
	}
	cleaned := path.Clean(objectKey)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return apperrors.New(40083, http.StatusBadRequest, "对象路径包含非法目录跳转")
	}
	return nil
}

// hasDriveLetter 是否以 Windows 盘符开头（`C:`、`d:/…`）
func hasDriveLetter(objectKey string) bool {
	if len(objectKey) < 2 || objectKey[1] != ':' {
		return false
	}
	c := objectKey[0]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func buildUploadedObjectKey(fileName string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(fileName)))
	now := time.Now().UTC()
	randomPart, _ := randomHex(8)
	return path.Join(now.Format("2006/01/02"), now.Format("150405")+"_"+randomPart+ext)
}

func proxyURLFromRequest(r *http.Request, ticketID string) string {
	if r == nil {
		return "/api/storage/proxy/" + url.PathEscape(ticketID)
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); forwarded != "" {
		scheme = forwarded
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host + "/api/storage/proxy/" + url.PathEscape(ticketID)
}

func randomHex(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func isSupportedStorageProvider(value string) bool {
	_, ok := storagedomain.ProviderByName(strings.TrimSpace(value))
	return ok
}

func isSupportedAccessMode(value string) bool {
	switch strings.TrimSpace(value) {
	case storagedomain.AccessPublic, storagedomain.AccessPrivate:
		return true
	default:
		return false
	}
}

func decodeStorageConfigData(data map[string]any, target any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func closeSilently(body io.Closer) {
	if body != nil {
		_ = body.Close()
	}
}
