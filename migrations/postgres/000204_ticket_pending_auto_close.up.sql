-- 等待中自动关闭（docs/tickets.md「等待中自动关闭」）：处理人回复后工单处于等待中，
-- 提单人超过期限没有回复，worker 把它关闭。pending_since 记「从何时起在等提单人」：
-- 进入等待中、或等待中时处理人又发了一条对外回复，都从那一刻重新计时；离开等待中清空。
-- 由触发器维护，回复落库、改状态、批量操作各条写入路径口径一致。

ALTER TABLE tickets ADD COLUMN IF NOT EXISTS pending_since TIMESTAMPTZ NULL;

CREATE OR REPLACE FUNCTION tickets_pending_track() RETURNS trigger AS $$
BEGIN
    IF NEW.status <> 'pending' THEN
        NEW.pending_since := NULL;
    ELSIF OLD.status IS DISTINCT FROM 'pending' THEN
        NEW.pending_since := NOW();
    ELSIF NEW.last_message_role = 'agent' AND NEW.last_message_at IS DISTINCT FROM OLD.last_message_at THEN
        NEW.pending_since := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_tickets_pending_track ON tickets;
CREATE TRIGGER trg_tickets_pending_track
    BEFORE UPDATE OF status, last_message_at ON tickets
    FOR EACH ROW EXECUTE FUNCTION tickets_pending_track();

-- 已在等待中的工单补上起点：最后一次改成等待中的时刻与最后一条处理人回复，取较晚的那个
UPDATE tickets t
SET pending_since = GREATEST(
        COALESCE((SELECT MAX(e.created_at) FROM ticket_events e
                  WHERE e.ticket_id = t.id AND e.to_value = 'pending'), t.updated_at),
        CASE WHEN t.last_message_role = 'agent' THEN t.last_message_at END)
WHERE t.status = 'pending' AND t.pending_since IS NULL;

CREATE INDEX IF NOT EXISTS idx_tickets_pending_since
    ON tickets (pending_since)
    WHERE status = 'pending';
