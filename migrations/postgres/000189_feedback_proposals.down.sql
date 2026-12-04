-- +migrate Down
UPDATE ticket_categories
SET name = CASE WHEN name = '新功能提议' THEN '功能建议' ELSE name END,
    description = CASE WHEN description = '想要的新功能，提交后所有用户都能看到并投票' THEN '希望新增或改进的功能' ELSE description END
WHERE appid = 0 AND key = 'feedback_feature' AND kind = 'feedback';
DROP TABLE IF EXISTS feedback_proposal_votes;
DROP TABLE IF EXISTS feedback_proposals;
ALTER TABLE ticket_categories DROP COLUMN IF EXISTS proposal;
