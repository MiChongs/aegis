-- 恢复列与唯一索引（数据不恢复）。
ALTER TABLE user_profiles ADD COLUMN IF NOT EXISTS invite_code VARCHAR(128) NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_user_profiles_invite_code
  ON user_profiles(invite_code)
  WHERE invite_code IS NOT NULL AND invite_code <> '';
