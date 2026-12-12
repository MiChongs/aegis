-- +migrate Down
-- 删掉的远程控制数据表不恢复：读写它们的代码已不存在。
SELECT 1;
