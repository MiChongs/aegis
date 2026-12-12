-- +migrate Up
-- 广告策略的免广告权益标识（如 no_ad）：设了以后，会员身份是否免广告只看用户当前生效的功能里有没有这个标识。
ALTER TABLE app_ad_policies ADD COLUMN IF NOT EXISTS exempt_feature TEXT NOT NULL DEFAULT '';
