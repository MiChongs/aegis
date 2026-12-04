-- +migrate Up
-- 新功能提议（docs/feedback-proposals.md）：分类开了「公开提议」时，用户提交的反馈另记一行 feedback_proposals，
-- 同一应用的用户都能看到并投「想要 / 不想要」。阶段（投票中、待做、已上线……）由工单状态、票数与截止时刻算出，不落库。
ALTER TABLE ticket_categories ADD COLUMN IF NOT EXISTS proposal BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS feedback_proposals (
    ticket_id BIGINT PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE,
    appid BIGINT NOT NULL,
    voting_ends_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_feedback_proposals_app ON feedback_proposals (appid, created_at DESC, ticket_id DESC);

-- 每人每条一票；票数直接从这里数，账号注销时票随之删除，不会留下对不上的计数
CREATE TABLE IF NOT EXISTS feedback_proposal_votes (
    ticket_id BIGINT NOT NULL REFERENCES feedback_proposals(ticket_id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    vote SMALLINT NOT NULL CHECK (vote IN (1, -1)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (ticket_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_feedback_proposal_votes_user ON feedback_proposal_votes (user_id);

-- 平台级「功能建议」改为新功能提议；运营改过名字的保留原名。已有的反馈不补登记，提交时说好的是私下反馈
UPDATE ticket_categories
SET proposal = TRUE,
    name = CASE WHEN name = '功能建议' THEN '新功能提议' ELSE name END,
    description = CASE WHEN description = '希望新增或改进的功能' THEN '想要的新功能，提交后所有用户都能看到并投票' ELSE description END,
    updated_at = NOW()
WHERE appid = 0 AND key = 'feedback_feature' AND kind = 'feedback';
