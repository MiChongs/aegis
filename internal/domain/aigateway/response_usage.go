package aigateway

import (
	"encoding/json"
	"strings"

	"aegis/internal/domain/ai"
)

// ResponseUsage 的输出总数已经含推理 token，输入总数已经含缓存。
type ResponseUsage struct {
	ai.OpenAICacheUsage
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
	Total  int64 `json:"total_tokens"`
}

func (u ResponseUsage) Meters() Meters {
	input, output := max(u.Input, 0), max(u.Output, 0)
	if input == 0 && u.Total > output {
		input = u.Total - output
	} else if output == 0 && u.Total > input {
		output = u.Total - input
	}
	read, write := u.Counts(input)
	return Meters{InputTokens: input, OutputTokens: output, CacheReadTokens: read, CacheWriteTokens: write}.NormalizeTokens()
}

// 估算只用于暂扣和上游缺失用量的情形。按图片计量，避免把内联媒体按 Base64 长度计费。
func EstimateResponseTokens(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return 0
	}
	return estimateResponseValue(data, 0)
}

func estimateResponseValue(v any, depth int) int64 {
	if depth > 48 {
		return 0
	}
	var tokens int64
	switch value := v.(type) {
	case string:
		if strings.HasPrefix(value, "data:image/") {
			return ImageTokenEstimate
		}
		return EstimateTokens(value)
	case []any:
		for _, item := range value {
			tokens += estimateResponseValue(item, depth+1)
		}
	case map[string]any:
		switch value["type"] {
		case "input_image", "image_generation_call":
			return ImageTokenEstimate
		case "input_file", "input_audio":
			return max(ImageTokenEstimate, EstimateTokens(stringField(value, "file_data"))/4)
		case "message":
			tokens += MessageOverheadTokens
		}
		for key, item := range value {
			switch key {
			case "type", "id", "status", "role", "call_id", "annotations", "index", "phase":
				continue
			}
			tokens += estimateResponseValue(item, depth+1)
		}
	}
	return tokens
}

func stringField(m map[string]any, name string) string {
	value, _ := m[name].(string)
	return value
}
