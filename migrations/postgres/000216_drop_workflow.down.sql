-- +migrate Down
-- 删掉的工作流数据表不恢复：读写它们的代码已不存在。
SELECT 1;
