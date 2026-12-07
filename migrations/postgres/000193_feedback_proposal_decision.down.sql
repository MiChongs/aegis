ALTER TABLE feedback_proposals DROP CONSTRAINT IF EXISTS feedback_proposals_decision_check;
ALTER TABLE feedback_proposals DROP COLUMN IF EXISTS decision;
