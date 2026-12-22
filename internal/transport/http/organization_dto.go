package httptransport

import orgdomain "aegis/internal/domain/organization"

// 组织接口的请求体大多直接是领域层的输入类型，这里只放领域层没有对应物的那几个。

// OrgStatusRequest 改组织状态
type OrgStatusRequest struct {
	Status string `json:"status"` // active / suspended / archived
	Reason string `json:"reason"` // 停用、归档时填写，展示给组织成员
}

// OrgBatchStatusRequest 批量改状态，最多 100 个
type OrgBatchStatusRequest struct {
	OrgIDs []string `json:"orgIds"`
	Status string   `json:"status"`
	Reason string   `json:"reason"`
}

// OrgMoveRequest 移动组织；parentId 为空串即成为顶级组织
type OrgMoveRequest struct {
	ParentID string `json:"parentId"`
}

// OrgTransferRequest 转让所有权
type OrgTransferRequest struct {
	NewOwnerAdminID int64 `json:"newOwnerAdminId"`
}

// OrgDeptBatchRequest 按大纲批量建部门
type OrgDeptBatchRequest struct {
	ParentID string                  `json:"parentId"`
	Items    []orgdomain.DeptOutline `json:"items"`
}

// OrgDeptMergeRequest 并入目标部门
type OrgDeptMergeRequest struct {
	TargetID string `json:"targetId"`
}

// OrgAdminIDsRequest 一组管理员
type OrgAdminIDsRequest struct {
	AdminIDs []int64 `json:"adminIds"`
}

// OrgBindAppRequest 绑定应用；owned 表示应用归该组织所有，仅平台管理员可设
type OrgBindAppRequest struct {
	AppID int64 `json:"appId"`
	Owned bool  `json:"owned"`
}

// OrgApprovalDecisionRequest 审批结论；驳回必须填 comment
type OrgApprovalDecisionRequest struct {
	Action  string `json:"action"` // approved / rejected
	Comment string `json:"comment"`
}

// OrgApprovalReassignRequest 转交当前步骤
type OrgApprovalReassignRequest struct {
	AdminID int64  `json:"adminId"`
	Comment string `json:"comment"`
}
