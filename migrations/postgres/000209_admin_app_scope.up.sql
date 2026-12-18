-- 超级管理员的应用范围（docs/admin-permissions.md「超级管理员的应用范围」）：非空时该超管只在列出的应用里拥有全部权限，
-- 平台级功能改按个人授权逐项判定；空数组表示不限应用（原有行为）。系统管理员与普通管理员恒为空。
ALTER TABLE admin_accounts ADD COLUMN IF NOT EXISTS app_scope BIGINT[] NOT NULL DEFAULT '{}';
