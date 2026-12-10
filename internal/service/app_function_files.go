package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	functiondomain "aegis/internal/domain/appfunction"
	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 函数文件（docs/app-functions.md「函数文件」）：挂在一个函数下的只读文件，放对象存储，记永久地址与 SHA-256。
// 脚本经 aegis.files 读到地址后交给客户端下载，比函数配置 32 KB、KV 单值 32 KB 大的数据（目录包、词表）都走这里。

const (
	errCodeFunctionFileInvalid  = 40245 // 400：文件名、大小、数量不合要求
	errCodeFunctionFileNotFound = 40246 // 404
)

var functionFileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// SetStorage 装上对象存储；没装时上传回 50380。
func (s *AppFunctionService) SetStorage(storage *StorageService) {
	s.storage = storage
}

// FunctionFileUploadInput 上传一个函数文件。Name 为空时取上传文件名。
type FunctionFileUploadInput struct {
	Name          string
	FileName      string
	ContentType   string
	ContentLength int64
	Content       io.Reader
	UploadedBy    *int64
	BaseURL       string
}

// ListFiles 一个函数下的全部文件。
func (s *AppFunctionService) ListFiles(ctx context.Context, appID int64, functionName string) ([]functiondomain.File, error) {
	item, err := s.GetFunction(ctx, appID, functionName)
	if err != nil {
		return nil, err
	}
	return s.pg.ListAppFunctionFiles(ctx, appID, item.ID)
}

// UploadFile 上传或替换一个函数文件。替换时旧对象随即删除；删除失败只记日志，不影响这次上传。
func (s *AppFunctionService) UploadFile(ctx context.Context, appID int64, functionName string, input FunctionFileUploadInput) (*functiondomain.File, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	item, err := s.GetFunction(ctx, appID, functionName)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = path.Base(strings.ReplaceAll(strings.TrimSpace(input.FileName), "\\", "/"))
	}
	if !functionFileNamePattern.MatchString(name) {
		return nil, apperrors.New(errCodeFunctionFileInvalid, http.StatusBadRequest, "文件名只能用字母、数字、点、下划线与短横线，且以字母或数字开头，最长 128 个字符")
	}
	if input.ContentLength <= 0 || input.ContentLength > functiondomain.MaxFileBytes {
		return nil, apperrors.New(errCodeFunctionFileInvalid, http.StatusBadRequest, fmt.Sprintf("文件大小应在 1 字节到 %d MB 之间", functiondomain.MaxFileBytes>>20))
	}
	existing, err := s.pg.GetAppFunctionFile(ctx, appID, item.ID, name)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		count, err := s.pg.CountAppFunctionFiles(ctx, appID, item.ID)
		if err != nil {
			return nil, err
		}
		if count >= functiondomain.MaxFilesPerFunction {
			return nil, apperrors.New(errCodeFunctionFileInvalid, http.StatusBadRequest, fmt.Sprintf("每个函数最多 %d 个文件，请先删除不再使用的文件", functiondomain.MaxFilesPerFunction))
		}
	}
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	salt := make([]byte, 6)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("apps/%d/functions/%d/%s/%s-%s", appID, item.ID, time.Now().UTC().Format("200601"), hex.EncodeToString(salt), safeObjectName(name))
	hasher := sha256.New()
	counter := &countingReader{reader: io.TeeReader(io.LimitReader(input.Content, functiondomain.MaxFileBytes+1), hasher)}
	stored, err := s.storage.UploadForApp(ctx, appID, storagedomain.UploadInput{
		AppID:         appID,
		ObjectKey:     key,
		FileName:      name,
		ContentType:   contentType,
		ContentLength: input.ContentLength,
		// 同名上传换的是新对象键，旧地址不会再变，可以长期缓存。
		CacheControl: "public, max-age=31536000, immutable",
		Metadata:     map[string]string{"module": "app-function-file"},
		Content:      counter,
		UploadedBy:   input.UploadedBy,
		UploaderType: "admin",
	})
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.ConfigID <= 0 || strings.TrimSpace(stored.Key) == "" {
		return nil, apperrors.New(50381, http.StatusServiceUnavailable, "存储返回结果异常")
	}
	if counter.read != input.ContentLength {
		s.removeStoredObject(ctx, buildStorageReference(stored.ConfigID, stored.Key))
		return nil, apperrors.New(errCodeFunctionFileInvalid, http.StatusBadRequest, "上传内容与声明的大小不一致")
	}
	link, err := s.storage.PermanentObjectLink(ctx, appID, stored.ConfigID, stored.Key, false, name)
	if err != nil {
		s.removeStoredObject(ctx, buildStorageReference(stored.ConfigID, stored.Key))
		return nil, err
	}
	if strings.HasPrefix(link, "/") {
		link = strings.TrimRight(input.BaseURL, "/") + link
	}
	saved, previous, err := s.pg.UpsertAppFunctionFile(ctx, appID, item.ID, functiondomain.File{
		Name:        name,
		URL:         link,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		Size:        input.ContentLength,
		ContentType: contentType,
		StorageRef:  buildStorageReference(stored.ConfigID, stored.Key),
	}, input.UploadedBy)
	if err != nil {
		s.removeStoredObject(ctx, buildStorageReference(stored.ConfigID, stored.Key))
		return nil, err
	}
	if previous != "" {
		s.removeStoredObject(ctx, previous)
	}
	return saved, nil
}

// DeleteFile 删除一个函数文件与它的对象。
func (s *AppFunctionService) DeleteFile(ctx context.Context, appID int64, functionName, name string) error {
	item, err := s.GetFunction(ctx, appID, functionName)
	if err != nil {
		return err
	}
	ref, err := s.pg.DeleteAppFunctionFile(ctx, appID, item.ID, strings.TrimSpace(name))
	if err != nil {
		return err
	}
	if ref == "" {
		return apperrors.New(errCodeFunctionFileNotFound, http.StatusNotFound, "函数文件不存在")
	}
	s.removeStoredObject(ctx, ref)
	return nil
}

func (s *AppFunctionService) removeStoredObject(ctx context.Context, reference string) {
	configID, key, ok := parseStorageReference(reference)
	if !ok || s.storage == nil {
		return
	}
	if err := s.storage.DeleteObject(ctx, configID, key); err != nil {
		s.log.Warn("delete function file object failed", zap.String("key", key), zap.Error(err))
	}
}

type countingReader struct {
	reader io.Reader
	read   int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.read += int64(n)
	return n, err
}
