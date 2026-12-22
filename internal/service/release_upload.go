package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 安装包分片上传：存储不支持浏览器直传（本地磁盘、网盘类），或存储桶没放行跨域时走这里。
//
// 整包 multipart 上传的请求体等于文件大小，沿途任何一层网关的请求体上限（nginx 系默认 1 MB，
// 常见部署配到几十 MB）都会以 413 拦下它，而那一层往往不归 Aegis 管。分片让每个请求都很小：
//
//  1. OpenUpload：建会话；同一个人再传同一个文件时续上原来的，返回已收到的区间；
//  2. SaveUploadPart：按字节位置收一片。位置由客户端定，片大小可以中途变小（遇到 413 就减半）；
//  3. CompleteUpload：区间齐了就在后台校验 SHA-256 并写入存储，立即返回；
//  4. UploadStatus：轮询结果。写入网盘可能要几分钟，不能占着一个请求等，网关会先超时。
//
// 执行入库的实例中途退出时心跳停止，状态退回可提交，客户端再次提交即由别的实例接着做。

const (
	ReleaseUploadPartMax = 16 << 20 // 单片上限，也是一次请求占用的内存
	// releaseUploadCapacity 全平台未完成上传的总大小：分片暂存在数据库里，要给磁盘留余地
	releaseUploadCapacity = 16 << 30
	releaseUploadTTL      = 24 * time.Hour
	releaseUploadPurge    = 30 * time.Minute
	releaseUploadBeat     = 10 * time.Second
	releaseUploadStale    = time.Minute
)

// ReleaseUploadView 会话对外的样子。Received 供断点续传。
type ReleaseUploadView struct {
	ID        string                         `json:"id"`
	Status    string                         `json:"status"`
	FileSize  int64                          `json:"fileSize"`
	PartMax   int64                          `json:"partMax"`
	Received  []appdomain.ReleaseUploadRange `json:"received"`
	Error     string                         `json:"error,omitempty"`
	ErrorCode int                            `json:"errorCode,omitempty"`
	Result    json.RawMessage                `json:"result,omitempty"`
}

// ReleaseUploadInput 开始分片上传的参数。
type ReleaseUploadInput struct {
	ConfigName  string
	FileName    string
	FileSize    int64
	ContentType string
	SHA256      string
	UploadedBy  *int64
}

func (s *ReleaseService) OpenUpload(ctx context.Context, appID int64, input ReleaseUploadInput) (*ReleaseUploadView, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	if input.FileSize <= 0 || input.FileSize > releaseAssetMaxSize {
		return nil, apperrors.New(40045, http.StatusBadRequest, "安装包大小应在 2 GB 以内")
	}
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(input.FileName), "\\", "/"))
	if name == "" || name == "." || name == "/" || len([]rune(name)) > 255 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "文件名无效")
	}
	sum := strings.ToLower(strings.TrimSpace(input.SHA256))
	if !releaseSHA256Pattern.MatchString(sum) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "SHA-256 应为 64 位十六进制")
	}
	contentType, configName := strings.TrimSpace(input.ContentType), strings.TrimSpace(input.ConfigName)
	if len([]rune(contentType)) > 160 || len([]rune(configName)) > 128 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "文件类型或存储名称过长")
	}
	// 存储不可用时现在就报，不等几百 MB 传完
	if _, err := s.storage.DescribeWriteTarget(ctx, appID, configName); err != nil {
		return nil, err
	}
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	item, err := s.pg.OpenReleaseUpload(ctx, appdomain.ReleaseUpload{
		ID: hex.EncodeToString(buf), AppID: appID, AdminID: input.UploadedBy, FileName: name, FileSize: input.FileSize,
		ContentType: contentType, ConfigName: configName, SHA256: sum,
	}, releaseUploadCapacity)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, apperrors.New(50383, http.StatusServiceUnavailable, "正在上传的安装包过多，请稍后再试")
	}
	return s.uploadView(ctx, item)
}

func (s *ReleaseService) upload(ctx context.Context, appID int64, id string) (*appdomain.ReleaseUpload, error) {
	item, err := s.pg.GetReleaseUpload(ctx, appID, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, apperrors.New(40483, http.StatusNotFound, "上传不存在或已过期，请重新上传")
	}
	return item, nil
}

func (s *ReleaseService) uploadView(ctx context.Context, item *appdomain.ReleaseUpload) (*ReleaseUploadView, error) {
	view := &ReleaseUploadView{ID: item.ID, Status: item.Status, FileSize: item.FileSize, PartMax: ReleaseUploadPartMax,
		Received: []appdomain.ReleaseUploadRange{}, Error: item.Error, ErrorCode: item.ErrorCode, Result: item.Result}
	if item.Status == appdomain.ReleaseUploadStoring {
		stalled, err := s.pg.ReleaseUploadStalled(ctx, item.ID, releaseUploadStale)
		if err != nil {
			return nil, err
		}
		if !stalled {
			return view, nil
		}
		view.Status = appdomain.ReleaseUploadUploading
	}
	if item.Status == appdomain.ReleaseUploadDone {
		return view, nil
	}
	parts, err := s.pg.ListReleaseUploadParts(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	view.Received = appdomain.MergeReleaseUploadRanges(parts)
	return view, nil
}

func (s *ReleaseService) UploadStatus(ctx context.Context, appID int64, id string) (*ReleaseUploadView, error) {
	item, err := s.upload(ctx, appID, id)
	if err != nil {
		return nil, err
	}
	return s.uploadView(ctx, item)
}

// SaveUploadPart 收一片。size 是客户端声明的大小，与实收不符说明途中被截断。
func (s *ReleaseService) SaveUploadPart(ctx context.Context, appID int64, id string, offset, size int64, content io.Reader) error {
	item, err := s.upload(ctx, appID, id)
	if err != nil {
		return err
	}
	if size <= 0 || size > ReleaseUploadPartMax || offset < 0 || offset > item.FileSize-size {
		return apperrors.New(40000, http.StatusBadRequest, "分片位置或大小无效")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(content, data); err != nil {
		return apperrors.New(40046, http.StatusBadRequest, "分片内容不完整，请重传")
	}
	if n, _ := content.Read(make([]byte, 1)); n > 0 {
		return apperrors.New(40046, http.StatusBadRequest, "分片内容超出声明的大小")
	}
	saved, err := s.pg.SaveReleaseUploadPart(ctx, id, offset, data)
	if err != nil {
		return err
	}
	if !saved {
		return apperrors.New(40939, http.StatusConflict, "上传已提交，不能再写入分片")
	}
	return nil
}

func (s *ReleaseService) CancelUpload(ctx context.Context, appID int64, id string) error {
	if _, err := s.upload(ctx, appID, id); err != nil {
		return err
	}
	deleted, err := s.pg.DeleteReleaseUpload(ctx, appID, id)
	if err == nil && !deleted {
		return apperrors.New(40939, http.StatusConflict, "正在写入存储，不能取消")
	}
	return err
}

// CompleteUpload 提交入库，重复提交返回当前进度。
func (s *ReleaseService) CompleteUpload(ctx context.Context, appID int64, baseURL, id string) (*ReleaseUploadView, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	item, err := s.upload(ctx, appID, id)
	if err != nil {
		return nil, err
	}
	view, err := s.uploadView(ctx, item)
	if err != nil {
		return nil, err
	}
	if view.Status == appdomain.ReleaseUploadDone || view.Status == appdomain.ReleaseUploadStoring {
		return view, nil
	}
	if len(view.Received) != 1 || view.Received[0] != (appdomain.ReleaseUploadRange{Size: item.FileSize}) {
		return nil, apperrors.New(40047, http.StatusConflict, "还有分片没有传完")
	}
	claimed, err := s.pg.ClaimReleaseUpload(ctx, id, releaseUploadStale)
	if err != nil {
		return nil, err
	}
	if claimed == nil {
		return s.UploadStatus(ctx, appID, id)
	}
	s.background.Go(func() { s.storeUpload(claimed, baseURL) })
	return s.uploadView(ctx, claimed)
}

// storeUpload 拼回文件、校验、写入存储并记下结果。
func (s *ReleaseService) storeUpload(item *appdomain.ReleaseUpload, baseURL string) {
	ctx, cancel := context.WithCancel(s.uploadContext())
	defer cancel()
	go func() {
		ticker := time.NewTicker(releaseUploadBeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// 被接管就停手；数据库一时连不上不算
				if alive, err := s.pg.TouchReleaseUpload(ctx, item.ID, item.Attempt); err == nil && !alive {
					cancel()
					return
				}
			}
		}
	}()

	result, corrupted, err := s.assembleUpload(ctx, item, baseURL)
	if err == nil {
		item.Result, err = json.Marshal(result)
	}
	if err != nil {
		item.Status, item.ErrorCode, item.Error = appdomain.ReleaseUploadFailed, 50000, "写入存储失败，请重试"
		if appErr, ok := errors.AsType[*apperrors.AppError](err); ok {
			item.ErrorCode, item.Error = appErr.Code, appErr.Message
		}
		if s.log != nil {
			s.log.Warn("store release upload failed", zap.String("upload_id", item.ID), zap.Int64("appid", item.AppID), zap.Error(err))
		}
	} else {
		item.Status = appdomain.ReleaseUploadDone
	}
	// 关机时 ctx 已取消，结果仍要写下去
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if err := s.pg.FinishReleaseUpload(finish, item, err == nil || corrupted); err != nil && s.log != nil {
		s.log.Warn("finish release upload failed", zap.String("upload_id", item.ID), zap.Error(err))
	}
}

// assembleUpload 的 corrupted 表示拼出来的文件与声明的校验值不符，分片留着没有用。
func (s *ReleaseService) assembleUpload(ctx context.Context, item *appdomain.ReleaseUpload, baseURL string) (result *ReleaseAssetUploadResult, corrupted bool, err error) {
	file, err := os.CreateTemp("", "aegis-release-*")
	if err != nil {
		return nil, false, err
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}()
	parts, err := s.pg.ListReleaseUploadParts(ctx, item.ID)
	if err != nil {
		return nil, false, err
	}
	hasher := sha256.New()
	out := io.MultiWriter(file, hasher)
	var written int64
	for _, part := range parts {
		if part.Offset+part.Size <= written {
			continue
		}
		if part.Offset > written {
			break
		}
		data, err := s.pg.ReadReleaseUploadPart(ctx, item.ID, part.Offset)
		if err != nil {
			return nil, false, err
		}
		// 片大小中途变过时相邻两片可能重叠，跳过已写的部分
		n, err := out.Write(data[written-part.Offset:])
		if err != nil {
			return nil, false, err
		}
		written += int64(n)
	}
	if written != item.FileSize {
		return nil, false, apperrors.New(40047, http.StatusConflict, "还有分片没有传完")
	}
	if sum := hex.EncodeToString(hasher.Sum(nil)); sum != item.SHA256 {
		return nil, true, apperrors.New(40046, http.StatusBadRequest, "收到的文件与本地文件校验值不一致，请重新上传")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, false, err
	}
	result, err = s.UploadAsset(ctx, item.AppID, baseURL, ReleaseAssetInput{
		ConfigName: item.ConfigName, FileName: item.FileName, ContentType: item.ContentType, ContentLength: item.FileSize,
		Content: file, SHA256: item.SHA256, UploadedBy: item.AdminID,
	})
	return result, false, err
}

func (s *ReleaseService) uploadContext() context.Context {
	if s.lifetime != nil {
		return s.lifetime
	}
	return context.Background()
}

func (s *ReleaseService) purgeUploads(ctx context.Context) {
	if _, err := s.pg.PurgeReleaseUploads(ctx, time.Now().Add(-releaseUploadTTL)); err != nil {
		s.log.Warn("purge release uploads failed", zap.Error(err))
	}
}
