package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"github.com/xuri/excelize/v2"
)

// 组织架构的 Excel 导入导出。
//
// 预检与正式导入跑的是同一段代码、同一个事务，预检最后回滚：预检给出的数字就是导入会得到的数字。
// 有任何致命问题时整份不导入。

const (
	importSheetName = "组织架构"
	importMaxRows   = 5000
)

// importColumns 模板列定义，导入导出共用一份，保证导出的文件能直接改完再导回去
var importColumns = []struct {
	Header string
	Width  float64
	Hint   string
}{
	{"部门路径", 32, "多级用 / 分隔，如：技术中心/平台组。留空表示只加入组织不进部门"},
	{"登录账号", 20, "必填，必须是平台已存在的管理员账号"},
	{"职位", 18, "选填，如：高级工程师"},
	{"组织角色", 12, "管理员 / 主管 / 成员 / 访客，留空时新成员为成员、已有成员不变"},
	{"岗位名称", 18, "选填，必须是本组织已有的岗位"},
	{"是否负责人", 12, "是 / 否，留空默认否"},
	{"汇报给", 20, "选填，填上级的登录账号，必须与本人同部门"},
}

// importRole 认角色名与英文标识两种写法
func importRole(value string) string {
	value = strings.TrimSpace(value)
	for _, role := range orgdomain.BuiltinRoles() {
		if value == role.Name || strings.EqualFold(value, role.Key) {
			return role.Key
		}
	}
	return value
}

// ExportOrganization 导出组织架构
func (s *OrganizationService) ExportOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]byte, string, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermExport)
	if err != nil {
		return nil, "", err
	}
	store := s.pg.Org()
	members, err := store.AllMembers(ctx, sess.org.ID)
	if err != nil {
		return nil, "", err
	}
	posts, err := store.AllDepartmentPosts(ctx, sess.org.ID)
	if err != nil {
		return nil, "", err
	}
	accounts := make(map[int64]string, len(members))
	for _, m := range members {
		accounts[m.AdminID] = m.Account
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := writeImportSheet(f, sess.org.Name); err != nil {
		return nil, "", err
	}
	row := 2
	write := func(values ...any) error {
		cell, err := excelize.CoordinatesToCellName(1, row)
		if err != nil {
			return err
		}
		row++
		return f.SetSheetRow(importSheetName, cell, &values)
	}
	for _, m := range members {
		role := orgdomain.RoleName(m.OrgRole)
		if len(m.Departments) == 0 { // 没有部门的成员也要导出，否则导回去会丢人
			if err := write("", m.Account, m.Title, role, "", "否", ""); err != nil {
				return nil, "", err
			}
		}
		for _, d := range m.Departments {
			post := posts[pgrepo.OrgPostKey{DeptID: d.ID, AdminID: m.AdminID}]
			leader, path := "否", d.FullName
			if d.IsLeader {
				leader = "是"
			}
			if path == "" {
				path = d.Name
			}
			if err := write(strings.ReplaceAll(path, " / ", "/"), m.Account, m.Title, role, post.Position, leader, accounts[post.ReportingTo]); err != nil {
				return nil, "", err
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", err
	}
	if err := store.Log(ctx, sess.org.ID, sess.log(orgdomain.ActDataExport, "organization", sess.org.UUID, fmt.Sprintf("导出 %d 名成员", len(members)))); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fmt.Sprintf("%s-组织架构-%s.xlsx", sess.org.Name, time.Now().Format("20060102")), nil
}

// ExportTemplate 空白导入模板
func (s *OrganizationService) ExportTemplate(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]byte, string, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermImport)
	if err != nil {
		return nil, "", err
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := writeImportSheet(f, sess.org.Name); err != nil {
		return nil, "", err
	}
	if err := writeHintSheet(f); err != nil {
		return nil, "", err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "组织架构导入模板.xlsx", nil
}

// orgImport 一次导入的中间状态
type orgImport struct {
	s        *OrganizationService
	sess     *orgSession
	tx       *pgrepo.OrgStore
	rows     []orgdomain.ImportRow
	accounts map[string]int64
	depts    map[string]int64 // 部门路径 → ID
	result   *orgdomain.ImportResult
}

func (i *orgImport) issue(row orgdomain.ImportRow, field, value, message string, fatal bool) {
	i.result.Issues = append(i.result.Issues, orgdomain.ImportIssue{RowNo: row.RowNo, Field: field, Value: value, Message: message, Fatal: fatal})
}

// soft 业务错误记成问题并继续，内部错误中止
func (i *orgImport) soft(err error, row orgdomain.ImportRow, field, value string, fatal bool) error {
	var appErr *apperrors.AppError
	if err == nil || !errors.As(err, &appErr) {
		return err
	}
	i.issue(row, field, value, appErr.Message, fatal)
	return nil
}

func (i *orgImport) admin(account string) int64 { return i.accounts[strings.ToLower(account)] }

// ImportOrganization 导入组织架构；dryRun 只给出结果不落库
func (s *OrganizationService) ImportOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID string, data []byte, dryRun bool) (*orgdomain.ImportResult, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermImport)
	if err != nil {
		return nil, err
	}
	if !sess.can.CanWide(orgdomain.PermMemberWrite) {
		return nil, denyOrg(sess.can, orgdomain.PermMemberWrite)
	}
	rows, err := parseImportRows(data)
	if err != nil {
		return nil, err
	}
	result := &orgdomain.ImportResult{DryRun: dryRun, TotalRows: len(rows), Issues: []orgdomain.ImportIssue{}}
	if len(rows) == 0 {
		result.Issues = append(result.Issues, orgdomain.ImportIssue{Message: "表格中没有可导入的数据行", Fatal: true})
		return result, nil
	}
	job := &orgImport{s: s, sess: sess, rows: rows, result: result, depts: map[string]int64{}}
	err = s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error {
		job.tx = tx
		for _, step := range []func(context.Context) error{job.check, job.departments, job.members, job.posts} {
			if err := step(ctx); err != nil {
				return err
			}
			if hasFatal(result.Issues) {
				return errOrgDryRun
			}
		}
		if dryRun {
			return errOrgDryRun
		}
		return tx.Log(ctx, sess.org.ID, sess.log(orgdomain.ActDataImport, "organization", sess.org.UUID,
			fmt.Sprintf("导入：新增 %d 人，更新 %d 人，新建 %d 个部门", result.MemberAdded, result.MemberUpdate, result.DeptCreated)))
	})
	if err != nil && !errors.Is(err, errOrgDryRun) {
		return nil, err
	}
	if hasFatal(result.Issues) {
		result.Skipped, result.DeptCreated, result.MemberAdded, result.MemberUpdate = len(rows), 0, 0, 0
	}
	return result, nil
}

// check 不碰数据就能判定的问题，一次列全
func (i *orgImport) check(ctx context.Context) error {
	names := make([]string, 0, len(i.rows))
	for _, row := range i.rows {
		names = append(names, row.Account)
		if row.ReportTo != "" {
			names = append(names, row.ReportTo)
		}
	}
	var err error
	if i.accounts, err = i.tx.AdminIDsByAccount(ctx, names); err != nil {
		return err
	}
	for _, row := range i.rows {
		if row.Account == "" {
			i.issue(row, "登录账号", "", "登录账号不能为空", true)
		} else if i.admin(row.Account) == 0 {
			i.issue(row, "登录账号", row.Account, "平台中不存在该管理员账号", true)
		}
		if row.OrgRole != "" && row.OrgRole != orgdomain.RoleOwner {
			if err := i.soft(checkAssignRole(i.sess.can, row.OrgRole), row, "组织角色", row.OrgRole, true); err != nil {
				return err
			}
		}
		if err := i.soft(orgText(&row.Title, "职位", 64, false, 0), row, "职位", row.Title, true); err != nil {
			return err
		}
		if row.ReportTo != "" && i.admin(row.ReportTo) == 0 {
			i.issue(row, "汇报给", row.ReportTo, "上级账号不在平台中，将忽略", false)
		}
		if row.DeptPath == "" && (row.IsLeader || row.Position != "" || row.ReportTo != "") {
			i.issue(row, "部门路径", "", "没有填部门，岗位、负责人与汇报关系将忽略", false)
		}
	}
	return nil
}

// blocked 非平台侧且该场景要审批时不能走导入，否则导入就成了绕开审批的口子
func (i *orgImport) blocked(ctx context.Context, permission, trigger string) (bool, error) {
	if i.sess.can.CanPlatform(permission) {
		return false, nil
	}
	chain, err := i.tx.ActiveChain(ctx, i.sess.org.ID, trigger)
	return chain != nil, err
}

// departments 按路径逐级找到或新建部门
func (i *orgImport) departments(ctx context.Context) error {
	existing, err := i.tx.ListDepartments(ctx, i.sess.org.ID, "", nil)
	if err != nil {
		return err
	}
	type key struct {
		parent int64
		name   string
	}
	index := make(map[key]pgrepo.OrgDept, len(existing))
	for _, d := range existing {
		var parent int64
		if d.ParentID != nil {
			parent = *d.ParentID
		}
		index[key{parent, d.Name}] = pgrepo.OrgDept{ID: d.ID, UUID: d.UUID, Name: d.Name, ParentID: d.ParentID, Path: d.Path, Depth: d.Depth, Status: d.Status}
	}
	for _, row := range i.rows {
		if row.DeptPath == "" || i.depts[row.DeptPath] != 0 {
			continue
		}
		var parent *pgrepo.OrgDept
		var parentID int64
		for _, name := range strings.Split(row.DeptPath, "/") {
			d, ok := index[key{parentID, name}]
			if !ok {
				if !i.sess.can.CanWide(orgdomain.PermDeptWrite) {
					return i.soft(denyOrg(i.sess.can, orgdomain.PermDeptWrite), row, "部门路径", row.DeptPath, true)
				}
				if i.result.DeptCreated == 0 {
					blocked, err := i.blocked(ctx, orgdomain.PermDeptWrite, orgdomain.TriggerDeptCreate)
					if err != nil {
						return err
					}
					if blocked {
						i.issue(row, "部门路径", row.DeptPath, "新建部门需要审批，请先在组织架构里提交", true)
						return nil
					}
				}
				if err := orgText(&name, "部门名称", 64, true, 40058); err != nil {
					return i.soft(err, row, "部门路径", row.DeptPath, true)
				}
				created, err := i.tx.CreateDept(ctx, i.sess.org, parent, orgdomain.CreateDeptInput{Name: name, Kind: "department"})
				if err != nil {
					return i.soft(err, row, "部门路径", row.DeptPath, true)
				}
				d = *created
				index[key{parentID, name}] = d
				i.result.DeptCreated++
			}
			parent, parentID = &d, d.ID
		}
		i.depts[row.DeptPath] = parentID
	}
	return nil
}

// members 加人、改角色与职位、进部门。新成员按（角色、职位）成批写入
func (i *orgImport) members(ctx context.Context) error {
	type profile struct{ role, title string }
	ids := make([]int64, 0, len(i.rows))
	want, first := map[int64]profile{}, map[int64]orgdomain.ImportRow{}
	for _, row := range i.rows {
		id := i.admin(row.Account)
		p, seen := want[id]
		if !seen {
			ids = append(ids, id)
			first[id] = row
		}
		if p.role == "" {
			p.role = row.OrgRole
		}
		if p.title == "" {
			p.title = row.Title
		}
		want[id] = p
	}
	current, err := i.tx.MembersByID(ctx, i.sess.org.ID, ids)
	if err != nil {
		return err
	}
	known := map[int64]bool{}
	for k := range current {
		m := &current[k]
		if m.Status == "left" {
			continue
		}
		known[m.AdminID] = true
		row, p := first[m.AdminID], want[m.AdminID]
		if p.role != "" && p.role != m.OrgRole {
			if err := i.changeRole(ctx, row, m, p.role); err != nil {
				return err
			}
		}
		if p.title != "" && p.title != m.Title {
			if err := i.tx.UpdateMember(ctx, i.sess.org.ID, m.AdminID, &p.title, nil); err != nil {
				return err
			}
		}
		i.result.MemberUpdate++
	}
	groups, order := map[profile][]int64{}, []profile{}
	for _, id := range ids {
		if known[id] {
			continue
		}
		p := want[id]
		if p.role == orgdomain.RoleOwner {
			i.issue(first[id], "组织角色", "", "所有者只能通过转让产生", true)
			return nil
		}
		if p.role == "" {
			p.role = orgdomain.RoleMember
		}
		if groups[p] == nil {
			order = append(order, p)
		}
		groups[p] = append(groups[p], id)
	}
	if len(order) > 0 {
		blocked, err := i.blocked(ctx, orgdomain.PermMemberWrite, orgdomain.TriggerMemberJoin)
		if err != nil {
			return err
		}
		if blocked {
			i.issue(first[groups[order[0]][0]], "登录账号", "", "新成员加入需要审批，请在成员页提交", true)
			return nil
		}
	}
	for _, p := range order {
		added, err := i.tx.AddMembers(ctx, i.sess.org, groups[p], p.role, p.title, i.sess.actor())
		if err != nil {
			return i.soft(err, first[groups[p][0]], "", "", true)
		}
		i.result.MemberAdded += len(added)
	}
	byDept, deptOrder := map[string][]int64{}, []string{}
	firstRow := map[string]orgdomain.ImportRow{}
	for _, row := range i.rows {
		if row.DeptPath == "" {
			continue
		}
		if byDept[row.DeptPath] == nil {
			deptOrder = append(deptOrder, row.DeptPath)
			firstRow[row.DeptPath] = row
		}
		byDept[row.DeptPath] = append(byDept[row.DeptPath], i.admin(row.Account))
	}
	for _, path := range deptOrder {
		if err := i.soft(i.tx.AddToDepts(ctx, i.sess.org.ID, uniqueIDs(byDept[path]), []int64{i.depts[path]}), firstRow[path], "部门路径", path, true); err != nil {
			return err
		}
	}
	return nil
}

func (i *orgImport) changeRole(ctx context.Context, row orgdomain.ImportRow, m *orgdomain.Member, role string) error {
	if role == orgdomain.RoleOwner {
		i.issue(row, "组织角色", "", "所有者只能通过转让产生，角色不变", false)
		return nil
	}
	if err := i.s.manageMember(i.sess, orgdomain.PermMemberRole, m); err != nil {
		return i.soft(err, row, "组织角色", orgdomain.RoleName(role), false)
	}
	blocked, err := i.blocked(ctx, orgdomain.PermMemberRole, orgdomain.TriggerRoleChange)
	if err != nil {
		return err
	}
	if blocked {
		i.issue(row, "组织角色", orgdomain.RoleName(role), "角色变更需要审批，角色不变", false)
		return nil
	}
	return i.tx.SetMemberRole(ctx, i.sess.org.ID, m.AdminID, role)
}

// posts 岗位、负责人，再写汇报关系：上级要先进了部门才写得进去
func (i *orgImport) posts(ctx context.Context) error {
	positions, err := i.tx.ListPositions(ctx, i.sess.org.ID)
	if err != nil {
		return err
	}
	byName := make(map[string]string, len(positions))
	for _, p := range positions {
		byName[p.Name] = p.UUID
	}
	for _, row := range i.rows {
		if row.DeptPath == "" || (row.Position == "" && !row.IsLeader) {
			continue
		}
		in, deptID := orgdomain.SetDeptMemberInput{}, i.depts[row.DeptPath]
		if row.Position != "" {
			if id := byName[row.Position]; id != "" {
				in.PositionUUID = &id
			} else {
				i.issue(row, "岗位名称", row.Position, "本组织没有该岗位，将忽略", false)
			}
		}
		if row.IsLeader {
			if err := i.sess.checkAppoint(deptID); err != nil {
				if err := i.soft(err, row, "是否负责人", "是", false); err != nil {
					return err
				}
			} else {
				yes := true
				in.IsLeader = &yes
			}
		}
		if err := i.soft(i.tx.SetDepartmentMember(ctx, i.sess.org.ID, deptID, i.admin(row.Account), in), row, "", "", false); err != nil {
			return err
		}
	}
	for _, row := range i.rows {
		supervisor := i.admin(row.ReportTo)
		if row.DeptPath == "" || row.ReportTo == "" || supervisor == 0 {
			continue
		}
		err := i.tx.SetDepartmentMember(ctx, i.sess.org.ID, i.depts[row.DeptPath], i.admin(row.Account), orgdomain.SetDeptMemberInput{ReportingTo: &supervisor})
		if err := i.soft(err, row, "汇报给", row.ReportTo, false); err != nil {
			return err
		}
	}
	return nil
}

func writeImportSheet(f *excelize.File, orgName string) error {
	index, err := f.NewSheet(importSheetName)
	if err != nil {
		return err
	}
	f.SetActiveSheet(index)
	_ = f.DeleteSheet("Sheet1")

	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"4F46E5"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return err
	}

	for i, col := range importColumns {
		cell, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(importSheetName, cell, col.Header); err != nil {
			return err
		}
		name, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return err
		}
		if err := f.SetColWidth(importSheetName, name, name, col.Width); err != nil {
			return err
		}
		// 表头批注承载填写说明，用户不用来回翻文档
		if err := f.AddComment(importSheetName, excelize.Comment{
			Cell: cell, Author: "Aegis",
			Paragraph: []excelize.RichTextRun{{Text: col.Hint}},
		}); err != nil {
			return err
		}
	}
	lastCol, err := excelize.ColumnNumberToName(len(importColumns))
	if err != nil {
		return err
	}
	if err := f.SetCellStyle(importSheetName, "A1", lastCol+"1", headerStyle); err != nil {
		return err
	}
	if err := f.SetPanes(importSheetName, &excelize.Panes{
		Freeze: true, Split: false, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	}); err != nil {
		return err
	}
	return f.SetSheetProps(importSheetName, &excelize.SheetPropsOptions{})
}

func writeHintSheet(f *excelize.File) error {
	const sheet = "填写说明"
	if _, err := f.NewSheet(sheet); err != nil {
		return err
	}
	_ = f.SetColWidth(sheet, "A", "A", 20)
	_ = f.SetColWidth(sheet, "B", "B", 80)
	rows := [][]string{{"列名", "说明"}}
	for _, col := range importColumns {
		rows = append(rows, []string{col.Header, col.Hint})
	}
	rows = append(rows,
		[]string{"", ""},
		[]string{"导入规则", "部门路径中不存在的层级会自动创建；已存在的按名称匹配，不会重复建"},
		[]string{"", "登录账号必须是平台已有的管理员，导入不会创建新账号"},
		[]string{"", "同一人可以出现在多行，表示同时归属多个部门"},
		[]string{"", "建议先用「仅校验」跑一遍，确认无误后再正式导入"},
	)
	for i, row := range rows {
		for j, val := range row {
			cell, err := excelize.CoordinatesToCellName(j+1, i+1)
			if err != nil {
				return err
			}
			if err := f.SetCellValue(sheet, cell, val); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseImportRows(data []byte) ([]orgdomain.ImportRow, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, apperrors.New(40084, http.StatusBadRequest, "无法读取该 Excel 文件")
	}
	defer f.Close()

	sheet := importSheetName
	if _, err := f.GetSheetIndex(sheet); err != nil || !sheetExists(f, sheet) {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, apperrors.New(40085, http.StatusBadRequest, "Excel 文件中没有工作表")
		}
		sheet = sheets[0]
	}

	raw, err := f.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	if len(raw) <= 1 {
		return nil, nil
	}
	if len(raw)-1 > importMaxRows {
		return nil, apperrors.New(40086, http.StatusBadRequest,
			fmt.Sprintf("单次最多导入 %d 行，当前 %d 行", importMaxRows, len(raw)-1))
	}

	rows := make([]orgdomain.ImportRow, 0, len(raw)-1)
	for i, cells := range raw[1:] {
		row := orgdomain.ImportRow{RowNo: i + 2}
		row.DeptPath = strings.Join(splitDeptPath(cellAt(cells, 0)), "/")
		row.Account = strings.TrimSpace(cellAt(cells, 1))
		row.Title = strings.TrimSpace(cellAt(cells, 2))
		row.OrgRole = importRole(cellAt(cells, 3))
		row.Position = strings.TrimSpace(cellAt(cells, 4))
		row.IsLeader = isTruthy(cellAt(cells, 5))
		row.ReportTo = strings.TrimSpace(cellAt(cells, 6))

		// 整行空白是表格末尾的残留，静默跳过而不是报一堆「账号为空」
		if row.DeptPath == "" && row.Account == "" && row.Title == "" {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func sheetExists(f *excelize.File, name string) bool {
	for _, s := range f.GetSheetList() {
		if s == name {
			return true
		}
	}
	return false
}

func cellAt(cells []string, idx int) string {
	if idx < len(cells) {
		return cells[idx]
	}
	return ""
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "是", "y", "yes", "true", "1", "√":
		return true
	}
	return false
}

func splitDeptPath(path string) []string {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' || r == '>' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func hasFatal(issues []orgdomain.ImportIssue) bool {
	for _, i := range issues {
		if i.Fatal {
			return true
		}
	}
	return false
}
