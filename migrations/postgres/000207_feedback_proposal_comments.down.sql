DROP INDEX IF EXISTS idx_ticket_attachments_comment;
ALTER TABLE ticket_attachments DROP COLUMN IF EXISTS comment_id;
DROP TABLE IF EXISTS feedback_proposal_comment_reports;
DROP TABLE IF EXISTS feedback_proposal_comment_likes;
DROP TABLE IF EXISTS feedback_proposal_comments;
