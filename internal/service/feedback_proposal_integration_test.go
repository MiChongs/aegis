package service

import (
	"bytes"
	"testing"
	"time"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
	"aegis/pkg/timeutil"

	"go.uber.org/zap"
)

func timeNow() time.Time { return timeutil.Now() }

// 新功能提议的端到端集成测试：真实 Postgres，迁移跑两遍（含 000189）。
//
// 走一遍「功能建议分类默认公开 → 提交即登记提议、提议人自动想要 → 别的用户看得到、能投能改能撤 →
// 投票中不给分项票数 → 别的应用看不到 → 期满想要多进待做、少则不再公开（提议人自己仍能看）→
// 不采纳不再公开、已解决算已上线 → 管理端各阶段计数，且 SQL 判定的阶段与 Go 判定一致 → 分类开关保存」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestFeedbackProposalIntegration
func TestFeedbackProposalIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID, otherAppID = int64(33000), int64(33001)
	for _, id := range []int64{appID, otherAppID} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'proposal-test') ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO storage_configs (scope, provider, config_name, access_mode, enabled, is_default, proxy_download, config_data)
VALUES ('global', 'local', 'default', 'public', TRUE, TRUE, FALSE, $1)`, map[string]any{"root_dir": t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	svc := NewTicketService(zap.NewNop(), pg, nil, nil, NewStorageService(zap.NewNop(), pg, nil, "test"))

	session := func(account string, app int64) *authdomain.Session {
		return &authdomain.Session{UserID: insertTestUser(t, ctx, pool, app, account, "0"), AppID: app, Account: account}
	}
	sessA, sessB, sessC := session("pp-a", appID), session("pp-b", appID), session("pp-c", appID)
	sessOther := session("pp-x", otherAppID)
	if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (user_id, nickname) VALUES ($1, '提议人 A')`, sessA.UserID); err != nil {
		t.Fatal(err)
	}
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ('pp-admin', 'x', '产品经理', TRUE) RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	admin := &admindomain.AccessContext{Session: admindomain.Session{AdminID: adminID, Account: "pp-admin", IsSuperAdmin: true}}

	// ── 迁移：平台级功能建议改为新功能提议并公开 ──
	categories, err := svc.FeedbackCategories(ctx, sessA)
	if err != nil {
		t.Fatal(err)
	}
	var bug, feature FeedbackCategory
	for _, item := range categories {
		switch item.Key {
		case "feedback_bug":
			bug = item
		case "feedback_feature":
			feature = item
		}
	}
	if !feature.Proposal || feature.Name != "新功能提议" || bug.Proposal {
		t.Fatalf("功能建议应改名为新功能提议并公开，问题反馈不公开：feature=%+v bug=%+v", feature, bug)
	}

	// ── 提交：公开分类登记提议，提议人自动想要；普通分类不登记 ──
	img, err := svc.UploadFeedbackAttachment(ctx, sessA, TicketAttachmentInput{
		FileName: "mock.png", ContentLength: int64(len(tinyPNG())), Content: bytes.NewReader(tinyPNG()), Kind: "image",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateFeedback(ctx, sessA, FeedbackCreateInput{
		CategoryID: feature.ID, Title: "来电", Content: "来电时显示归属地与标记", Contact: "13800000000", ImageIDs: []int64{img.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := created.ID
	if enabled, err := svc.ProposalPolicy(ctx, admin, appID, nil); err != nil || !enabled {
		t.Fatalf("默认允许提交：%v %v", enabled, err)
	}
	off := false
	if _, err := svc.ProposalPolicy(ctx, &admindomain.AccessContext{}, appID, &off); errCode(err) != 40311 {
		t.Fatalf("权限不足：%v", err)
	}
	if enabled, err := svc.ProposalPolicy(ctx, admin, appID, &off); err != nil || enabled {
		t.Fatalf("暂停提交：%v %v", enabled, err)
	}
	if _, err := svc.CreateFeedback(ctx, sessB, FeedbackCreateInput{CategoryID: feature.ID, Title: "暂停", Content: "拒绝旧客户端提交"}); errCode(err) != 40973 {
		t.Fatalf("暂停提交仍能新增提议：%v", err)
	}
	paused, err := svc.FeedbackCategories(ctx, sessA)
	if err != nil || len(paused) != len(categories) {
		t.Fatalf("分类仍可见：%v", err)
	}
	for _, category := range paused {
		if category.SubmissionPaused != category.Proposal {
			t.Fatalf("暂停范围：%+v", category)
		}
	}
	if _, err := svc.CreateProposalComment(ctx, sessB, first, ProposalCommentInput{Content: "仍可评论"}); err != nil {
		t.Fatal(err)
	}
	plain, err := svc.CreateFeedback(ctx, sessA, FeedbackCreateInput{CategoryID: bug.ID, Title: "闪退", Content: "打开就闪退"})
	if err != nil {
		t.Fatal(err)
	}
	if row, err := pg.GetProposal(ctx, plain.ID, sessA.UserID); err != nil || row != nil {
		t.Fatalf("普通分类的反馈不应登记为提议：%+v / %v", row, err)
	}

	list := func(sess *authdomain.Session, phase string) *ProposalList {
		t.Helper()
		result, err := svc.ListProposals(ctx, sess, phase, "", 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if !list(sessA, "").SubmissionPaused || list(sessOther, "").SubmissionPaused {
		t.Fatal("不同应用的提议开关应独立")
	}
	own := list(sessA, "").Items
	if len(own) != 1 || own[0].ID != first || own[0].Participants != 1 || own[0].MyVote != "want" || !own[0].Mine ||
		!own[0].CanVote || own[0].Phase != "voting" || own[0].WantCount != nil || own[0].Author.Name != "提议人 A" || own[0].ImageCount != 1 {
		t.Fatalf("提议人看到自己的提议：1 人参与、已想要、投票中、不给分项票数，得到 %+v", own)
	}

	// ── 别的用户：看得到、能投、能改、能撤 ──
	seen := list(sessB, "").Items
	if len(seen) != 1 || seen[0].Mine || seen[0].MyVote != "" {
		t.Fatalf("同应用的其他用户应看到这条提议且还没投，得到 %+v", seen)
	}
	vote := func(sess *authdomain.Session, id int64, value string) *ProposalSummary {
		t.Helper()
		summary, err := svc.VoteProposal(ctx, sess, id, value)
		if err != nil {
			t.Fatal(err)
		}
		return summary
	}
	if got := vote(sessB, first, "unwant"); got.Participants != 2 || got.MyVote != "unwant" {
		t.Fatalf("B 不想要后应 2 人参与，得到 %+v", got)
	}
	if got := vote(sessB, first, "none"); got.Participants != 1 || got.MyVote != "" {
		t.Fatalf("B 撤回后应回到 1 人参与，得到 %+v", got)
	}
	if got := vote(sessB, first, "want"); got.Participants != 2 || got.MyVote != "want" {
		t.Fatalf("B 想要后应 2 人参与，得到 %+v", got)
	}
	vote(sessC, first, "unwant")
	if _, err := svc.VoteProposal(ctx, sessB, first, "maybe"); errCode(err) != 40000 {
		t.Fatalf("未知投票值应被拒，得到 %v", err)
	}

	detail, err := svc.ProposalDetail(ctx, sessB, first)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Content != "来电时显示归属地与标记" || len(detail.Images) != 1 || detail.Images[0].ID != img.ID || detail.Participants != 3 {
		t.Fatalf("详情应带完整描述与提议里的图片，得到 %+v", detail)
	}

	// ── 别的应用看不到 ──
	if items := list(sessOther, "").Items; len(items) != 0 {
		t.Fatalf("别的应用不应看到这条提议，得到 %+v", items)
	}
	if _, err := svc.ProposalDetail(ctx, sessOther, first); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("别的应用读详情应按不存在回答，得到 %v", err)
	}
	if _, err := svc.VoteProposal(ctx, sessOther, first, "want"); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("别的应用投票应按不存在回答，得到 %v", err)
	}

	// ── 第二条（想要少）与第三条（会被不采纳）──
	resume := true
	if _, err := svc.ProposalPolicy(ctx, admin, appID, &resume); err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateFeedback(ctx, sessB, FeedbackCreateInput{CategoryID: feature.ID, Title: "红米 K100 Pro", Content: "适配红米 K100 Pro"})
	if err != nil {
		t.Fatal(err)
	}
	vote(sessA, second.ID, "unwant")
	vote(sessC, second.ID, "unwant")
	third, err := svc.CreateFeedback(ctx, sessC, FeedbackCreateInput{CategoryID: feature.ID, Title: "主题商店", Content: "做一个主题商店"})
	if err != nil {
		t.Fatal(err)
	}
	if items := list(sessA, "voting").Items; len(items) != 3 {
		t.Fatalf("三条都在投票中，得到 %d 条", len(items))
	}

	// ── 期满：想要多进待做，少则不再公开 ──
	if _, err := pool.Exec(ctx, `UPDATE feedback_proposals SET voting_ends_at = NOW() - INTERVAL '1 minute' WHERE ticket_id = ANY($1)`,
		[]int64{first, second.ID}); err != nil {
		t.Fatal(err)
	}
	planned := list(sessC, "planned").Items
	if len(planned) != 1 || planned[0].ID != first || planned[0].CanVote || planned[0].WantCount == nil ||
		*planned[0].WantCount != 2 || *planned[0].UnwantCount != 1 || planned[0].PhaseText != "待做" {
		t.Fatalf("2 想要 1 不想要期满应进待做并公开票数，得到 %+v", planned)
	}
	if _, err := svc.VoteProposal(ctx, sessC, first, "want"); errCode(err) != errCodeProposalVotingClosed {
		t.Fatalf("期满后投票应得到 40986，得到 %v", err)
	}
	for _, item := range list(sessA, "").Items {
		if item.ID == second.ID {
			t.Fatal("想要不多于不想要的提议期满后不应再公开")
		}
	}
	if _, err := svc.ProposalDetail(ctx, sessA, second.ID); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("未通过的提议别人读详情应按不存在回答，得到 %v", err)
	}
	if mine, err := svc.ProposalDetail(ctx, sessB, second.ID); err != nil || mine.Phase != "declined" || mine.PhaseText != "未通过" {
		t.Fatalf("提议人自己仍能看到未通过的提议，得到 %+v / %v", mine, err)
	}

	// ── 不采纳不再公开；已解决算已上线 ──
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'rejected' WHERE id = $1`, third.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'resolved', resolved_at = NOW() WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	public := list(sessB, "").Items
	if len(public) != 1 || public[0].ID != first || public[0].Phase != "done" || public[0].PhaseText != "已上线" {
		t.Fatalf("公开列表只剩已上线的那条，得到 %+v", public)
	}
	if done := list(sessB, "done").Items; len(done) != 1 {
		t.Fatalf("按已上线筛选应有 1 条，得到 %d", len(done))
	}

	// ── 管理端：全部阶段都看得到，SQL 判定的阶段与 Go 判定一致 ──
	all, err := svc.ListAdminProposals(ctx, admin, ticketdomain.ProposalAdminQuery{AppID: ptrInt64(appID)})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 3 || all.Phases["done"] != 1 || all.Phases["declined"] != 1 || all.Phases["closed"] != 1 {
		t.Fatalf("管理端应看到 3 条，各阶段 1 条，得到 total=%d phases=%v", all.Total, all.Phases)
	}
	for _, phase := range []string{"done", "declined", "closed", "voting", "planned"} {
		page, err := svc.ListAdminProposals(ctx, admin, ticketdomain.ProposalAdminQuery{AppID: ptrInt64(appID), Phase: phase})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != all.Phases[phase] {
			t.Fatalf("%s：总数 %d 与计数 %d 不一致", phase, page.Total, all.Phases[phase])
		}
		for _, item := range page.Items {
			if item.Proposal == nil || item.Proposal.Phase != phase {
				t.Fatalf("%s：按阶段筛出的提议 Go 判定为 %+v", phase, item.Proposal)
			}
		}
	}
	rows, _, _, err := pg.ListAdminProposals(ctx, ticketdomain.ProposalAdminQuery{AppID: ptrInt64(appID), Page: 1, Limit: 20}, ticketdomain.Scope{All: true}, timeNow())
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		goPhase := ticketdomain.ProposalPhase(rows[i].Ticket.Status, rows[i].Ticket.ResolvedAt, rows[i].Decision, rows[i].WantCount, rows[i].UnwantCount, rows[i].VotingEndsAt, timeNow())
		if rows[i].SQLPhase != goPhase {
			t.Fatalf("#%d：库里判定 %s，Go 判定 %s", rows[i].Ticket.ID, rows[i].SQLPhase, goPhase)
		}
	}
	adminDetail, err := svc.Detail(ctx, admin, first, "")
	if err != nil {
		t.Fatal(err)
	}
	if adminDetail.Proposal == nil || adminDetail.Proposal.WantCount != 2 || adminDetail.Proposal.UnwantCount != 1 || adminDetail.Proposal.Phase != "done" {
		t.Fatalf("管理端详情应带提议票数，得到 %+v", adminDetail.Proposal)
	}
	if plainDetail, err := svc.Detail(ctx, admin, plain.ID, ""); err != nil || plainDetail.Proposal != nil {
		t.Fatalf("普通反馈的详情不带提议区块，得到 %+v / %v", plainDetail.Proposal, err)
	}

	// ── 注销账号：票随之删除，人数跟着变 ──
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, sessC.UserID); err != nil {
		t.Fatal(err)
	}
	if votes, err := pg.ProposalStats(ctx, first); err != nil || votes == nil || votes.Want != 2 || votes.Unwant != 0 {
		t.Fatalf("注销后 C 的票应删除，得到 %+v / %v", votes, err)
	}

	// ── 分类开关：不传保持原值；工单分类不能开 ──
	featureCategory, err := pg.GetTicketCategory(ctx, feature.ID)
	if err != nil {
		t.Fatal(err)
	}
	featureCategory.ProposalPatch = nil
	featureCategory.Proposal = false
	saved, err := svc.SaveCategory(ctx, admin, *featureCategory)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Proposal {
		t.Fatal("保存时不带 proposal 应保持公开")
	}
	on := true
	ticketCategory, err := svc.SaveCategory(ctx, admin, ticketdomain.Category{AppID: appID, Kind: "ticket", Key: "billing", Name: "账单", ProposalPatch: &on})
	if err != nil {
		t.Fatal(err)
	}
	if ticketCategory.Proposal {
		t.Fatal("工单分类不能开公开提议")
	}
}
