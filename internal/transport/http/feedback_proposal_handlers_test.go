package httptransport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func bindProposalBody(method, body string, target any) error {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	return bind(ctx, target)
}

func TestProposalPolicyBinding(t *testing.T) {
	const path = "/api/admin/tickets/proposal-policy"
	models := generatedRouteModels()
	if _, ok := models[routeKey(http.MethodGet, path)].(AppIDQuery); !ok {
		t.Fatal("读取提议开关需要 appid 查询参数")
	}
	if _, ok := models[routeKey(http.MethodPut, path)].(ProposalPolicyRequest); !ok {
		t.Fatal("修改提议开关需要 enabled 请求正文")
	}
	var req ProposalPolicyRequest
	if err := bindProposalBody(http.MethodPut, `{"enabled":false}`, &req); err != nil || req.Enabled == nil || *req.Enabled {
		t.Fatalf("关闭提交时应读取到 false，得到 %+v，错误 %v", req, err)
	}
	for _, body := range []string{`{}`, `{"enabled":null}`} {
		if err := bindProposalBody(http.MethodPut, body, &ProposalPolicyRequest{}); err == nil {
			t.Errorf("缺少开关值时应拒绝请求 %s", body)
		}
	}
}

func TestProposalCommentBinding(t *testing.T) {
	var req ProposalCommentRequest
	body := `{"content":"补充","quoteId":"9007199254740993","imageIds":[12]}`
	if err := bindProposalBody(http.MethodPost, body, &req); err != nil || req.QuoteID == nil ||
		*req.QuoteID != 9007199254740993 || req.Content != "补充" || len(req.ImageIDs) != 1 || req.ImageIDs[0] != 12 {
		t.Fatalf("图文引用读取失败，得到 %+v，错误 %v", req, err)
	}
	var plain ProposalCommentRequest
	if err := bindProposalBody(http.MethodPost, `{"content":"补充"}`, &plain); err != nil || plain.QuoteID != nil {
		t.Fatalf("普通评论应省略引用，得到 %+v，错误 %v", plain, err)
	}
}
