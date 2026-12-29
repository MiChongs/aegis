package service

import (
	"bytes"
	"strings"
	"testing"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 新功能提议评论的端到端集成测试：真实 Postgres，迁移跑两遍（含 000207）。
//
// 走一遍「同应用的用户发评论配图 → 别的应用看不到 → 提议人标为提议人 → 点赞后热度排序 → 官方评论置顶、以应用名署名 →
// 配图不能挪作他用、别人的图不能用 → 正文与图片的校验 → 只能删自己的 → 举报与管理端只看被举报的 →
// 评论数 → 已上线后只能看 → 管理端删除记时间线 → 发评论频率」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestFeedbackProposalCommentIntegration
func TestFeedbackProposalCommentIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID, otherAppID = int64(34000), int64(34001)
	for _, id := range []int64{appID, otherAppID} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'Voyage') ON CONFLICT DO NOTHING`, id); err != nil {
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
	sessA, sessB, sessC, sessD := session("pc-a", appID), session("pc-b", appID), session("pc-c", appID), session("pc-d", appID)
	sessOther := session("pc-x", otherAppID)
	if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (user_id, nickname) VALUES ($1, '提议人 A'), ($2, '用户 B')`, sessA.UserID, sessB.UserID); err != nil {
		t.Fatal(err)
	}
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ('pc-admin', 'x', '产品经理', TRUE) RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	admin := &admindomain.AccessContext{Session: admindomain.Session{AdminID: adminID, Account: "pc-admin", IsSuperAdmin: true}}

	categories, err := svc.FeedbackCategories(ctx, sessA)
	if err != nil {
		t.Fatal(err)
	}
	var feature FeedbackCategory
	for _, item := range categories {
		if item.Key == "feedback_feature" {
			feature = item
		}
	}
	created, err := svc.CreateFeedback(ctx, sessA, FeedbackCreateInput{CategoryID: feature.ID, Title: "评论", Content: "提议下面能评论"})
	if err != nil {
		t.Fatal(err)
	}
	proposalID := created.ID

	upload := func(sess *authdomain.Session) int64 {
		t.Helper()
		img, err := svc.UploadFeedbackAttachment(ctx, sess, TicketAttachmentInput{
			FileName: "shot.png", ContentLength: int64(len(tinyPNG())), Content: bytes.NewReader(tinyPNG()), Kind: "image",
		})
		if err != nil {
			t.Fatal(err)
		}
		return img.ID
	}
	comment := func(sess *authdomain.Session, content string, images ...int64) *ProposalCommentView {
		t.Helper()
		view, err := svc.CreateProposalComment(ctx, sess, proposalID, ProposalCommentInput{Content: content, ImageIDs: images})
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	list := func(sess *authdomain.Session, sort string) *ProposalCommentList {
		t.Helper()
		result, err := svc.ListProposalComments(ctx, sess, proposalID, sort, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	// ── 发评论：配图挂上、作者署名、提议人标为提议人 ──
	imageB := upload(sessB)
	fromB := comment(sessB, "  还想能按时间排序  ", imageB)
	if fromB.Content != "还想能按时间排序" || len(fromB.Images) != 1 || fromB.Author.Name != "用户 B" || fromB.Role != "" || !fromB.Mine {
		t.Fatalf("B 的评论应去掉首尾空白、带一张图、署名用户 B，得到 %+v", fromB)
	}
	fromA := comment(sessA, "补充：也要能看图")
	if fromA.Role != ticketdomain.CommentRoleAuthor {
		t.Fatalf("提议人自己的评论应标为 author，得到 %q", fromA.Role)
	}
	onlyImage := comment(sessC, "", upload(sessC))
	if onlyImage.Content != "" || len(onlyImage.Images) != 1 {
		t.Fatalf("只发图不写字应可以，得到 %+v", onlyImage)
	}

	// ── 别的应用看不到这条提议的评论 ──
	if _, err := svc.ListProposalComments(ctx, sessOther, proposalID, "", 1, 20); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("别的应用的用户应得到 40480，得到 %v", err)
	}
	if _, err := svc.CreateProposalComment(ctx, sessOther, proposalID, ProposalCommentInput{Content: "x"}); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("别的应用的用户不能评论，得到 %v", err)
	}

	// ── 点赞：热度排序赞多的在前，最新排序新的在前 ──
	liked, err := svc.LikeProposalComment(ctx, sessC, proposalID, fromB.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if liked.LikeCount != 1 || !liked.Liked || liked.Mine {
		t.Fatalf("C 点赞后应 1 个赞、已点，得到 %+v", liked)
	}
	if again, err := svc.LikeProposalComment(ctx, sessC, proposalID, fromB.ID, true); err != nil || again.LikeCount != 1 {
		t.Fatalf("重复点赞应幂等，得到 %+v / %v", again, err)
	}
	if hot := list(sessD, "hot").Items; len(hot) != 3 || hot[0].ID != fromB.ID || hot[0].Liked {
		t.Fatalf("热度排序应 B 的评论在前、D 没点过赞，得到 %+v", hot)
	}
	if latest := list(sessD, "latest").Items; latest[0].ID != onlyImage.ID || latest[2].ID != fromB.ID {
		t.Fatalf("最新排序应新的在前，得到 %+v", latest)
	}
	if undone, err := svc.LikeProposalComment(ctx, sessC, proposalID, fromB.ID, false); err != nil || undone.LikeCount != 0 || undone.Liked {
		t.Fatalf("取消点赞后应 0 个赞，得到 %+v / %v", undone, err)
	}
	if _, err := svc.LikeProposalComment(ctx, sessC, proposalID, fromB.ID, true); err != nil {
		t.Fatal(err)
	}

	quote := ProposalCommentInput{Content: "引用补充", QuoteID: &fromB.ID}
	if _, err := svc.CreateProposalComment(ctx, sessC, proposalID, quote); errCode(err) != 40316 {
		t.Fatalf("普通用户引用应被拒绝：%v", err)
	}
	byAuthor, err := svc.CreateProposalComment(ctx, sessA, proposalID, quote)
	if err != nil || byAuthor.Quote == nil || byAuthor.Quote.AuthorName != "用户 B" || byAuthor.Quote.Content != fromB.Content || byAuthor.Quote.ImageCount != 1 {
		t.Fatalf("提议人引用图文：%+v %v", byAuthor, err)
	}
	if err := svc.DeleteProposalComment(ctx, sessA, proposalID, byAuthor.ID); err != nil {
		t.Fatal(err)
	}
	// ── 官方评论：置顶、以应用名署名、不带头像 ──
	official, err := svc.CreateOfficialProposalComment(ctx, admin, proposalID, ProposalCommentInput{Content: "已排进下个版本", QuoteID: &fromB.ID})
	if err != nil {
		t.Fatal(err)
	}
	if official.Role != ticketdomain.CommentRoleOfficial || official.AuthorName != "产品经理" || official.Quote == nil || official.Quote.ID != fromB.ID {
		t.Fatalf("管理端应看到官方评论与发评论的处理人，得到 %+v", official)
	}
	for _, sort := range []string{"hot", "latest"} {
		items := list(sessB, sort).Items
		if items[0].ID != official.ID || items[0].Role != ticketdomain.CommentRoleOfficial || items[0].Author.Name != "Voyage" || items[0].Mine {
			t.Fatalf("%s 排序下官方评论应在最前、署名应用名，得到 %+v", sort, items[0])
		}
	}

	// ── 配图：用过的不能再用，别人的不能用 ──
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: "再用一次", ImageIDs: []int64{imageB}}); errCode(err) != errCodeTicketAttachmentUnavailable {
		t.Fatalf("已挂到评论上的图不能再用，得到 %v", err)
	}
	if _, err := svc.CreateFeedback(ctx, sessB, FeedbackCreateInput{CategoryID: feature.ID, Title: "挪用", Content: "挪用评论配图", ImageIDs: []int64{imageB}}); errCode(err) != errCodeTicketAttachmentUnavailable {
		t.Fatalf("评论配图不能挪进反馈，得到 %v", err)
	}
	foreign := upload(sessD)
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: "用别人的图", ImageIDs: []int64{foreign}}); errCode(err) != errCodeTicketAttachmentUnavailable {
		t.Fatalf("不能用别人上传的图，得到 %v", err)
	}

	// ── 正文与图片校验 ──
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: "   "}); errCode(err) != 40000 {
		t.Fatalf("空评论应得到 40000，得到 %v", err)
	}
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: strings.Repeat("字", 1001)}); errCode(err) != 40000 {
		t.Fatalf("超过 1000 字应得到 40000，得到 %v", err)
	}
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: "五张图", ImageIDs: []int64{1, 2, 3, 4, 5}}); errCode(err) != errCodeTicketAttachmentLimit {
		t.Fatalf("超过 4 张图应得到 42270，得到 %v", err)
	}

	// ── 只能删自己的 ──
	if err := svc.DeleteProposalComment(ctx, sessC, proposalID, fromB.ID); errCode(err) != errCodeProposalCommentNotMine {
		t.Fatalf("不能删别人的评论，得到 %v", err)
	}
	if err := svc.DeleteProposalComment(ctx, sessC, proposalID, onlyImage.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProposalComment(ctx, sessC, proposalID, onlyImage.ID); errCode(err) != errCodeProposalCommentNotFound {
		t.Fatalf("删过的评论应不存在，得到 %v", err)
	}

	// ── 举报：不能举报自己的；管理端只看被举报的 ──
	if err := svc.ReportProposalComment(ctx, sessA, proposalID, fromA.ID, ""); errCode(err) != 40000 {
		t.Fatalf("不能举报自己的评论，得到 %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := svc.ReportProposalComment(ctx, sessC, proposalID, fromA.ID, "无关内容"); err != nil {
			t.Fatal(err)
		}
	}
	reported, err := svc.ListAdminProposalComments(ctx, admin, proposalID, "", true, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if reported.Total != 1 || reported.Items[0].ID != fromA.ID || reported.Items[0].ReportCount != 1 || reported.Items[0].Role != ticketdomain.CommentRoleAuthor || !reported.CanComment {
		t.Fatalf("管理端只看被举报的应只有 A 的评论、举报 1 次，得到 %+v", reported)
	}

	// ── 评论数：用户端提议与管理端详情 ──
	detail, err := svc.ProposalDetail(ctx, sessD, proposalID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.CommentCount != 3 {
		t.Fatalf("应有 3 条评论（B、A、官方），得到 %d", detail.CommentCount)
	}
	if listed, err := svc.ListProposals(ctx, sessD, "", "", 1, 20); err != nil || listed.Items[0].CommentCount != 3 {
		t.Fatalf("列表里的评论数应为 3，得到 %+v / %v", listed, err)
	}
	adminList, err := svc.ListAdminProposals(ctx, admin, ticketdomain.ProposalAdminQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if adminList.Items[0].Proposal == nil || adminList.Items[0].Proposal.CommentCount != 3 {
		t.Fatalf("管理端列表的评论数应为 3，得到 %+v", adminList.Items[0].Proposal)
	}

	other, err := svc.CreateFeedback(ctx, sessA, FeedbackCreateInput{CategoryID: feature.ID, Title: "另一个提议", Content: "引用范围"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProposalComment(ctx, sessA, other.ID, quote); errCode(err) != 40482 {
		t.Fatalf("跨提议引用：%v", err)
	}

	// ── 已上线后只能看 ──
	if err := svc.SetProposalPhase(ctx, admin, proposalID, ticketdomain.ProposalPhaseCommand{Phase: ticketdomain.ProposalDone, Note: "已上线"}); err != nil {
		t.Fatal(err)
	}
	if after := list(sessB, ""); after.CanComment || after.Total != 3 {
		t.Fatalf("已上线后应能看、不能评论，得到 %+v", after)
	}
	if _, err := svc.CreateProposalComment(ctx, sessB, proposalID, ProposalCommentInput{Content: "晚了"}); errCode(err) != errCodeProposalCommentClosed {
		t.Fatalf("已上线后发评论应得到 40987，得到 %v", err)
	}
	if _, err := svc.LikeProposalComment(ctx, sessD, proposalID, fromB.ID, true); errCode(err) != errCodeProposalCommentClosed {
		t.Fatalf("已上线后点赞应得到 40987，得到 %v", err)
	}
	if _, err := svc.CreateOfficialProposalComment(ctx, admin, proposalID, ProposalCommentInput{Content: "晚了"}); errCode(err) != errCodeProposalCommentClosed {
		t.Fatalf("已上线后官方评论也应得到 40987，得到 %v", err)
	}
	if err := svc.DeleteProposalComment(ctx, sessB, proposalID, fromB.ID); err != nil {
		t.Fatalf("自己的评论在已上线后仍能删，得到 %v", err)
	}

	if got := list(sessA, "hot").Items[0]; got.ID != official.ID || got.Quote != nil {
		t.Fatalf("原评论删除后仅保留官方回复：%+v", got)
	}
	// ── 管理端删除：时间线留一条 ──
	if err := svc.DeleteAdminProposalComment(ctx, admin, proposalID, fromA.ID); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM ticket_events WHERE ticket_id = $1 AND event IN ('proposal_comment', 'proposal_comment_deleted')`, proposalID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 2 {
		t.Fatalf("时间线应有官方评论与删除各一条，得到 %d", events)
	}
	if err := svc.DeleteAdminProposalComment(ctx, admin, proposalID, fromA.ID); errCode(err) != errCodeProposalCommentNotFound {
		t.Fatalf("删过的评论应不存在，得到 %v", err)
	}

	// ── 发评论频率：每小时 20 条 ──
	second, err := svc.CreateFeedback(ctx, sessD, FeedbackCreateInput{CategoryID: feature.ID, Title: "频率", Content: "测发评论频率"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < ticketdomain.ProposalCommentHourlyMax; i++ {
		if _, err := svc.CreateProposalComment(ctx, sessC, second.ID, ProposalCommentInput{Content: "第几条"}); err != nil {
			t.Fatalf("第 %d 条应能发：%v", i+1, err)
		}
	}
	if _, err := svc.CreateProposalComment(ctx, sessC, second.ID, ProposalCommentInput{Content: "超了"}); errCode(err) != errCodeProposalCommentRate {
		t.Fatalf("每小时第 21 条应得到 42965，得到 %v", err)
	}
}
