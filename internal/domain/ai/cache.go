package ai

// MergeSnapshot 流式用量为累计值。后续分片可能只提供输出数量。
func (u *Usage) MergeSnapshot(next Usage) {
	u.InputTokens = max(u.InputTokens, next.InputTokens)
	u.OutputTokens = max(u.OutputTokens, next.OutputTokens)
	u.TotalTokens = max(u.InputTokens+u.OutputTokens, u.TotalTokens, next.TotalTokens)
	u.CacheReadTokens, u.CacheWriteTokens = NormalizeCacheTokens(u.InputTokens, max(u.CacheReadTokens, next.CacheReadTokens), max(u.CacheWriteTokens, next.CacheWriteTokens))
}

// NormalizeCacheTokens 统一使用包含缓存的输入总数，异常明细不能令普通输入为负数。
func NormalizeCacheTokens(total, read, write int64) (int64, int64) {
	total = max(0, total)
	read = min(total, max(0, read))
	return read, min(total-read, max(0, write))
}

type CacheDetails struct {
	Cached int64 `json:"cached_tokens"`
	Write  int64 `json:"cache_write_tokens"`
}

// OpenAICacheUsage 兼容对话、图像等接口及 DeepSeek 的顶层命中数。同一项的别名只取一次。
type OpenAICacheUsage struct {
	Prompt     CacheDetails `json:"prompt_tokens_details"`
	Input      CacheDetails `json:"input_tokens_details"`
	Hit        int64        `json:"prompt_cache_hit_tokens"`
	Cached     int64        `json:"cached_tokens"`
	Read       int64        `json:"cache_read_input_tokens"`
	Write      int64        `json:"cache_creation_input_tokens"`
	CacheWrite int64        `json:"cache_write_tokens"`
}

func (u OpenAICacheUsage) Counts(total int64) (int64, int64) {
	return NormalizeCacheTokens(total, max(u.Prompt.Cached, u.Input.Cached, u.Hit, u.Cached, u.Read), max(u.Prompt.Write, u.Input.Write, u.Write, u.CacheWrite))
}
