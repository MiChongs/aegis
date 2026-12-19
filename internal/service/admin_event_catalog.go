package service

// 管理端事件目录（docs/mcp-events.md）。事件由迁移 000210 的触发器写入（order.unfulfilled 由后台循环补记），
// 名字、处理权限点与工作台「待处理」的队列一一对应；payloadSchema 描述 data 的字段，与触发器里 jsonb_build_object 的键一致。

type eventField struct {
	name        string
	typ         any
	description string
}

func field(name string, typ any, description string) eventField {
	return eventField{name: name, typ: typ, description: description}
}

var (
	typeInteger         = "integer"
	typeString          = "string"
	typeNullableInteger = []string{"integer", "null"}
	typeNullableString  = []string{"string", "null"}
)

func payloadSchema(fields ...eventField) map[string]any {
	properties := map[string]any{}
	required := make([]string, 0, len(fields))
	for _, f := range fields {
		properties[f.name] = map[string]any{"type": f.typ, "description": f.description}
		required = append(required, f.name)
	}
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func eventType(name, title, description, permission, scope string, fields ...eventField) AdminEventType {
	public := scope
	if scope == adminEventScopeTicket {
		public = AdminEventScopeApp
	}
	return AdminEventType{
		Name: name, Title: title, Description: description, Permission: permission,
		Scope: public, PayloadSchema: payloadSchema(fields...), scope: scope,
	}
}

func adminEventTypes() []AdminEventType {
	appid := field("appid", typeInteger, "应用 ID")
	userID := field("userId", typeNullableInteger, "用户 ID")
	account := field("account", typeNullableString, "用户账号")
	ticketFields := []eventField{
		field("ticketId", typeInteger, "工单 ID"),
		field("ticketNo", typeString, "工单号"),
		field("appid", typeInteger, "应用 ID（0 为平台内部工单）"),
		field("title", typeString, "标题"),
		field("priority", typeString, "优先级：low / normal / high / urgent"),
		field("source", typeString, "来源：console / app / api / email / bot / import"),
		field("requesterType", typeString, "提单人类型：user / admin"),
		field("requesterName", typeString, "提单人名称"),
		field("groupId", typeNullableInteger, "处理组 ID"),
		field("assigneeAdminId", typeNullableInteger, "受理人管理员 ID"),
	}
	return []AdminEventType{
		eventType("ticket.created", "新工单", "用户或管理员提交了新工单。按工单可见范围放行：有权限的应用、所在处理组、本人受理或提交的。",
			PermTicketRead, adminEventScopeTicket, ticketFields...),
		eventType("feedback.created", "新反馈", "用户提交了新的意见反馈（不含功能提议）。放行范围与工单相同。",
			PermTicketRead, adminEventScopeTicket, ticketFields...),
		eventType("number_application.created", "靓号申请", "用户提交了靓号申请，等待发放或驳回。", "app:number:grant", AdminEventScopeApp,
			field("applicationId", typeInteger, "申请 ID"), appid, userID, account,
			field("number", typeString, "申请的号码"),
			field("fromNumber", typeString, "提交时的号码"),
			field("reason", typeString, "申请理由"),
			field("expiresAt", typeString, "申请过期时间")),
		eventType("order.unfulfilled", "订单未履约", "订单付款超过 30 分钟仍未发货（自动补发没有成功），需要人工确认。", "payment:write", AdminEventScopeApp,
			field("orderId", typeInteger, "订单 ID"), field("orderNo", typeString, "订单号"), appid, userID,
			field("subject", typeString, "订单标题"),
			field("amount", typeString, "订单金额"),
			field("paymentMethod", typeString, "支付方式"),
			field("paidAt", typeString, "付款时间")),
		eventType("order.review", "订单待人工处理", "订单被标记为待人工处理（如实付金额与订单金额不符）。", "payment:write", AdminEventScopeApp,
			field("orderId", typeInteger, "订单 ID"), field("orderNo", typeString, "订单号"), appid, userID,
			field("subject", typeString, "订单标题"),
			field("amount", typeString, "订单金额"),
			field("paidAmount", typeNullableString, "实付金额"),
			field("paymentMethod", typeString, "支付方式"),
			field("reviewReason", typeString, "需要人工处理的原因")),
		eventType("refund.failed", "退款失败", "一笔退款失败，额度已释放，需要重新发起或线下处理。", "payment:write", AdminEventScopeApp,
			field("refundId", typeInteger, "退款单 ID"), field("refundNo", typeString, "退款单号"), field("orderNo", typeString, "订单号"),
			appid, userID,
			field("amount", typeString, "退款金额"),
			field("paymentMethod", typeString, "支付方式"),
			field("errorMessage", typeString, "失败原因")),
		eventType("store.redemption_pending", "兑换待发放", "积分商城有一笔兑换等待人工发放。", "app:points_store:fulfill", AdminEventScopeApp,
			field("redemptionId", typeInteger, "兑换记录 ID"), field("redemptionNo", typeString, "兑换单号"), appid,
			field("userId", typeInteger, "用户 ID"), account,
			field("itemTitle", typeString, "商品名称"),
			field("cost", typeInteger, "消耗积分")),
		eventType("store.gift_review", "赠送待审核", "积分商城的一笔赠送被风控拦下，等待审核。", "app:points_store:gift_review", AdminEventScopeApp,
			field("giftId", typeInteger, "赠送记录 ID"), field("giftNo", typeString, "赠送单号"), appid,
			field("senderId", typeNullableInteger, "赠送人 ID"),
			field("senderAccount", typeNullableString, "赠送人账号"),
			field("recipientId", typeNullableInteger, "接收人 ID"),
			field("recipientAccount", typeNullableString, "接收人账号"),
			field("itemTitle", typeString, "商品名称"),
			field("cost", typeInteger, "消耗积分"),
			field("riskAction", typeString, "风控结论：allow / review / reject")),
		eventType("lottery.fulfill_pending", "奖品待发放", "抽奖抽中了需要人工发放的奖品。", "app:lottery:fulfill", AdminEventScopeApp,
			field("drawId", typeInteger, "抽奖记录 ID"), field("drawNo", typeString, "抽奖单号"), appid,
			field("activityId", typeInteger, "活动 ID"),
			field("activityName", typeNullableString, "活动名称"),
			field("userId", typeInteger, "用户 ID"), account,
			field("prizeName", typeNullableString, "奖品名称")),
		eventType("item_grant.attention", "物品发放待处理", "物品发放进入待人工处理或发放失败。", "app:item_grant:fulfill", AdminEventScopeApp,
			field("recordId", typeInteger, "发放记录 ID"), field("recordNo", typeString, "发放单号"), appid,
			field("ruleId", typeInteger, "发放规则 ID"),
			field("ruleName", typeNullableString, "发放规则名称"),
			field("userId", typeInteger, "用户 ID"), account,
			field("status", typeString, "pending 待人工处理 / failed 发放失败")),
		eventType("promo.submitted", "推广待审核", "用户提交了推广活动的作品链接，等待审核。", "app:promo:review", AdminEventScopeApp,
			field("submissionId", typeInteger, "提交记录 ID"), appid,
			field("campaignId", typeInteger, "活动 ID"),
			field("campaignTitle", typeNullableString, "活动标题"),
			field("userId", typeInteger, "用户 ID"), account,
			field("platform", typeString, "发布平台"),
			field("url", typeString, "作品链接")),
		eventType("level_reward.failed", "等级奖励发放失败", "用户升级奖励发放失败，需要补发。", "app:level:reward", AdminEventScopeApp,
			field("rewardId", typeInteger, "奖励记录 ID"), appid,
			field("userId", typeInteger, "用户 ID"), account,
			field("level", typeInteger, "等级"),
			field("rewardKey", typeString, "奖励标识")),
		eventType("ban_appeal.created", "封禁申诉", "被封禁的用户提交了申诉。", "app:user:appeal:review", AdminEventScopeApp,
			field("appealId", typeInteger, "申诉 ID"), appid,
			field("userId", typeInteger, "用户 ID"), account,
			field("content", typeString, "申诉内容（前 500 字）")),
		eventType("account_deletion.review", "注销待审核", "账号注销申请进入人工审核。", "app:user:deletion:review", AdminEventScopeApp,
			field("requestId", typeInteger, "注销申请 ID"), appid,
			field("userId", typeInteger, "用户 ID"),
			field("account", typeString, "账号"),
			field("reasonCode", typeString, "注销原因代码"),
			field("reasonText", typeNullableString, "注销原因说明")),
		eventType("crash.issue_opened", "新崩溃问题", "出现新的崩溃问题：同一应用、类型、标题此前没有未处理的报告。", "app:crash:resolve", AdminEventScopeApp,
			field("reportId", typeInteger, "首份报告 ID"), appid,
			field("kind", typeString, "崩溃类型"),
			field("title", typeString, "问题标题"),
			field("occurredAt", typeString, "发生时间")),
		eventType("governance.appeal_created", "治理申诉", "应用方对平台治理处理提交了申诉。", "platform:appeal:review", AdminEventScopePlatform,
			field("appealId", typeInteger, "申诉 ID"), appid,
			field("content", typeString, "申诉内容（前 500 字）"),
			field("submittedBy", typeString, "提交人")),
		eventType("governance.notice_submitted", "整改材料已提交", "应用方针对整改通知提交了材料，等待平台审核。", "platform:app:govern", AdminEventScopePlatform,
			field("noticeId", typeInteger, "整改通知 ID"), appid,
			field("title", typeString, "通知标题"),
			field("deadlineAt", typeString, "截止时间")),
		eventType("governance.notice_received", "收到整改通知", "平台向应用发出整改通知，等待应用方提交材料。", "app:governance:appeal", AdminEventScopeApp,
			field("noticeId", typeInteger, "整改通知 ID"), appid,
			field("title", typeString, "通知标题"),
			field("deadlineAt", typeString, "截止时间")),
		eventType("role_application.created", "角色申请", "用户提交了角色申请。", "role_application:review", AdminEventScopeApp,
			field("applicationId", typeInteger, "申请 ID"), appid,
			field("userId", typeInteger, "用户 ID"), account,
			field("requestedRole", typeString, "申请的角色")),
		eventType("site.audit_pending", "站点待审核", "用户提交或修改了站点，等待审核。", "site:audit", AdminEventScopeApp,
			field("siteId", typeInteger, "站点 ID"), appid,
			field("userId", typeInteger, "用户 ID"), account,
			field("name", typeString, "站点名称"),
			field("url", typeString, "站点地址")),
		eventType("org.invitation_received", "部门邀请", "有人邀请你加入部门（只发给被邀请人）。", "", AdminEventScopeSelf,
			field("invitationId", typeInteger, "邀请 ID"),
			field("departmentId", typeInteger, "部门 ID"),
			field("departmentName", typeString, "部门名称"),
			field("inviterId", typeInteger, "邀请人管理员 ID"),
			field("inviterName", typeString, "邀请人名称"),
			field("expiresAt", typeString, "邀请过期时间")),
	}
}
