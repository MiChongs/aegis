package httptransport

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	platformdomain "aegis/internal/domain/platform"
	"aegis/internal/service"
	"aegis/pkg/response"
	"aegis/pkg/timeutil"
	"github.com/gin-gonic/gin"
)

// ── 平台侧（/api/admin/platform/*，全站作用域）──

func (h *Handler) governanceReady(c *gin.Context) bool {
	if h.governance == nil {
		response.Error(c, http.StatusServiceUnavailable, 50390, "平台治理服务暂不可用")
		return false
	}
	return true
}

// AdminPlatformOverview 全站应用总览 + 聚合指标。
func (h *Handler) AdminPlatformOverview(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	query := platformdomain.OverviewQuery{
		Keyword:   strings.TrimSpace(c.Query("keyword")),
		State:     strings.TrimSpace(c.Query("state")),
		Governed:  strings.EqualFold(strings.TrimSpace(c.Query("governed")), "true"),
		Focus:     strings.TrimSpace(c.Query("focus")),
		Tag:       strings.TrimSpace(c.Query("tag")),
		SortBy:    strings.TrimSpace(c.Query("sortBy")),
		SortOrder: strings.TrimSpace(c.Query("sortOrder")),
		Page:      queryInt(c, "page", 1),
		Limit:     queryInt(c, "limit", 20),
	}
	result, err := h.governance.Overview(c.Request.Context(), query, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGovernanceCatalog 治理目录。
func (h *Handler) AdminPlatformGovernanceCatalog(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	response.Success(c, 200, "获取成功", h.governance.Catalog())
}

// AdminPlatformGovernanceDashboard 治理总览（tz 为浏览器时区，趋势按它分日）。
func (h *Handler) AdminPlatformGovernanceDashboard(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	adminID, _ := adminActor(c)
	result, err := h.governance.Dashboard(c.Request.Context(), h.governanceScope(c), adminID, strings.TrimSpace(c.Query("tz")))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGovernanceSignals 全站异常信号。
func (h *Handler) AdminPlatformGovernanceSignals(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.Signals(c.Request.Context(), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGovernanceTags 全部标签。
func (h *Handler) AdminPlatformGovernanceTags(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListTags(c.Request.Context(), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGovernanceSettings 读取治理策略。
func (h *Handler) AdminPlatformGovernanceSettings(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.GetPolicy(c.Request.Context())
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformSaveGovernanceSettings 保存治理策略（危险操作权限）。
func (h *Handler) AdminPlatformSaveGovernanceSettings(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	// 从现行策略出发解码：请求里没带的项保持现值
	req := h.governance.Policy()
	req.Meta = nil
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.SavePolicy(c.Request.Context(), req, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "治理策略已保存", result)
}

// AdminPlatformUploadGovernanceAttachment 平台侧上传证据附件。
func (h *Handler) AdminPlatformUploadGovernanceAttachment(c *gin.Context) {
	h.uploadGovernanceAttachment(c, "platform")
}

func (h *Handler) uploadGovernanceAttachment(c *gin.Context, side string) {
	if !h.governanceReady(c) {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "缺少上传文件")
		return
	}
	opened, err := file.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "读取上传文件失败")
		return
	}
	defer opened.Close()
	adminID, _ := adminActor(c)
	var uploader *int64
	if adminID > 0 {
		uploader = &adminID
	}
	result, err := h.governance.UploadAttachment(c.Request.Context(), service.GovernanceAttachmentInput{
		FileName: file.Filename, ContentLength: file.Size, Content: opened, UploaderID: uploader, Side: side,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "上传成功", result)
}

// AdminPlatformAppGovernance 单应用治理工作台（平台视角）。
func (h *Handler) AdminPlatformAppGovernance(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	workspace, err := h.governance.Workspace(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	actor := h.governanceActor(c)
	workspace.CanGovern = h.hasPlatformPermission(c, service.PermissionPlatformAppGovern)
	workspace.CanDanger = actor.CanDanger
	workspace.CanReview = h.hasPlatformPermission(c, service.PermissionPlatformAppealReview)
	resp := GovernanceDetailResponse{Workspace: *workspace}
	resp.RecentActions = workspace.Actions
	if len(resp.RecentActions) > 10 {
		resp.RecentActions = resp.RecentActions[:10]
	}
	for i := range workspace.Appeals {
		if platformdomain.AppealOpen(workspace.Appeals[i].Status) {
			value := workspace.Appeals[i]
			resp.PendingAppeal = &value
			break
		}
	}
	response.Success(c, 200, "获取成功", resp)
}

// AdminPlatformApplyGovernance 执行治理动作。
func (h *Handler) AdminPlatformApplyGovernance(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceActionRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	input, err := req.ToInput()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "到期时间格式无效")
		return
	}
	state, record, err := h.governance.Apply(c.Request.Context(), appID, input, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "治理动作已执行", gin.H{"governance": state, "action": record})
}

// AdminPlatformBatchGovernance 批量治理。
func (h *Handler) AdminPlatformBatchGovernance(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	var req GovernanceBatchActionRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	input, err := req.GovernanceActionRequest.ToInput()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "到期时间格式无效")
		return
	}
	result, err := h.governance.BatchApply(c.Request.Context(), platformdomain.BatchActionInput{
		AppIDs:      req.AppIDs,
		ActionInput: input,
	}, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "批量治理已执行", result)
}

// AdminPlatformRevokeAppSessions 强制下线该应用全部在线用户（危险操作）。
func (h *Handler) AdminPlatformRevokeAppSessions(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceRevokeSessionsRequest
	_ = bind(c, &req)
	record, err := h.governance.RevokeAppSessions(c.Request.Context(), appID, req.Reason, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已强制下线该应用全部在线会话", record)
}

// AdminPlatformUpdateGovernanceProfile 关注、标签与内部备注。
func (h *Handler) AdminPlatformUpdateGovernanceProfile(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req platformdomain.ProfileInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.UpdateProfile(c.Request.Context(), appID, req, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已保存", result)
}

// ── 流水与导出 ──

func governanceActionQuery(c *gin.Context) platformdomain.ActionQuery {
	return platformdomain.ActionQuery{
		AppID:      int64(queryInt(c, "appid", 0)),
		CaseID:     queryInt64(c, "caseId"),
		OperatorID: queryInt64(c, "operatorId"),
		Action:     strings.TrimSpace(c.Query("action")),
		State:      strings.TrimSpace(c.Query("state")),
		Kind:       strings.TrimSpace(c.Query("kind")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
		From:       parseRangeTime(c.Query("from")),
		To:         parseRangeTime(c.Query("to")),
		Page:       queryInt(c, "page", 1),
		Limit:      queryInt(c, "limit", 20),
	}
}

// AdminPlatformGovernanceActions 全站治理流水。
func (h *Handler) AdminPlatformGovernanceActions(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListActions(c.Request.Context(), governanceActionQuery(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformExportGovernanceActions 按当前筛选导出治理流水（CSV）。
func (h *Handler) AdminPlatformExportGovernanceActions(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	items, err := h.governance.ExportActions(c.Request.Context(), governanceActionQuery(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	writeGovernanceCSV(c, "governance_actions", []string{
		"id", "created_at", "appid", "app_name", "action", "from_state", "to_state", "reason", "note",
		"end_at", "operator", "operator_ip", "revoked_sessions", "case_id",
	}, len(items), func(i int) []string {
		item := items[i]
		return []string{
			strconv.FormatInt(item.ID, 10), csvTime(&item.CreatedAt), strconv.FormatInt(item.AppID, 10), item.AppName,
			item.Action, item.FromState, item.ToState, item.Reason, item.Note, csvTime(item.EndAt), item.OperatorName,
			item.OperatorIP, strconv.Itoa(item.RevokedSessions), csvID(item.CaseID),
		}
	})
}

func governanceAppealQuery(c *gin.Context) platformdomain.AppealQuery {
	return platformdomain.AppealQuery{
		AppID:      int64(queryInt(c, "appid", 0)),
		Status:     strings.TrimSpace(c.Query("status")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
		Open:       strings.EqualFold(c.Query("open"), "true"),
		Closed:     strings.EqualFold(c.Query("closed"), "true"),
		Level:      queryInt(c, "level", 0),
		AssigneeID: queryInt64(c, "assigneeId"),
		Overdue:    strings.EqualFold(c.Query("overdue"), "true"),
		From:       parseRangeTime(c.Query("from")),
		To:         parseRangeTime(c.Query("to")),
		Page:       queryInt(c, "page", 1),
		Limit:      queryInt(c, "limit", 20),
	}
}

// AdminPlatformListAppeals 治理申诉列表。
func (h *Handler) AdminPlatformListAppeals(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListAppeals(c.Request.Context(), governanceAppealQuery(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformExportAppeals 按当前筛选导出申诉（CSV）。
func (h *Handler) AdminPlatformExportAppeals(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	items, err := h.governance.ExportAppeals(c.Request.Context(), governanceAppealQuery(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	writeGovernanceCSV(c, "governance_appeals", []string{
		"id", "created_at", "appid", "app_name", "level", "status", "state_snapshot", "submitted_by", "content",
		"assignee", "due_at", "overdue", "reviewer", "reply", "internal_note", "reviewed_at", "case_id",
	}, len(items), func(i int) []string {
		item := items[i]
		return []string{
			strconv.FormatInt(item.ID, 10), csvTime(&item.CreatedAt), strconv.FormatInt(item.AppID, 10), item.AppName,
			strconv.Itoa(item.Level), item.Status, item.StateSnapshot, item.SubmittedByName, item.Content,
			item.AssigneeName, csvTime(item.DueAt), strconv.FormatBool(item.Overdue), item.ReviewAdminName,
			item.ReviewNote, item.InternalNote, csvTime(item.ReviewedAt), csvID(item.CaseID),
		}
	})
}

func writeGovernanceCSV(c *gin.Context, name string, header []string, count int, row func(int) []string) {
	filename := name + "_" + time.Now().UTC().Format("20060102_150405") + ".csv"
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	// UTF-8 BOM：表格软件按 UTF-8 打开中文列
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(c.Writer)
	defer writer.Flush()
	_ = writer.Write(header)
	for i := 0; i < count; i++ {
		_ = writer.Write(row(i))
	}
}

func csvTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04:05")
}

func csvID(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}

// ── 申诉（平台侧）──

func (h *Handler) governanceAppealID(c *gin.Context) (int64, bool) {
	appealID, err := pathInt64(c, "appealId")
	if err != nil || appealID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的申诉标识")
		return 0, false
	}
	return appealID, true
}

// AdminPlatformGetAppeal 申诉详情（含内部备注、同应用历史申诉、案件、信用分）。
func (h *Handler) AdminPlatformGetAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	result, err := h.governance.GetAppealDetail(c.Request.Context(), appealID, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformClaimAppeal 受理申诉。
func (h *Handler) AdminPlatformClaimAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	result, err := h.governance.ClaimAppeal(c.Request.Context(), appealID, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已受理", result)
}

// AdminPlatformReleaseAppeal 放回待受理队列。
func (h *Handler) AdminPlatformReleaseAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	result, err := h.governance.ReleaseAppeal(c.Request.Context(), appealID, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已放回待受理", result)
}

// AdminPlatformAppealMessage 平台回复 / 要求补充材料 / 内部备注。
func (h *Handler) AdminPlatformAppealMessage(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	var req GovernanceAppealMessageRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	message, appeal, err := h.governance.AddPlatformAppealMessage(c.Request.Context(), appealID, platformdomain.AppealMessageInput{
		Content: req.Content, Attachments: req.Attachments, Internal: req.Internal, RequestInfo: req.RequestInfo,
	}, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已发送", gin.H{"message": message, "appeal": appeal})
}

// AdminPlatformReviewAppeal 裁决治理申诉。
func (h *Handler) AdminPlatformReviewAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	var req GovernanceAppealReviewRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	partial, err := req.Partial.ToDomain()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "到期时间格式无效")
		return
	}
	appeal, err := h.governance.ReviewAppeal(c.Request.Context(), appealID, platformdomain.AppealReviewInput{
		Decision: req.Decision, Note: req.Note, InternalNote: req.InternalNote, Restore: req.Restore, Partial: partial,
	}, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "申诉已处理", appeal)
}

// ── 案件 ──

func (h *Handler) governanceCaseID(c *gin.Context) (int64, bool) {
	caseID, err := pathInt64(c, "caseId")
	if err != nil || caseID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的案件标识")
		return 0, false
	}
	return caseID, true
}

// AdminPlatformCreateCase 立案（可由异常信号一键立案）。
func (h *Handler) AdminPlatformCreateCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceCaseRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	actor := h.governanceActor(c)
	var result *platformdomain.Case
	var err error
	if signal := strings.TrimSpace(req.Signal); signal != "" {
		result, err = h.governance.CreateCaseFromSignal(c.Request.Context(), appID, signal, req.AssignToMe, actor)
	} else {
		result, err = h.governance.CreateCase(c.Request.Context(), appID, platformdomain.CaseInput{
			Title: req.Title, Category: req.Category, Severity: req.Severity, Summary: req.Summary,
			PublicSummary: req.PublicSummary, AssignToMe: req.AssignToMe,
		}, actor)
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已立案", result)
}

// AdminPlatformListCases 案件列表。
func (h *Handler) AdminPlatformListCases(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	assignee := queryInt64(c, "assigneeId")
	if strings.EqualFold(c.Query("assignee"), "me") {
		assignee, _ = adminActor(c)
	} else if strings.EqualFold(c.Query("assignee"), "none") {
		assignee = -1
	}
	result, err := h.governance.ListCases(c.Request.Context(), platformdomain.CaseQuery{
		AppID: int64(queryInt(c, "appid", 0)), Status: strings.TrimSpace(c.Query("status")),
		Open: strings.EqualFold(c.Query("open"), "true"), Severity: strings.TrimSpace(c.Query("severity")),
		Category: strings.TrimSpace(c.Query("category")), AssigneeID: assignee, Keyword: strings.TrimSpace(c.Query("keyword")),
		Page: queryInt(c, "page", 1), Limit: queryInt(c, "limit", 20),
	}, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGetCase 案件详情。
func (h *Handler) AdminPlatformGetCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	result, err := h.governance.GetCaseDetail(c.Request.Context(), caseID, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformUpdateCase 编辑案件。
func (h *Handler) AdminPlatformUpdateCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req GovernanceCaseRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.UpdateCase(c.Request.Context(), caseID, platformdomain.CaseInput{
		Title: req.Title, Category: req.Category, Severity: req.Severity, Summary: req.Summary, PublicSummary: req.PublicSummary,
	}, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已保存", result)
}

// AdminPlatformAssignCase 承办 / 取消承办。
func (h *Handler) AdminPlatformAssignCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req GovernanceCaseAssignRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.AssignCase(c.Request.Context(), caseID, req.Self, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已保存", result)
}

// AdminPlatformAddCaseNote 案件备注。
func (h *Handler) AdminPlatformAddCaseNote(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req GovernanceTextRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.AddCaseNote(c.Request.Context(), caseID, req.Content, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已添加", result)
}

// AdminPlatformAddEvidence 添加证据。
func (h *Handler) AdminPlatformAddEvidence(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req platformdomain.EvidenceInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.AddEvidence(c.Request.Context(), caseID, req, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已添加", result)
}

// AdminPlatformUpdateEvidence 切换证据对应用是否可见。
func (h *Handler) AdminPlatformUpdateEvidence(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	evidenceID, err := pathInt64(c, "evidenceId")
	if err != nil || evidenceID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的证据标识")
		return
	}
	var req GovernanceEvidenceVisibilityRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.SetEvidenceVisibility(c.Request.Context(), caseID, evidenceID, req.VisibleToApp, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已保存", result)
}

// AdminPlatformDeleteEvidence 删除证据。
func (h *Handler) AdminPlatformDeleteEvidence(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	evidenceID, err := pathInt64(c, "evidenceId")
	if err != nil || evidenceID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的证据标识")
		return
	}
	if err := h.governance.DeleteEvidence(c.Request.Context(), caseID, evidenceID, h.governanceActor(c), h.governanceScope(c)); err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已删除", gin.H{"id": evidenceID})
}

// AdminPlatformCloseCase 结案。
func (h *Handler) AdminPlatformCloseCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req platformdomain.CaseCloseInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, strike, err := h.governance.CloseCase(c.Request.Context(), caseID, req, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已结案", gin.H{"case": result, "strike": strike})
}

// AdminPlatformReopenCase 重新打开已结案件。
func (h *Handler) AdminPlatformReopenCase(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	caseID, ok := h.governanceCaseID(c)
	if !ok {
		return
	}
	var req GovernanceTextRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.ReopenCase(c.Request.Context(), caseID, req.Reason, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已重新打开", result)
}

// ── 整改通知（平台侧）──

func (h *Handler) governanceNoticeID(c *gin.Context) (int64, bool) {
	noticeID, err := pathInt64(c, "noticeId")
	if err != nil || noticeID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的整改通知标识")
		return 0, false
	}
	return noticeID, true
}

// AdminPlatformCreateNotice 下发整改通知。
func (h *Handler) AdminPlatformCreateNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceNoticeRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	input, err := req.ToInput()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "截止时间格式无效")
		return
	}
	result, err := h.governance.CreateNotice(c.Request.Context(), appID, input, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "整改通知已下发", result)
}

// AdminPlatformListNotices 整改通知列表。
func (h *Handler) AdminPlatformListNotices(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListNotices(c.Request.Context(), platformdomain.NoticeQuery{
		AppID: int64(queryInt(c, "appid", 0)), CaseID: queryInt64(c, "caseId"), Status: strings.TrimSpace(c.Query("status")),
		Open: strings.EqualFold(c.Query("open"), "true"), Overdue: strings.EqualFold(c.Query("overdue"), "true"),
		Page: queryInt(c, "page", 1), Limit: queryInt(c, "limit", 20),
	}, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformGetNotice 整改通知详情。
func (h *Handler) AdminPlatformGetNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	noticeID, ok := h.governanceNoticeID(c)
	if !ok {
		return
	}
	result, err := h.governance.GetNotice(c.Request.Context(), noticeID, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformReviewNotice 逐条验收。
func (h *Handler) AdminPlatformReviewNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	noticeID, ok := h.governanceNoticeID(c)
	if !ok {
		return
	}
	var req platformdomain.NoticeReviewInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.ReviewNotice(c.Request.Context(), noticeID, req, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已验收", result)
}

// AdminPlatformCancelNotice 撤销整改通知。
func (h *Handler) AdminPlatformCancelNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	noticeID, ok := h.governanceNoticeID(c)
	if !ok {
		return
	}
	var req GovernanceTextRequest
	_ = bind(c, &req)
	result, err := h.governance.CancelNotice(c.Request.Context(), noticeID, req.Reason, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已撤销", result)
}

// AdminPlatformExtendNotice 整改延期。
func (h *Handler) AdminPlatformExtendNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	noticeID, ok := h.governanceNoticeID(c)
	if !ok {
		return
	}
	var req GovernanceNoticeExtendRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	deadline, err := parseOptionalDateTime(req.DeadlineAt)
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "截止时间格式无效")
		return
	}
	result, err := h.governance.ExtendNotice(c.Request.Context(), noticeID, deadline, req.Days, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已延期", result)
}

// ── 违规记分 ──

// AdminPlatformCreateStrike 手动记分。
func (h *Handler) AdminPlatformCreateStrike(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req platformdomain.StrikeInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.CreateStrike(c.Request.Context(), appID, req, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已记分", result)
}

// AdminPlatformListStrikes 记分列表。
func (h *Handler) AdminPlatformListStrikes(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListStrikes(c.Request.Context(), platformdomain.StrikeQuery{
		AppID: int64(queryInt(c, "appid", 0)), Active: strings.EqualFold(c.Query("active"), "true"),
		Page: queryInt(c, "page", 1), Limit: queryInt(c, "limit", 20),
	}, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformRevokeStrike 撤销记分。
func (h *Handler) AdminPlatformRevokeStrike(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	strikeID, err := pathInt64(c, "strikeId")
	if err != nil || strikeID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的记分标识")
		return
	}
	var req GovernanceTextRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	result, err := h.governance.RevokeStrike(c.Request.Context(), strikeID, req.Reason, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已撤销", result)
}

// ── 计划治理 ──

// AdminPlatformCreateSchedule 预约治理。
func (h *Handler) AdminPlatformCreateSchedule(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceScheduleRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	input, err := req.ToInput()
	if err != nil {
		response.Error(c, http.StatusBadRequest, 40000, "执行时间格式无效")
		return
	}
	result, err := h.governance.CreateSchedule(c.Request.Context(), appID, input, h.governanceActor(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已预约", result)
}

// AdminPlatformListSchedules 计划列表。
func (h *Handler) AdminPlatformListSchedules(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	result, err := h.governance.ListSchedules(c.Request.Context(), platformdomain.ScheduleQuery{
		AppID: int64(queryInt(c, "appid", 0)), Status: strings.TrimSpace(c.Query("status")),
		Page: queryInt(c, "page", 1), Limit: queryInt(c, "limit", 20),
	}, h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminPlatformCancelSchedule 取消计划。
func (h *Handler) AdminPlatformCancelSchedule(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	scheduleID, err := pathInt64(c, "scheduleId")
	if err != nil || scheduleID <= 0 {
		response.Error(c, http.StatusBadRequest, 40000, "无效的计划标识")
		return
	}
	var req GovernanceTextRequest
	_ = bind(c, &req)
	result, err := h.governance.CancelSchedule(c.Request.Context(), scheduleID, req.Reason, h.governanceActor(c), h.governanceScope(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已取消", result)
}

// ── 应用侧（/api/admin/apps/:appkey/governance*，应用作用域）──

// AdminAppGovernance 应用管理员的治理中心。
func (h *Handler) AdminAppGovernance(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	center, err := h.governance.AppCenter(c.Request.Context(), appID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	center.CanGovern = h.hasPlatformPermission(c, service.PermissionPlatformAppGovern)
	center.CanDanger = h.governanceActor(c).CanDanger
	center.CanAppeal = center.Eligibility.CanSubmit || center.Eligibility.CanEscalate || center.PendingAppeal != nil
	response.Success(c, 200, "获取成功", center)
}

// AdminAppGovernanceHistory 应用自己的治理流水（不含内部备注与证据）。
func (h *Handler) AdminAppGovernanceHistory(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	result, err := h.governance.ListActions(c.Request.Context(), platformdomain.ActionQuery{
		AppID: appID,
		Page:  queryInt(c, "page", 1),
		Limit: queryInt(c, "limit", 20),
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	for i := range result.Items {
		result.Items[i] = result.Items[i].ForApp()
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminAppSubmitGovernanceAppeal 应用管理员提交申诉。
//
// 治理中心的写接口刻意不受 blockAdminWrite 只读闸门约束（见 middleware.enforceGovernanceAdminWrite）：
// 停运状态下唯一还能做的事就是申诉与答复整改。
func (h *Handler) AdminAppSubmitGovernanceAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	var req GovernanceAppealRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	adminID, adminName := adminActor(c)
	appeal, err := h.governance.SubmitAppeal(c.Request.Context(), appID, platformdomain.AppealCreateInput{
		Content:     req.Content,
		Attachments: req.Attachments,
	}, adminID, adminName)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "申诉已提交，等待平台审核", appeal.ForApp())
}

// AdminAppGetGovernanceAppeal 申诉详情（应用侧）。
func (h *Handler) AdminAppGetGovernanceAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	result, err := h.governance.GetAppAppealDetail(c.Request.Context(), appID, appealID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "获取成功", result)
}

// AdminAppGovernanceAppealMessage 应用在申诉里补充说明或材料。
func (h *Handler) AdminAppGovernanceAppealMessage(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	var req GovernanceAppealMessageRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	adminID, adminName := adminActor(c)
	message, appeal, err := h.governance.AddAppAppealMessage(c.Request.Context(), appID, appealID, platformdomain.AppealMessageInput{
		Content: req.Content, Attachments: req.Attachments,
	}, adminID, adminName)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "已发送", gin.H{"message": message.ForApp(), "appeal": appeal.ForApp()})
}

// AdminAppEscalateGovernanceAppeal 初审驳回后申请复审。
func (h *Handler) AdminAppEscalateGovernanceAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	var req GovernanceAppealRequest
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	adminID, adminName := adminActor(c)
	appeal, err := h.governance.EscalateAppeal(c.Request.Context(), appID, appealID, platformdomain.AppealCreateInput{
		Content: req.Content, Attachments: req.Attachments,
	}, adminID, adminName)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "复审申请已提交", appeal.ForApp())
}

// AdminAppWithdrawGovernanceAppeal 撤回进行中的申诉。
func (h *Handler) AdminAppWithdrawGovernanceAppeal(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	appealID, ok := h.governanceAppealID(c)
	if !ok {
		return
	}
	adminID, adminName := adminActor(c)
	appeal, err := h.governance.WithdrawAppeal(c.Request.Context(), appID, appealID, adminID, adminName)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "申诉已撤回", appeal.ForApp())
}

// AdminAppRespondGovernanceNotice 应用逐条答复整改要求。
func (h *Handler) AdminAppRespondGovernanceNotice(c *gin.Context) {
	if !h.governanceReady(c) {
		return
	}
	appID, ok := resolveAppID(c, h.app)
	if !ok {
		return
	}
	noticeID, ok := h.governanceNoticeID(c)
	if !ok {
		return
	}
	var req platformdomain.NoticeResponseInput
	if err := bind(c, &req); err != nil {
		response.Error(c, http.StatusBadRequest, 40000, err.Error())
		return
	}
	adminID, adminName := adminActor(c)
	result, err := h.governance.RespondNotice(c.Request.Context(), appID, noticeID, req, adminID, adminName)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response.Success(c, 200, "整改答复已提交", result.ForApp())
}

// AdminAppUploadGovernanceAttachment 应用侧上传申诉 / 整改材料（存平台存储）。
func (h *Handler) AdminAppUploadGovernanceAttachment(c *gin.Context) {
	if _, ok := resolveAppID(c, h.app); !ok {
		return
	}
	h.uploadGovernanceAttachment(c, "app")
}

// ── 内部 ──

// governanceActor 由当前会话构造治理操作者。
//
// CanDanger 在这里一次性解析好，服务层不再回头查权限 ——
// 判权分散在两层会让"到底谁能封禁"变成需要对照两处代码才能回答的问题。
func (h *Handler) governanceActor(c *gin.Context) platformdomain.Actor {
	session, ok := adminAccessSession(c)
	if !ok || session == nil {
		return platformdomain.Actor{}
	}
	return platformdomain.Actor{
		AdminID:      session.AdminID,
		AdminName:    governanceActorName(session.DisplayName, session.Account),
		IP:           c.ClientIP(),
		IsSuperAdmin: session.IsSuperAdmin,
		CanDanger:    session.IsSuperAdmin || h.hasPlatformPermission(c, service.PermissionPlatformAppDanger),
	}
}

// governanceScope 当前管理员的可见应用范围；nil 表示不限范围。
func (h *Handler) governanceScope(c *gin.Context) []int64 {
	session, ok := adminAccessSession(c)
	if !ok || session == nil {
		return []int64{-1}
	}
	return service.AllowedGovernanceAppIDs(session.IsSuperAdmin, session.Assignments)
}

func (h *Handler) hasPlatformPermission(c *gin.Context, permission string) bool {
	session, ok := adminAccessSession(c)
	if !ok || session == nil {
		return false
	}
	if session.IsSuperAdmin {
		return true
	}
	if h.admin == nil {
		return false
	}
	// 传 nil 作用域：平台级权限点只在全局作用域下才算数
	return h.admin.Authorize(c.Request.Context(), session, permission, nil) == nil
}

func governanceActorName(displayName, account string) string {
	if name := strings.TrimSpace(displayName); name != "" {
		return name
	}
	return strings.TrimSpace(account)
}
