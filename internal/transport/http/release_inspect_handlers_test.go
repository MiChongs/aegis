package httptransport

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// ndjsonStream：首次写入回 200 与流式响应头，之后一行一个完整 JSON。
func TestNDJSONStreamWritesOneEventPerLine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/api/admin/apps/x/releases/assets/inspect", nil)

	stream := newNDJSONStream(c)
	stream.send(gin.H{"type": "progress", "received": 1, "total": 2})
	stream.send(gin.H{"type": "result", "data": gin.H{"fileSize": 2}})

	if recorder.Code != 200 || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("响应头：%d %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	if recorder.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatal("应关闭反向代理缓冲")
	}
	lines := strings.Split(strings.TrimSuffix(recorder.Body.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("行数 = %d：%q", len(lines), recorder.Body.String())
	}
	var last struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &last); err != nil || last.Type != "result" || last.Data["fileSize"] != float64(2) {
		t.Fatalf("最后一行：%q %v", lines[1], err)
	}
}
