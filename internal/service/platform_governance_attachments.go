package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	platformdomain "aegis/internal/domain/platform"
	storagedomain "aegis/internal/domain/storage"
	apperrors "aegis/pkg/errors"
	"go.uber.org/zap"
)

// ── 治理附件 ──
//
// 证据、申诉材料、整改答复的附件一律存**平台存储**（appID 0），不走被治理应用自己的存储：
// 被冻结的应用存储写入是被禁的，申诉材料要是存在它自己那里，就成了「被封的应用连证据都交不上」。
// 库里只存 storage://{configID}/{key} 引用，地址读取时换算成永久代理地址。

// governanceMaxAttachmentSize 单个附件上限。
const governanceMaxAttachmentSize = 20 << 20

// governanceMaxAttachments 一条消息 / 一条答复最多几个附件。
const governanceMaxAttachments = 10

// GovernanceAttachmentInput 上传一个治理附件。
type GovernanceAttachmentInput struct {
	FileName      string
	ContentLength int64
	Content       io.Reader
	UploaderID    *int64
	// Side platform / app：只用来分目录，便于事后清点
	Side string
}

// UploadAttachment 上传治理附件到平台存储。
func (s *PlatformGovernanceService) UploadAttachment(ctx context.Context, input GovernanceAttachmentInput) (*platformdomain.Attachment, error) {
	if s.storage == nil {
		return nil, apperrors.New(50380, http.StatusServiceUnavailable, "存储服务未启用")
	}
	if input.ContentLength <= 0 {
		return nil, apperrors.New(errCodeGovAttachmentInvalid, http.StatusBadRequest, "上传文件不能为空")
	}
	if input.ContentLength > governanceMaxAttachmentSize {
		return nil, apperrors.New(errCodeGovAttachmentInvalid, http.StatusRequestEntityTooLarge, "附件不能超过 20MB")
	}
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(input.FileName, "\\", "/")))
	if name == "" || name == "." || name == "/" {
		name = "attachment"
	}
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	content, contentType := sniffAttachmentContentType(input.Content)
	key, err := governanceObjectKey(input.Side, strings.ToLower(path.Ext(name)))
	if err != nil {
		return nil, err
	}
	stored, err := s.storage.UploadForApp(ctx, 0, storagedomain.UploadInput{
		AppID:         0,
		ObjectKey:     key,
		FileName:      name,
		ContentType:   contentType,
		ContentLength: input.ContentLength,
		Metadata:      map[string]string{"module": "governance"},
		Content:       content,
		UploadedBy:    input.UploaderID,
		UploaderType:  "admin",
	})
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.ConfigID <= 0 || strings.TrimSpace(stored.Key) == "" {
		return nil, apperrors.New(50381, http.StatusServiceUnavailable, "存储返回结果异常")
	}
	attachment := platformdomain.Attachment{
		Ref:         buildStorageReference(stored.ConfigID, stored.Key),
		Name:        name,
		ContentType: contentType,
		Size:        input.ContentLength,
	}
	attachment.URL = s.attachmentURL(ctx, attachment.Ref)
	return &attachment, nil
}

func governanceObjectKey(side, ext string) (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	if side != "app" {
		side = "platform"
	}
	return fmt.Sprintf("governance/%s/%s/%s%s", side, time.Now().UTC().Format("200601"), hex.EncodeToString(buf), ext), nil
}

// normalizeGovernanceAttachments 校验客户端提交的附件：只接受平台存储引用，URL 由服务端换算。
func normalizeGovernanceAttachments(items []platformdomain.Attachment) ([]platformdomain.Attachment, error) {
	if len(items) > governanceMaxAttachments {
		return nil, apperrors.New(errCodeGovAttachmentInvalid, http.StatusBadRequest, fmt.Sprintf("附件不能超过 %d 个", governanceMaxAttachments))
	}
	out := make([]platformdomain.Attachment, 0, len(items))
	for _, item := range items {
		ref := strings.TrimSpace(item.Ref)
		if _, _, ok := parseStorageReference(ref); !ok {
			return nil, apperrors.New(errCodeGovAttachmentInvalid, http.StatusBadRequest, "附件无效，请重新上传")
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = "attachment"
		}
		if utf8.RuneCountInString(name) > 200 {
			name = string([]rune(name)[:200])
		}
		out = append(out, platformdomain.Attachment{Ref: ref, Name: name, ContentType: strings.TrimSpace(item.ContentType), Size: item.Size})
	}
	return out, nil
}

// attachmentURL 存储引用换成永久代理地址；第一期遗留的外链原样返回。
func (s *PlatformGovernanceService) attachmentURL(ctx context.Context, ref string) string {
	ref = strings.TrimSpace(ref)
	configID, key, ok := parseStorageReference(ref)
	if !ok {
		if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
			return ref
		}
		return ""
	}
	if s.storage == nil {
		return ""
	}
	link, err := s.storage.PermanentObjectLink(ctx, 0, configID, key, false, "")
	if err != nil {
		s.log.Warn("治理附件地址换算失败", zap.Int64("configId", configID), zap.Error(err))
		return ""
	}
	return link
}

func (s *PlatformGovernanceService) resolveAttachments(ctx context.Context, items []platformdomain.Attachment) []platformdomain.Attachment {
	if items == nil {
		return []platformdomain.Attachment{}
	}
	for i := range items {
		items[i].URL = s.attachmentURL(ctx, items[i].Ref)
	}
	return items
}

func (s *PlatformGovernanceService) resolveAppealAttachments(ctx context.Context, appeal *platformdomain.Appeal) {
	if appeal == nil {
		return
	}
	appeal.Attachments = s.resolveAttachments(ctx, appeal.Attachments)
}

func (s *PlatformGovernanceService) resolveMessageAttachments(ctx context.Context, message *platformdomain.AppealMessage) {
	if message == nil {
		return
	}
	message.Attachments = s.resolveAttachments(ctx, message.Attachments)
}

func (s *PlatformGovernanceService) resolveNoticeAttachments(ctx context.Context, notice *platformdomain.Notice) {
	if notice == nil {
		return
	}
	for i := range notice.Items {
		notice.Items[i].Attachments = s.resolveAttachments(ctx, notice.Items[i].Attachments)
	}
}

func (s *PlatformGovernanceService) resolveEvidenceAttachment(ctx context.Context, evidence *platformdomain.Evidence) {
	if evidence == nil || evidence.Attachment == nil {
		return
	}
	evidence.Attachment.URL = s.attachmentURL(ctx, evidence.Attachment.Ref)
}
