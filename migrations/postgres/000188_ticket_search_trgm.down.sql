-- +migrate Down
DROP INDEX IF EXISTS idx_ticket_messages_content_trgm;
DROP INDEX IF EXISTS idx_tickets_requester_name_trgm;
DROP INDEX IF EXISTS idx_tickets_title_trgm;
