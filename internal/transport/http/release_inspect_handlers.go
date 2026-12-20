package httptransport

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	auditmiddleware "aegis/internal/middleware"
	"aegis/internal/service"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/response"

	"github.com/gin-gonic/gin"
)

type releaseAssetInspectRequest struct {
	URL string `json:"url" binding:"required"`
	// FileSize、SHA256 来自本地已解析的同一个文件，填了就与远端核对
	FileSize int64  `json:"fileSize"`
	SHA256   string `json:"sha256"`
}

// releaseInspectHeartbeat 下载慢到一段时间没有进度事件时也定时写一行，
// 免得反向代理（Cloudflare 约 100 秒）把长时间没有数据的响应断开。
const releaseInspectHeartbeat = 15 * time.Second

// AdminInspectReleaseAsset POST /api/admin/apps/:appkey/releases/assets/inspect
//
// 服务端下载外部地址上的安装包，算大小与 SHA-256 并解析安装包信息。参数错误按普通 JSON 信封返回；
// 开始下载后响应是 application/x-ndjson，一行一个事件：
//
//	{"type":"progress","received":1048576,"total":52428800}
//	{"type":"result","data":{...ReleaseAssetInspection}}
//	{"type":"error","code":50284,"message":"下载地址返回 HTTP 404"}
//
// 最后一行一定是 result 或 error。客户端断开连接即取消下载。
func (h *Handler) AdminInspectReleaseAsset(c *gin.Context) {
	if _, ok := resolveAppID(c, h.app); !ok || !h.releaseReady(c) {
		return
	}
	var req releaseAssetInspectRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	if err := service.ValidateReleaseInspectRequest(req.URL, req.SHA256); err != nil {
		h.writeError(c, err)
		return
	}

	stream := newNDJSONStream(c)
	var received, total atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(releaseInspectHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				stream.send(gin.H{"type": "progress", "received": received.Load(), "total": total.Load()})
			}
		}
	})
	result, err := h.release.InspectRemoteAsset(c.Request.Context(), service.ReleaseAssetInspectInput{
		URL: req.URL, ExpectedSize: req.FileSize, ExpectedSHA256: req.SHA256,
	}, func(r, t int64) {
		received.Store(r)
		total.Store(t)
		stream.send(gin.H{"type": "progress", "received": r, "total": t})
	})
	close(stop)
	wg.Wait()
	if err != nil {
		auditmiddleware.SetAuditFailure(c, err)
		code, message := 50000, err.Error()
		if appErr, ok := errors.AsType[*apperrors.AppError](err); ok {
			code, message = appErr.Code, appErr.Message
		}
		stream.send(gin.H{"type": "error", "code": code, "message": message})
		return
	}
	stream.send(gin.H{"type": "result", "data": result})
}

// ndjsonStream 一行一个 JSON 的流式响应；首次写入时回 200 与响应头，每行写完即 Flush。
type ndjsonStream struct {
	mu     sync.Mutex
	c      *gin.Context
	begun  bool
	broken bool
}

func newNDJSONStream(c *gin.Context) *ndjsonStream {
	// 大文件下载可能远超服务器的 WriteTimeout：按连接解除写期限
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Time{})
	return &ndjsonStream{c: c}
}

func (s *ndjsonStream) send(event any) {
	line, err := json.Marshal(event)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken {
		return
	}
	if !s.begun {
		s.begun = true
		header := s.c.Writer.Header()
		header.Set("Content-Type", "application/x-ndjson; charset=utf-8")
		header.Set("Cache-Control", "no-cache, no-transform")
		header.Set("X-Accel-Buffering", "no")
		s.c.Status(http.StatusOK)
		s.c.Writer.WriteHeaderNow()
	}
	if _, err := s.c.Writer.Write(append(line, '\n')); err != nil {
		s.broken = true
		return
	}
	s.c.Writer.Flush()
}
