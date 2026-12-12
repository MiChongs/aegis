-- +migrate Up
-- 删除远程控制的数据表：远程控制功能（设备登记、连接票据、会话、节点、举报禁令）连同代码一起移除。
-- 全新安装时这些表从未建过，DROP ... IF EXISTS 照样可重复执行。

DROP TABLE IF EXISTS remote_node_events;
DROP TABLE IF EXISTS remote_node_commands;
DROP TABLE IF EXISTS remote_blocks;
DROP TABLE IF EXISTS remote_sessions;
DROP TABLE IF EXISTS remote_nodes;
DROP TABLE IF EXISTS remote_devices;
DROP TABLE IF EXISTS app_remote_configs;
