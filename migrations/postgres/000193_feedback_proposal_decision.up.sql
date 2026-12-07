-- 新功能提议的处理人结论（docs/feedback-proposals.md「处理人定阶段」）。
-- planned：处理人直接定为待做（不等投票结束）；declined：处理人定为未通过（工单同时改为不采纳）。
-- 为空时阶段照旧由工单状态、票数与截止时刻算出。
ALTER TABLE feedback_proposals ADD COLUMN IF NOT EXISTS decision VARCHAR(16) NULL;
ALTER TABLE feedback_proposals DROP CONSTRAINT IF EXISTS feedback_proposals_decision_check;
ALTER TABLE feedback_proposals ADD CONSTRAINT feedback_proposals_decision_check CHECK (decision IN ('planned', 'declined'));
