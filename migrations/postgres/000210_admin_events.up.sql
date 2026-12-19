-- 管理端事件出口（docs/mcp-events.md）：业务写入与事件记录在同一事务里提交，MCP 服务端按游标取事件。
--
-- 游标是 (tx_id, id)：tx_id 为写入事务的事务号。读取只看 tx_id 小于当前快照 xmin 的行，
-- 比它小的事务都已结束，之后不会再出现排在游标前面的事件，按游标续读不漏事件。
--
-- 事件由各来源表上的延迟约束触发器写入：触发器在提交前执行，读的是事务结束时的行，
-- 同一事务里先插入再改掉的行不产生事件；同一事务内同一事件只记一次（dedupe_key）。

CREATE TABLE IF NOT EXISTS admin_events (
    id          BIGSERIAL PRIMARY KEY,
    tx_id       XID8 NOT NULL DEFAULT pg_current_xact_id(),
    name        VARCHAR(64) NOT NULL,
    -- 所属应用；发给个人的事件（组织邀请）为空
    appid       BIGINT NULL,
    -- 工单处理组（工单与反馈事件按处理组放行）
    group_id    BIGINT NULL,
    -- 与事件直接相关的管理员（受理人、提单人、被邀请人），按本人放行
    admin_ids   BIGINT[] NOT NULL DEFAULT '{}',
    dedupe_key  VARCHAR(160) NOT NULL,
    data        JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_admin_events_dedupe ON admin_events (tx_id, name, dedupe_key);
CREATE INDEX IF NOT EXISTS idx_admin_events_cursor ON admin_events (tx_id, id);
CREATE INDEX IF NOT EXISTS idx_admin_events_name_cursor ON admin_events (name, tx_id, id);
CREATE INDEX IF NOT EXISTS idx_admin_events_name_key ON admin_events (name, dedupe_key);
CREATE INDEX IF NOT EXISTS idx_admin_events_occurred ON admin_events (occurred_at);

-- 已清理到的位置：游标落在它之前的读取要标记 truncated
CREATE TABLE IF NOT EXISTS admin_event_retention (
    id            SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    tx_id         XID8 NOT NULL,
    event_id      BIGINT NOT NULL,
    pruned_before TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE OR REPLACE FUNCTION admin_event_emit(p_name TEXT, p_appid BIGINT, p_dedupe TEXT, p_data JSONB,
                                            p_group_id BIGINT DEFAULT NULL, p_admin_ids BIGINT[] DEFAULT '{}')
RETURNS VOID AS $$
DECLARE
    inserted BIGINT;
BEGIN
    INSERT INTO admin_events (name, appid, group_id, admin_ids, dedupe_key, data)
    VALUES (p_name, p_appid, p_group_id, COALESCE(p_admin_ids, '{}'), p_dedupe, COALESCE(p_data, '{}'::jsonb))
    ON CONFLICT (tx_id, name, dedupe_key) DO NOTHING
    RETURNING id INTO inserted;
    IF inserted IS NOT NULL THEN
        PERFORM pg_notify('admin_events', p_name);
    END IF;
END;
$$ LANGUAGE plpgsql;

-- ── 工单与反馈：新建（反馈不含提议） ─────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_tickets() RETURNS trigger AS $$
DECLARE
    t RECORD;
BEGIN
    SELECT id, ticket_no, appid, kind, title, priority, source, group_id, assignee_admin_id,
           requester_type, requester_admin_id, requester_name, created_by_admin_id
      INTO t FROM tickets WHERE id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF t.kind = 'feedback' AND EXISTS (SELECT 1 FROM feedback_proposals p WHERE p.ticket_id = t.id) THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit(
        CASE WHEN t.kind = 'feedback' THEN 'feedback.created' ELSE 'ticket.created' END,
        t.appid, t.id::text,
        jsonb_build_object('ticketId', t.id, 'ticketNo', t.ticket_no, 'appid', t.appid, 'title', t.title,
                           'priority', t.priority, 'source', t.source, 'requesterType', t.requester_type,
                           'requesterName', t.requester_name, 'groupId', t.group_id,
                           'assigneeAdminId', t.assignee_admin_id),
        t.group_id,
        array_remove(ARRAY[t.assignee_admin_id, t.requester_admin_id, t.created_by_admin_id], NULL));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_tickets ON tickets;
CREATE CONSTRAINT TRIGGER trg_admin_events_tickets
    AFTER INSERT ON tickets
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION admin_events_tickets();

-- ── 靓号申请：新提交 ─────────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_number_applications() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT a.id, a.appid, a.user_id, a.number, a.from_number, a.reason, a.expires_at, u.account
      INTO r FROM user_number_applications a LEFT JOIN users u ON u.id = a.user_id
     WHERE a.id = NEW.id AND a.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('number_application.created', r.appid, r.id::text,
        jsonb_build_object('applicationId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'number', r.number, 'fromNumber', r.from_number, 'reason', r.reason,
                           'expiresAt', r.expires_at));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_number_applications ON user_number_applications;
CREATE CONSTRAINT TRIGGER trg_admin_events_number_applications
    AFTER INSERT ON user_number_applications
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_number_applications();

-- ── 订单：标记为待人工处理 ───────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_payment_orders() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.review_reason IS NOT NULL THEN
        RETURN NULL;
    END IF;
    SELECT id, appid, user_id, order_no, subject, amount, paid_amount, payment_method, review_reason
      INTO r FROM payment_orders
     WHERE id = NEW.id AND review_reason IS NOT NULL AND status <> 'paid';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('order.review', r.appid, r.order_no,
        jsonb_build_object('orderId', r.id, 'orderNo', r.order_no, 'appid', r.appid, 'userId', r.user_id,
                           'subject', r.subject, 'amount', r.amount::text, 'paidAmount', r.paid_amount::text,
                           'paymentMethod', r.payment_method, 'reviewReason', r.review_reason));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_payment_orders ON payment_orders;
CREATE CONSTRAINT TRIGGER trg_admin_events_payment_orders
    AFTER INSERT OR UPDATE OF review_reason ON payment_orders
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.review_reason IS NOT NULL)
    EXECUTE FUNCTION admin_events_payment_orders();

-- ── 退款：失败 ───────────────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_payment_refunds() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'failed' THEN
        RETURN NULL;
    END IF;
    SELECT id, appid, user_id, order_no, refund_no, amount, payment_method, error_message
      INTO r FROM payment_refunds WHERE id = NEW.id AND status = 'failed';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('refund.failed', r.appid, r.refund_no,
        jsonb_build_object('refundId', r.id, 'refundNo', r.refund_no, 'orderNo', r.order_no, 'appid', r.appid,
                           'userId', r.user_id, 'amount', r.amount::text, 'paymentMethod', r.payment_method,
                           'errorMessage', COALESCE(r.error_message, '')));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_payment_refunds ON payment_refunds;
CREATE CONSTRAINT TRIGGER trg_admin_events_payment_refunds
    AFTER INSERT OR UPDATE OF status ON payment_refunds
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'failed')
    EXECUTE FUNCTION admin_events_payment_refunds();

-- ── 积分商城：兑换待人工发放 ─────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_store_redemptions() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'pending' THEN
        RETURN NULL;
    END IF;
    SELECT d.id, d.appid, d.user_id, d.redemption_no, d.item_title, d.cost, u.account
      INTO r FROM points_store_redemptions d LEFT JOIN users u ON u.id = d.user_id
     WHERE d.id = NEW.id AND d.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('store.redemption_pending', r.appid, r.id::text,
        jsonb_build_object('redemptionId', r.id, 'redemptionNo', r.redemption_no, 'appid', r.appid,
                           'userId', r.user_id, 'account', r.account, 'itemTitle', r.item_title, 'cost', r.cost));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_store_redemptions ON points_store_redemptions;
CREATE CONSTRAINT TRIGGER trg_admin_events_store_redemptions
    AFTER INSERT OR UPDATE OF status ON points_store_redemptions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_store_redemptions();

-- ── 积分商城：赠送进入审核 ───────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_store_gifts() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'reviewing' THEN
        RETURN NULL;
    END IF;
    SELECT g.id, g.appid, g.gift_no, g.sender_id, g.recipient_id, g.item_title, g.cost, g.risk_action,
           s.account AS sender_account, t.account AS recipient_account
      INTO r FROM points_store_gifts g
      LEFT JOIN users s ON s.id = g.sender_id
      LEFT JOIN users t ON t.id = g.recipient_id
     WHERE g.id = NEW.id AND g.status = 'reviewing';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('store.gift_review', r.appid, r.id::text,
        jsonb_build_object('giftId', r.id, 'giftNo', r.gift_no, 'appid', r.appid, 'senderId', r.sender_id,
                           'senderAccount', r.sender_account, 'recipientId', r.recipient_id,
                           'recipientAccount', r.recipient_account, 'itemTitle', r.item_title, 'cost', r.cost,
                           'riskAction', r.risk_action));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_store_gifts ON points_store_gifts;
CREATE CONSTRAINT TRIGGER trg_admin_events_store_gifts
    AFTER INSERT OR UPDATE OF status ON points_store_gifts
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'reviewing')
    EXECUTE FUNCTION admin_events_store_gifts();

-- ── 抽奖：奖品待人工发放 ─────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_lottery_draws() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'pending' THEN
        RETURN NULL;
    END IF;
    SELECT d.id, d.appid, d.draw_no, d.activity_id, d.user_id, d.prize_name, a.name AS activity_name, u.account
      INTO r FROM lottery_draws d
      LEFT JOIN lottery_activities a ON a.id = d.activity_id
      LEFT JOIN users u ON u.id = d.user_id
     WHERE d.id = NEW.id AND d.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('lottery.fulfill_pending', r.appid, r.id::text,
        jsonb_build_object('drawId', r.id, 'drawNo', r.draw_no, 'appid', r.appid, 'activityId', r.activity_id,
                           'activityName', r.activity_name, 'userId', r.user_id, 'account', r.account,
                           'prizeName', r.prize_name));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_lottery_draws ON lottery_draws;
CREATE CONSTRAINT TRIGGER trg_admin_events_lottery_draws
    AFTER INSERT OR UPDATE OF status ON lottery_draws
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_lottery_draws();

-- ── 物品发放：待人工处理或发放失败 ───────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_item_grant_records() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT d.id, d.appid, d.record_no, d.rule_id, d.user_id, d.status, g.name AS rule_name, u.account
      INTO r FROM item_grant_records d
      LEFT JOIN item_grant_rules g ON g.id = d.rule_id
      LEFT JOIN users u ON u.id = d.user_id
     WHERE d.id = NEW.id AND d.status IN ('pending', 'failed');
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.status = r.status THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('item_grant.attention', r.appid, r.id::text || ':' || r.status,
        jsonb_build_object('recordId', r.id, 'recordNo', r.record_no, 'appid', r.appid, 'ruleId', r.rule_id,
                           'ruleName', r.rule_name, 'userId', r.user_id, 'account', r.account, 'status', r.status));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_item_grant_records ON item_grant_records;
CREATE CONSTRAINT TRIGGER trg_admin_events_item_grant_records
    AFTER INSERT OR UPDATE OF status ON item_grant_records
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status IN ('pending', 'failed'))
    EXECUTE FUNCTION admin_events_item_grant_records();

-- ── 推广活动：新提交 ─────────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_promo_submissions() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'pending' THEN
        RETURN NULL;
    END IF;
    SELECT s.id, s.appid, s.campaign_id, s.user_id, s.platform, s.url, c.title AS campaign_title, u.account
      INTO r FROM promo_submissions s
      LEFT JOIN promo_campaigns c ON c.id = s.campaign_id
      LEFT JOIN users u ON u.id = s.user_id
     WHERE s.id = NEW.id AND s.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('promo.submitted', r.appid, r.id::text,
        jsonb_build_object('submissionId', r.id, 'appid', r.appid, 'campaignId', r.campaign_id,
                           'campaignTitle', r.campaign_title, 'userId', r.user_id, 'account', r.account,
                           'platform', r.platform, 'url', r.url));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_promo_submissions ON promo_submissions;
CREATE CONSTRAINT TRIGGER trg_admin_events_promo_submissions
    AFTER INSERT OR UPDATE OF status ON promo_submissions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_promo_submissions();

-- ── 等级奖励：发放失败 ───────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_level_rewards() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'failed' THEN
        RETURN NULL;
    END IF;
    SELECT w.id, w.appid, w.user_id, w.level, w.reward_key, u.account
      INTO r FROM user_level_rewards w LEFT JOIN users u ON u.id = w.user_id
     WHERE w.id = NEW.id AND w.status = 'failed';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('level_reward.failed', r.appid, r.id::text,
        jsonb_build_object('rewardId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'level', r.level, 'rewardKey', r.reward_key));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_level_rewards ON user_level_rewards;
CREATE CONSTRAINT TRIGGER trg_admin_events_level_rewards
    AFTER INSERT OR UPDATE OF status ON user_level_rewards
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'failed')
    EXECUTE FUNCTION admin_events_level_rewards();

-- ── 封禁申诉：新提交 ─────────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_ban_appeals() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT ap.id, ap.appid, ap.user_id, ap.content, u.account
      INTO r FROM ban_appeals ap LEFT JOIN users u ON u.id = ap.user_id
     WHERE ap.id = NEW.id AND ap.status IN ('pending', 'reviewing');
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('ban_appeal.created', r.appid, r.id::text,
        jsonb_build_object('appealId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'content', LEFT(r.content, 500)));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_ban_appeals ON ban_appeals;
CREATE CONSTRAINT TRIGGER trg_admin_events_ban_appeals
    AFTER INSERT ON ban_appeals
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status IN ('pending', 'reviewing'))
    EXECUTE FUNCTION admin_events_ban_appeals();

-- ── 账号注销：进入人工审核 ───────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_account_deletions() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = 'reviewing' THEN
        RETURN NULL;
    END IF;
    SELECT d.id, d.appid, d.user_id, d.account, d.reason_code, d.reason_text
      INTO r FROM account_deletion_requests d WHERE d.id = NEW.id AND d.status = 'reviewing';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('account_deletion.review', r.appid, r.id::text,
        jsonb_build_object('requestId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'reasonCode', r.reason_code, 'reasonText', r.reason_text));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_account_deletions ON account_deletion_requests;
CREATE CONSTRAINT TRIGGER trg_admin_events_account_deletions
    AFTER INSERT OR UPDATE OF status ON account_deletion_requests
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'reviewing')
    EXECUTE FUNCTION admin_events_account_deletions();

-- ── 崩溃：出现新问题（同一应用、类型、标题此前没有未处理的报告） ─────

CREATE OR REPLACE FUNCTION admin_events_crash_reports() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT c.id, c.appid, c.kind, c.title, c.occurred_at
      INTO r FROM app_crash_reports c WHERE c.id = NEW.id AND c.resolved_at IS NULL;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF EXISTS (SELECT 1 FROM app_crash_reports o
                WHERE o.appid = r.appid AND o.kind = r.kind AND o.title = r.title
                  AND o.resolved_at IS NULL AND o.id < r.id) THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('crash.issue_opened', r.appid, r.appid::text || ':' || r.kind || ':' || md5(r.title),
        jsonb_build_object('reportId', r.id, 'appid', r.appid, 'kind', r.kind, 'title', r.title,
                           'occurredAt', r.occurred_at));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_crash_reports ON app_crash_reports;
CREATE CONSTRAINT TRIGGER trg_admin_events_crash_reports
    AFTER INSERT ON app_crash_reports
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.resolved_at IS NULL)
    EXECUTE FUNCTION admin_events_crash_reports();

-- ── 平台治理：应用方提交申诉 ─────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_governance_appeals() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT ga.id, ga.appid, ga.content, ga.submitted_by_name
      INTO r FROM app_governance_appeals ga WHERE ga.id = NEW.id AND ga.status IN ('pending', 'reviewing');
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('governance.appeal_created', r.appid, r.id::text,
        jsonb_build_object('appealId', r.id, 'appid', r.appid, 'content', LEFT(r.content, 500),
                           'submittedBy', r.submitted_by_name));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_governance_appeals ON app_governance_appeals;
CREATE CONSTRAINT TRIGGER trg_admin_events_governance_appeals
    AFTER INSERT ON app_governance_appeals
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status IN ('pending', 'reviewing'))
    EXECUTE FUNCTION admin_events_governance_appeals();

-- ── 平台治理：整改通知（发给应用方 / 应用方提交材料） ─────────────────

CREATE OR REPLACE FUNCTION admin_events_governance_notices() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT n.id, n.appid, n.title, n.status, n.deadline_at
      INTO r FROM app_governance_notices n WHERE n.id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' AND r.status = 'open' THEN
        PERFORM admin_event_emit('governance.notice_received', r.appid, r.id::text,
            jsonb_build_object('noticeId', r.id, 'appid', r.appid, 'title', r.title, 'deadlineAt', r.deadline_at));
    ELSIF r.status = 'submitted' AND (TG_OP = 'INSERT' OR OLD.status IS DISTINCT FROM 'submitted') THEN
        PERFORM admin_event_emit('governance.notice_submitted', r.appid, r.id::text,
            jsonb_build_object('noticeId', r.id, 'appid', r.appid, 'title', r.title, 'deadlineAt', r.deadline_at));
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_governance_notices ON app_governance_notices;
CREATE CONSTRAINT TRIGGER trg_admin_events_governance_notices
    AFTER INSERT OR UPDATE OF status ON app_governance_notices
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status IN ('open', 'submitted'))
    EXECUTE FUNCTION admin_events_governance_notices();

-- ── 角色申请：新提交 ─────────────────────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_role_applications() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT ra.id, ra.appid, ra.user_id, ra.requested_role, u.account
      INTO r FROM role_applications ra LEFT JOIN users u ON u.id = ra.user_id
     WHERE ra.id = NEW.id AND ra.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('role_application.created', r.appid, r.id::text,
        jsonb_build_object('applicationId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'requestedRole', r.requested_role));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_role_applications ON role_applications;
CREATE CONSTRAINT TRIGGER trg_admin_events_role_applications
    AFTER INSERT ON role_applications
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_role_applications();

-- ── 站点：等待审核（新提交或修改后） ─────────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_sites() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.audit_status = 'pending' THEN
        RETURN NULL;
    END IF;
    SELECT st.id, st.appid, st.user_id, st.name, st.url, u.account
      INTO r FROM sites st LEFT JOIN users u ON u.id = st.user_id
     WHERE st.id = NEW.id AND st.audit_status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('site.audit_pending', r.appid, r.id::text,
        jsonb_build_object('siteId', r.id, 'appid', r.appid, 'userId', r.user_id, 'account', r.account,
                           'name', r.name, 'url', r.url));
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_sites ON sites;
CREATE CONSTRAINT TRIGGER trg_admin_events_sites
    AFTER INSERT OR UPDATE OF audit_status ON sites
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.audit_status = 'pending')
    EXECUTE FUNCTION admin_events_sites();

-- ── 组织：收到部门邀请（只发给被邀请人） ─────────────────────────────

CREATE OR REPLACE FUNCTION admin_events_department_invitations() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT i.id, i.department_id, i.inviter_id, i.invitee_id, i.expires_at, d.name AS department_name,
           COALESCE(NULLIF(a.display_name, ''), a.account, '') AS inviter_name
      INTO r FROM department_invitations i
      JOIN departments d ON d.id = i.department_id
      LEFT JOIN admin_accounts a ON a.id = i.inviter_id
     WHERE i.id = NEW.id AND i.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('org.invitation_received', NULL, r.id::text,
        jsonb_build_object('invitationId', r.id, 'departmentId', r.department_id,
                           'departmentName', r.department_name, 'inviterId', r.inviter_id,
                           'inviterName', r.inviter_name, 'expiresAt', r.expires_at),
        NULL, ARRAY[r.invitee_id]);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_admin_events_department_invitations ON department_invitations;
CREATE CONSTRAINT TRIGGER trg_admin_events_department_invitations
    AFTER INSERT ON department_invitations
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.status = 'pending')
    EXECUTE FUNCTION admin_events_department_invitations();
