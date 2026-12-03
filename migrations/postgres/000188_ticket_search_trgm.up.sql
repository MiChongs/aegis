-- +migrate Up
-- 工单搜索（docs/ticket-search.md）：关键词对标题、提单人名与会话内容做 ILIKE '%词%' 包含匹配，
-- 三个及以上字符的词可以走三元组 GIN 索引，不必逐行扫消息表。
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_tickets_title_trgm ON tickets USING gin (title gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_tickets_requester_name_trgm ON tickets USING gin (requester_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_ticket_messages_content_trgm ON ticket_messages USING gin (content gin_trgm_ops) WHERE deleted_at IS NULL;
