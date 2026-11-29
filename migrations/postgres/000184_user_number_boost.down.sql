-- +migrate Down
DROP INDEX IF EXISTS uq_user_number_ledger_boost_request;
DELETE FROM user_number_rights WHERE kind = 'boost';
ALTER TABLE user_number_rights DROP CONSTRAINT IF EXISTS user_number_rights_kind_check;
ALTER TABLE user_number_rights ADD CONSTRAINT user_number_rights_kind_check
    CHECK (kind IN ('change', 'ticket', 'draw'));
ALTER TABLE users DROP COLUMN IF EXISTS number_cooldown_boost_seconds;
