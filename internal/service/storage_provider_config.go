package service

import (
	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"
	"net/http"
	"strings"
)

func decodeS3StorageConfig(data map[string]any) (*storagedomain.S3Config, error) {
	var cfg storagedomain.S3Config
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40087, http.StatusBadRequest, "S3 配置解析失败")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Region) == "" || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, apperrors.New(40088, http.StatusBadRequest, "S3 配置不完整")
	}
	return &cfg, nil
}

func decodeMinIOConfig(data map[string]any) (*storagedomain.MinIOConfig, error) {
	var cfg storagedomain.MinIOConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40113, http.StatusBadRequest, "自建对象存储（MinIO / RustFS）配置解析失败")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, apperrors.New(40114, http.StatusBadRequest, "自建对象存储（MinIO / RustFS）配置不完整")
	}
	return &cfg, nil
}

func decodeAliyunOSSConfig(data map[string]any) (*storagedomain.AliyunOSSConfig, error) {
	var cfg storagedomain.AliyunOSSConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40089, http.StatusBadRequest, "阿里云 OSS 配置解析失败")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.AccessKeySecret) == "" {
		return nil, apperrors.New(40090, http.StatusBadRequest, "阿里云 OSS 配置不完整")
	}
	return &cfg, nil
}

func decodeTencentCOSConfig(data map[string]any) (*storagedomain.TencentCOSConfig, error) {
	var cfg storagedomain.TencentCOSConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40091, http.StatusBadRequest, "腾讯云 COS 配置解析失败")
	}
	if strings.TrimSpace(cfg.BucketURL) == "" && strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, apperrors.New(40092, http.StatusBadRequest, "腾讯云 COS BucketURL 不能为空")
	}
	if strings.TrimSpace(cfg.SecretID) == "" || strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, apperrors.New(40093, http.StatusBadRequest, "腾讯云 COS 配置不完整")
	}
	return &cfg, nil
}

func decodeQiniuKodoConfig(data map[string]any) (*storagedomain.QiniuKodoConfig, error) {
	var cfg storagedomain.QiniuKodoConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40094, http.StatusBadRequest, "七牛云 Kodo 配置解析失败")
	}
	if strings.TrimSpace(cfg.Region) == "" || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKey) == "" || strings.TrimSpace(cfg.SecretKey) == "" || strings.TrimSpace(cfg.Domain) == "" {
		return nil, apperrors.New(40095, http.StatusBadRequest, "七牛云 Kodo 配置不完整")
	}
	return &cfg, nil
}

func decodeWebDAVConfig(data map[string]any) (*storagedomain.WebDAVConfig, error) {
	var cfg storagedomain.WebDAVConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40096, http.StatusBadRequest, "WebDAV 配置解析失败")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, apperrors.New(40097, http.StatusBadRequest, "WebDAV Endpoint 不能为空")
	}
	if err := validateStorageEndpoint(cfg.Endpoint); err != nil {
		return nil, apperrors.New(40097, http.StatusBadRequest, err.Error())
	}
	return &cfg, nil
}

func decodeOneDriveConfig(data map[string]any) (*storagedomain.OneDriveConfig, error) {
	var cfg storagedomain.OneDriveConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40099, http.StatusBadRequest, "OneDrive 配置解析失败")
	}
	if strings.TrimSpace(cfg.DriveID) == "" {
		return nil, apperrors.New(40100, http.StatusBadRequest, "OneDrive DriveID 不能为空")
	}
	if strings.TrimSpace(cfg.AccessToken) == "" && strings.TrimSpace(cfg.RefreshToken) == "" {
		return nil, apperrors.New(40101, http.StatusBadRequest, "OneDrive AccessToken 或 RefreshToken 至少需要一个")
	}
	return &cfg, nil
}

func decodeDropboxConfig(data map[string]any) (*storagedomain.DropboxConfig, error) {
	var cfg storagedomain.DropboxConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40106, http.StatusBadRequest, "Dropbox 配置解析失败")
	}
	if strings.TrimSpace(cfg.AccessToken) == "" && strings.TrimSpace(cfg.RefreshToken) == "" {
		return nil, apperrors.New(40107, http.StatusBadRequest, "Dropbox AccessToken 或 RefreshToken 至少需要一个")
	}
	return &cfg, nil
}

func decodeGoogleDriveConfig(data map[string]any) (*storagedomain.GoogleDriveConfig, error) {
	var cfg storagedomain.GoogleDriveConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40108, http.StatusBadRequest, "Google Drive 配置解析失败")
	}
	if strings.TrimSpace(cfg.AccessToken) == "" && strings.TrimSpace(cfg.RefreshToken) == "" {
		return nil, apperrors.New(40109, http.StatusBadRequest, "Google Drive AccessToken 或 RefreshToken 至少需要一个")
	}
	return &cfg, nil
}

func decodeAzureBlobConfig(data map[string]any) (*storagedomain.AzureBlobConfig, error) {
	var cfg storagedomain.AzureBlobConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40110, http.StatusBadRequest, "Azure Blob 配置解析失败")
	}
	if strings.TrimSpace(cfg.Container) == "" {
		return nil, apperrors.New(40111, http.StatusBadRequest, "Azure Blob Container 不能为空")
	}
	if strings.TrimSpace(cfg.ConnectionString) == "" {
		if strings.TrimSpace(cfg.AccountURL) == "" || strings.TrimSpace(cfg.AccountName) == "" || strings.TrimSpace(cfg.AccountKey) == "" {
			return nil, apperrors.New(40112, http.StatusBadRequest, "Azure Blob 配置不完整")
		}
	}
	return &cfg, nil
}

// 网盘类提供商。

func decodeOpenListConfig(data map[string]any) (*storagedomain.OpenListConfig, error) {
	var cfg storagedomain.OpenListConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40132, http.StatusBadRequest, "OpenList 配置解析失败")
	}
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	cfg.Token, cfg.Username = strings.TrimSpace(cfg.Token), strings.TrimSpace(cfg.Username)
	cfg.MountPath = "/" + strings.Trim(strings.TrimSpace(cfg.MountPath), "/")
	if cfg.Endpoint == "" || cfg.MountPath == "/" {
		return nil, apperrors.New(40134, http.StatusBadRequest, "OpenList 需要填写站点地址与写入目录")
	}
	if cfg.Token == "" && (cfg.Username == "" || cfg.Password == "") {
		return nil, apperrors.New(40134, http.StatusBadRequest, "OpenList 需要填写令牌，或用户名与密码")
	}
	if err := validateStorageEndpoint(cfg.Endpoint); err != nil {
		return nil, apperrors.New(40134, http.StatusBadRequest, err.Error())
	}
	return &cfg, nil
}

func decodeYun139Config(data map[string]any) (*storagedomain.Yun139Config, error) {
	var cfg storagedomain.Yun139Config
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40132, http.StatusBadRequest, "移动云盘配置解析失败")
	}
	cfg.RootFolderID = strings.TrimSpace(cfg.RootFolderID)
	if strings.TrimSpace(cfg.Authorization) == "" {
		return nil, apperrors.New(40134, http.StatusBadRequest, "移动云盘需要填写 Authorization")
	}
	if _, err := parseYun139Authorization(cfg.Authorization); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func decodePan123Config(data map[string]any) (*storagedomain.Pan123Config, error) {
	var cfg storagedomain.Pan123Config
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40132, http.StatusBadRequest, "123 云盘配置解析失败")
	}
	cfg.ClientID, cfg.ClientSecret = strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret)
	cfg.RootFolderID, cfg.DirectLinkSecret = strings.TrimSpace(cfg.RootFolderID), strings.TrimSpace(cfg.DirectLinkSecret)
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, apperrors.New(40134, http.StatusBadRequest, "123 云盘需要填写 Client ID 与 Client Secret")
	}
	return &cfg, nil
}

func decodeAlipanConfig(data map[string]any) (*storagedomain.AlipanConfig, error) {
	var cfg storagedomain.AlipanConfig
	if err := decodeStorageConfigData(data, &cfg); err != nil {
		return nil, apperrors.New(40132, http.StatusBadRequest, "阿里云盘配置解析失败")
	}
	cfg.ClientID, cfg.ClientSecret = strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret)
	cfg.RefreshToken, cfg.RootFolderID = strings.TrimSpace(cfg.RefreshToken), strings.TrimSpace(cfg.RootFolderID)
	if cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.RefreshToken == "" {
		return nil, apperrors.New(40134, http.StatusBadRequest, "阿里云盘需要填写 Client ID、Client Secret 与 Refresh Token")
	}
	return &cfg, nil
}
