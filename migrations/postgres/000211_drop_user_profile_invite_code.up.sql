-- 用户的邀请码只存在 invite_codes（docs/invite.md），档案里的 invite_code 列删除。
-- 上级邀请人账号 parent_invite_account 保留。
--
-- 执行前，线上的 API 与 Worker 必须已是不读写该列的版本。

DROP INDEX IF EXISTS uq_user_profiles_invite_code;
DROP INDEX IF EXISTS idx_user_profiles_invite_code;
ALTER TABLE user_profiles DROP COLUMN IF EXISTS invite_code;

UPDATE user_profiles SET extra = extra - 'invite_code' WHERE extra ? 'invite_code';
