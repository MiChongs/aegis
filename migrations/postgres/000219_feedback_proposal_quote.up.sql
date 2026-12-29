ALTER TABLE feedback_proposal_comments ADD COLUMN IF NOT EXISTS quote_id BIGINT
    REFERENCES feedback_proposal_comments(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_proposal_quote ON feedback_proposal_comments(quote_id) WHERE quote_id IS NOT NULL;
