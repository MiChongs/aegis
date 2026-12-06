-- +migrate Down
DROP TABLE IF EXISTS user_number_applications;
DELETE FROM user_number_holds WHERE kind = 'apply';
ALTER TABLE user_number_holds DROP CONSTRAINT IF EXISTS user_number_holds_kind_check;
ALTER TABLE user_number_holds ADD CONSTRAINT user_number_holds_kind_check
    CHECK (kind IN ('reserved', 'frozen', 'candidate'));
