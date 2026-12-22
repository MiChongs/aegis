package app

import (
	"encoding/json"
	"time"
)

// 安装包分片上传的会话状态。
const (
	ReleaseUploadUploading = "uploading" // 收分片
	ReleaseUploadStoring   = "storing"   // 分片齐了，正在写入存储
	ReleaseUploadDone      = "done"
	ReleaseUploadFailed    = "failed" // 写入存储失败；分片还在时可以再次提交
)

// ReleaseUpload 一次安装包分片上传。
type ReleaseUpload struct {
	ID          string
	AppID       int64
	AdminID     *int64
	FileName    string
	FileSize    int64
	ContentType string
	ConfigName  string
	SHA256      string
	Status      string
	Attempt     int
	ErrorCode   int
	Error       string
	Result      json.RawMessage
	UpdatedAt   time.Time
}

// ReleaseUploadRange 已收到的一段 [Offset, Offset+Size)。
type ReleaseUploadRange struct {
	Offset int64 `json:"offset"`
	Size   int64 `json:"size"`
}

// MergeReleaseUploadRanges 把按 Offset 升序的分片合并成不相交的区间。
func MergeReleaseUploadRanges(parts []ReleaseUploadRange) []ReleaseUploadRange {
	merged := make([]ReleaseUploadRange, 0, len(parts))
	for _, part := range parts {
		if n := len(merged); n > 0 {
			last := &merged[n-1]
			if end := last.Offset + last.Size; part.Offset <= end {
				last.Size = max(end, part.Offset+part.Size) - last.Offset
				continue
			}
		}
		merged = append(merged, part)
	}
	return merged
}
