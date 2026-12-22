package organization

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Rules 组织规则，存在 organizations.settings.rules。每一项都有执行点：
//
//	employeeNo       数据库函数 org_next_employee_no（成员写入触发器）
//	leaderManage     OrgAccessControl.Resolve（负责人与代理人的部门范围权限）
//	inviteExpireDays OrgStore.CreateInvitations / ResendInvitation
//	allowSelfLeave   OrganizationService.LeaveOrganization
//	memberVisibility OrgAccessControl.Resolve（成员与访客的可见范围）
type Rules struct {
	EmployeeNo       EmployeeNoRule `json:"employeeNo"`
	LeaderManage     bool           `json:"leaderManage"`
	InviteExpireDays int            `json:"inviteExpireDays"`
	AllowSelfLeave   bool           `json:"allowSelfLeave"`
	MemberVisibility string         `json:"memberVisibility"` // all / dept
}

// EmployeeNoRule 工号规则：前缀 + 补零流水
type EmployeeNoRule struct {
	Auto   bool   `json:"auto"`
	Prefix string `json:"prefix"`
	Digits int    `json:"digits"`
}

// DefaultRules 未保存过规则的组织按它处理；工号三项与迁移 000215 的函数缺省值一致
func DefaultRules() Rules {
	return Rules{
		EmployeeNo:       EmployeeNoRule{Auto: true, Prefix: "E", Digits: 5},
		LeaderManage:     true,
		InviteExpireDays: 7,
		AllowSelfLeave:   true,
		MemberVisibility: "all",
	}
}

// Validate 保存前校验
func (r *Rules) Validate() error {
	r.EmployeeNo.Prefix = strings.ToUpper(strings.TrimSpace(r.EmployeeNo.Prefix))
	for _, c := range r.EmployeeNo.Prefix {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return errors.New("工号前缀只能包含字母、数字与短横线")
		}
	}
	switch {
	case utf8.RuneCountInString(r.EmployeeNo.Prefix) > 12:
		return errors.New("工号前缀最多 12 个字符")
	case r.EmployeeNo.Digits < 3 || r.EmployeeNo.Digits > 10:
		return errors.New("工号位数需在 3 到 10 之间")
	case r.InviteExpireDays < 1 || r.InviteExpireDays > 90:
		return errors.New("邀请有效期需在 1 到 90 天之间")
	case r.MemberVisibility != "all" && r.MemberVisibility != "dept":
		return errors.New("成员可见范围无效")
	}
	return nil
}

// EffectiveStatus 实际生效的状态：到期后即便 status 仍是 active 也按 expired 处理
func EffectiveStatus(status string, expiresAt *time.Time, now time.Time) string {
	if status == "active" && expiresAt != nil && !expiresAt.After(now) {
		return "expired"
	}
	return status
}
