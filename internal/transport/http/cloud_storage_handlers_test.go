package httptransport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	authdomain "aegis/internal/domain/auth"
	"aegis/internal/domain/cloudstorage"
)

// 用户云存储的请求绑定：DELETE 的可选修订号必须能区分「没传」与「传了 0」，
// PUT 的 content 必须原样保留（字段顺序、数字写法），缺 content 必须被拒。
func TestCloudStorageRequestBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/x?ifRevision=3&permanent=true", nil)
	var q CloudItemDeleteQuery
	if err := c.ShouldBindQuery(&q); err != nil || q.IfRevision == nil || *q.IfRevision != 3 || !q.Permanent {
		t.Fatalf("query 绑定：%+v / %v", q, err)
	}
	c.Request = httptest.NewRequest(http.MethodDelete, "/x", nil)
	var empty CloudItemDeleteQuery
	if err := c.ShouldBindQuery(&empty); err != nil || empty.IfRevision != nil {
		t.Fatalf("空 query：%+v / %v", empty, err)
	}

	c.Request = httptest.NewRequest(http.MethodPut, "/x", strings.NewReader(`{"content":{"b":1,"a":[1,2]},"ifRevision":0,"metadata":{"n":2}}`))
	c.Request.Header.Set("Content-Type", "application/json")
	var put CloudItemPutRequest
	if err := bind(c, &put); err != nil || string(put.Content) != `{"b":1,"a":[1,2]}` || put.IfRevision == nil || *put.IfRevision != 0 {
		t.Fatalf("PUT 绑定：%+v content=%s / %v", put, put.Content, err)
	}
	c.Request = httptest.NewRequest(http.MethodPut, "/x", strings.NewReader(`{"encoding":"json"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	var missing CloudItemPutRequest
	if err := bind(c, &missing); err == nil {
		t.Fatal("缺 content 应当被拒")
	}
}

func deleteCloudRequest(t *testing.T, h *Handler, session *authdomain.Session, namespace, key, body string, status, code int) cloudstorage.Item {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if session != nil {
		c.Set("auth.session", session)
	}
	c.Params = gin.Params{{Key: "namespace", Value: namespace}, {Key: "key", Value: key}}
	c.Request = httptest.NewRequest(http.MethodPost, "/cloud/items/"+namespace+"/"+key+"/delete-if-current", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.AppDeleteCloudItemIfCurrent(c)
	var result struct {
		Code int               `json:"code"`
		Data cloudstorage.Item `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != status || result.Code != code {
		t.Fatalf("期望 %d/%d，得到 %d %s，错误 %v", status, code, w.Code, w.Body, err)
	}
	return result.Data
}

func TestCloudDeleteRequiresSessionAndCompleteConditions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	session := &authdomain.Session{AppID: 1, UserID: 2}
	h := &Handler{}
	const valid = `{"itemId":1,"ifRevision":1,"permanent":true}`
	deleteCloudRequest(t, h, nil, "notes", "photo", valid, http.StatusUnauthorized, 40100)
	for _, body := range []string{
		`{}`, `{"ifRevision":1,"permanent":true}`, `{"itemId":1,"permanent":true}`,
		`{"itemId":1,"ifRevision":1}`, `{"itemId":1,"ifRevision":1,"permanent":null}`,
		`{"itemId":0,"ifRevision":1,"permanent":true}`, `{"itemId":1,"ifRevision":0,"permanent":true}`,
		`{"itemId":1,"ifRevision":-1,"permanent":false}`, `{"itemId":-1,"ifRevision":1,"permanent":true}`,
		`{"itemId":9223372036854775808,"ifRevision":1,"permanent":true}`,
		`{"itemId":1,"ifRevision":1,"permanent":"true"}`,
		`{"itemId":1,"ifRevision":1,"permanent":true,"userId":3}`,
		valid + valid, strings.Repeat(" ", 1024) + valid,
	} {
		deleteCloudRequest(t, h, session, "notes", "photo", body, http.StatusBadRequest, 40000)
	}
}
