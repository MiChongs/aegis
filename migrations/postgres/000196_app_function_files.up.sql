-- +migrate Up
-- 函数文件：挂在一个远程函数下的只读文件（目录包、词表、规则包这类比函数配置 32 KB 大的数据）。
-- 文件放在对象存储，这里记永久下载地址与 SHA-256；脚本用 aegis.files.get / list 读到地址后交给客户端自己下载，
-- 函数按调用者（权益、版本）决定把哪些文件的地址交出去。同一个函数下按名称唯一，同名上传即替换（docs/app-functions.md）。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。
CREATE TABLE IF NOT EXISTS app_function_files (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    function_id BIGINT NOT NULL REFERENCES app_functions(id) ON DELETE CASCADE,
    name VARCHAR(128) NOT NULL,
    storage_ref TEXT NOT NULL,
    url TEXT NOT NULL,
    sha256 CHAR(64) NOT NULL,
    size BIGINT NOT NULL,
    content_type VARCHAR(128) NOT NULL DEFAULT '',
    uploaded_by BIGINT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (function_id, name)
);
CREATE INDEX IF NOT EXISTS idx_app_function_files_app ON app_function_files (appid);
