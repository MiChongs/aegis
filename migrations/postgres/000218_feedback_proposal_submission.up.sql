ALTER TABLE apps ADD COLUMN IF NOT EXISTS proposal_submission_enabled boolean NOT NULL DEFAULT TRUE;
