-- +migrate Down
DROP TRIGGER IF EXISTS trg_tickets_queue_track ON tickets;
DROP FUNCTION IF EXISTS tickets_queue_track();
DROP INDEX IF EXISTS idx_tickets_queue_left;
DROP INDEX IF EXISTS idx_tickets_queue_waiting;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_pinned;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_order_at;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_rank;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_level;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_tier_id;
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_left_at;
ALTER TABLE tickets DROP COLUMN IF EXISTS queued_at;
DROP TABLE IF EXISTS ticket_queue_policies;
