-- +migrate Up
-- 广告事件：每一次广告尝试（开屏、激励视频）一行，记下它走到了漏斗的哪一步（docs/ad-metrics.md）。
--
-- 请求 → 填充（loaded）→ 展示（shown）→ 点击 / 播完（completed）/ 跳过（skipped）/ 得到奖励（rewarded），
-- 失败时记在哪一步失败（fail_stage）与平台给的原因。outcome 是这次尝试的结局，由服务端按这些事实统一判定
-- （adevent.Classify），客户端只报事实。填充率、展示率、点击率、正常播放率、跳过率都从这张表算。
--
-- 开屏记录原先在 app_splash_ad_events，这里接管它：开屏的频控、管理端开屏记录、报表都改读这张表，
-- 老客户端的 /ads/splash/events 也写到这里。旧表不再写入，下面把它已有的行一次搬过来。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。
CREATE TABLE IF NOT EXISTS app_ad_events (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    -- 这次广告发生时登录的账号；未登录时为空。
    user_id BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    -- 账号从哪里认出来的：tag 记录自带的广告用户标识（发生时的账号，带签名）/ token 上报时的令牌 / '' 未登录
    bind_source VARCHAR(8) NOT NULL DEFAULT '',
    event_id VARCHAR(64) NOT NULL,
    device_id VARCHAR(128) NOT NULL DEFAULT '',
    -- splash 开屏 / rewarded 激励视频
    format VARCHAR(16) NOT NULL,
    -- 激励视频的奖励场景；开屏为 launch
    scene VARCHAR(64) NOT NULL DEFAULT '',
    placement_id VARCHAR(64) NOT NULL DEFAULT '',
    -- completed 正常播完 / skipped 展示后提前关闭 / clicked 点击离开（开屏）/ load_failed / timeout /
    -- show_failed / cancelled 展示前页面没了 / unavailable 广告 SDK 不可用（未同意、设备不支持、初始化失败）
    outcome VARCHAR(16) NOT NULL,
    -- 失败或中止在哪一步：init / load / show
    fail_stage VARCHAR(8) NOT NULL DEFAULT '',
    loaded BOOLEAN NOT NULL DEFAULT FALSE,
    -- 用的是预加载好的广告（点击时已就绪，没有等待加载）
    cached BOOLEAN NOT NULL DEFAULT FALSE,
    shown BOOLEAN NOT NULL DEFAULT FALSE,
    clicked BOOLEAN NOT NULL DEFAULT FALSE,
    completed BOOLEAN NOT NULL DEFAULT FALSE,
    skipped BOOLEAN NOT NULL DEFAULT FALSE,
    rewarded BOOLEAN NOT NULL DEFAULT FALSE,
    -- SDK 自己的奖励校验结论；只有激励视频得到奖励时才有
    reward_verified BOOLEAN NULL,
    -- 激励视频的平台交易号，与 app_rewarded_ad_views.trans_id 对得上（服务端是否发放了奖励）
    trans_id VARCHAR(128) NOT NULL DEFAULT '',
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    error_message VARCHAR(256) NOT NULL DEFAULT '',
    -- 从发起到广告就绪、从开始展示到关闭各用了多久（毫秒）
    load_ms INTEGER NOT NULL DEFAULT 0,
    show_ms INTEGER NOT NULL DEFAULT 0,
    -- 实际填充的广告网络（聚合平台给出）与它的 eCPM 原值（ToBid 口径为人民币分 / 千次展示）
    network_id VARCHAR(32) NOT NULL DEFAULT '',
    network_name VARCHAR(64) NOT NULL DEFAULT '',
    network_placement_id VARCHAR(128) NOT NULL DEFAULT '',
    ecpm DOUBLE PRECISION NOT NULL DEFAULT 0,
    currency VARCHAR(8) NOT NULL DEFAULT '',
    -- 发生时的客户端
    app_version VARCHAR(64) NOT NULL DEFAULT '',
    platform VARCHAR(16) NOT NULL DEFAULT '',
    os_version VARCHAR(64) NOT NULL DEFAULT '',
    device_brand VARCHAR(64) NOT NULL DEFAULT '',
    client_ip VARCHAR(64) NOT NULL DEFAULT '',
    -- 客户端发生的时间（已按服务器时间校正到合理范围），统计与频控都按它算。
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_app_ad_events_event UNIQUE (appid, event_id),
    CONSTRAINT ck_app_ad_events_format CHECK (format IN ('splash', 'rewarded'))
);

-- 指标按应用 + 时间窗口扫，分组与筛选都在这个范围里做。
CREATE INDEX IF NOT EXISTS idx_app_ad_events_app_time
    ON app_ad_events(appid, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_app_ad_events_user
    ON app_ad_events(appid, user_id, occurred_at DESC) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_app_ad_events_user_id_fk
    ON app_ad_events(user_id) WHERE user_id IS NOT NULL;
-- 开屏频控只数真正展示过的：登录用户按账号、未登录按设备。
CREATE INDEX IF NOT EXISTS idx_app_ad_events_splash_user_shown
    ON app_ad_events(appid, user_id, occurred_at DESC)
    WHERE format = 'splash' AND shown AND user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_app_ad_events_splash_device_shown
    ON app_ad_events(appid, device_id, occurred_at DESC)
    WHERE format = 'splash' AND shown AND device_id <> '';
-- 激励视频的尝试与观看记录按交易号对上
CREATE INDEX IF NOT EXISTS idx_app_ad_events_trans
    ON app_ad_events(appid, trans_id) WHERE trans_id <> '';

-- 开屏是否算「正常播完」：展示时长不短于这个阈值、且不是点击离开。开屏的跳过按钮与倒计时结束走的是
-- 同一个关闭回调，客户端分不出来，只能按时长判定。0 表示取默认值（4500 毫秒，主流网络的开屏倒计时为 5 秒）。
ALTER TABLE app_ad_policies ADD COLUMN IF NOT EXISTS splash_complete_ms INTEGER NOT NULL DEFAULT 0;

-- 旧表的开屏记录搬过来。旧表从此不再写入，重跑时 ON CONFLICT 让已搬过的行原样保留。
-- 旧记录没有区分跳过与播完，按 shown_ms 与默认阈值 4500 毫秒判定；失败的按已知的展示阶段错误码区分阶段。
INSERT INTO app_ad_events
    (appid, user_id, bind_source, event_id, device_id, format, scene, placement_id, outcome, fail_stage,
     loaded, shown, clicked, completed, skipped, error_code, error_message, load_ms, show_ms, client_ip,
     occurred_at, created_at)
SELECT e.appid, e.user_id, CASE WHEN e.user_id IS NULL THEN '' ELSE 'token' END, e.event_id, e.device_id,
       'splash', 'launch', e.placement_id,
       CASE
           WHEN e.status = 'clicked' THEN 'clicked'
           WHEN e.status = 'shown' AND e.shown_ms >= 4500 THEN 'completed'
           WHEN e.status = 'shown' THEN 'skipped'
           WHEN e.status = 'timeout' THEN 'timeout'
           WHEN e.error_code IN ('not_ready', 'no_show', '9903') THEN 'show_failed'
           ELSE 'load_failed'
       END,
       CASE
           WHEN e.status IN ('shown', 'clicked') THEN ''
           WHEN e.status = 'failed' AND e.error_code IN ('not_ready', 'no_show', '9903') THEN 'show'
           ELSE 'load'
       END,
       e.status IN ('shown', 'clicked') OR (e.status = 'failed' AND e.error_code IN ('no_show', '9903')),
       e.status IN ('shown', 'clicked'),
       e.status = 'clicked',
       e.status = 'shown' AND e.shown_ms >= 4500,
       e.status = 'shown' AND e.shown_ms < 4500,
       e.error_code, e.error_message, e.load_ms, e.shown_ms, e.client_ip, e.occurred_at, e.created_at
FROM app_splash_ad_events e
ON CONFLICT (appid, event_id) DO NOTHING;
