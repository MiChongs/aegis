-- +migrate Up
-- 删除工作流的数据表：工作流（定义、实例、任务、日志、模板）连同代码一起移除。

DROP TABLE IF EXISTS workflow_templates;
DROP TABLE IF EXISTS workflow_logs;
DROP TABLE IF EXISTS workflow_tasks;
DROP TABLE IF EXISTS workflow_instances;
DROP TABLE IF EXISTS workflows;
