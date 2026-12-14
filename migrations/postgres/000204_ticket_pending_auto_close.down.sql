DROP INDEX IF EXISTS idx_tickets_pending_since;
DROP TRIGGER IF EXISTS trg_tickets_pending_track ON tickets;
DROP FUNCTION IF EXISTS tickets_pending_track();
ALTER TABLE tickets DROP COLUMN IF EXISTS pending_since;
