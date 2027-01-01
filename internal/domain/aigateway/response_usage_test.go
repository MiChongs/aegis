package aigateway

import (
	"encoding/json"
	"testing"
)

func TestResponseUsage(t *testing.T) {
	for _, tc := range []struct {
		raw                        string
		input, output, read, write int64
	}{
		{`{"input_tokens":1000,"output_tokens":250,"total_tokens":1250,"input_tokens_details":{"cached_tokens":600,"cache_write_tokens":100},"output_tokens_details":{"reasoning_tokens":70},"cache_read_input_tokens":600,"cache_creation_input_tokens":100}`, 1000, 250, 600, 100},
		{`{"input_tokens":30,"output_tokens":10,"total_tokens":80,"cached_tokens":20,"cache_write_tokens":20}`, 30, 10, 20, 10},
		{`{"total_tokens":120,"output_tokens":20,"prompt_cache_hit_tokens":55}`, 100, 20, 55, 0},
		{`{"total_tokens":100,"input_tokens":70,"cache_read_input_tokens":-1}`, 70, 30, 0, 0},
		{`{"input_tokens":-5,"output_tokens":-6}`, 0, 0, 0, 0},
	} {
		var u ResponseUsage
		if err := json.Unmarshal([]byte(tc.raw), &u); err != nil {
			t.Fatal(err)
		}
		m := u.Meters()
		if m.InputTokens != tc.input || m.OutputTokens != tc.output || m.CacheReadTokens != tc.read || m.CacheWriteTokens != tc.write {
			t.Errorf("%s: %+v", tc.raw, m)
		}
	}
}

func TestResponseEstimates(t *testing.T) {
	for _, endpoint := range []string{EndpointResponses, EndpointInputTokens, EndpointCompact} {
		if EndpointKind(endpoint) != KindChat {
			t.Errorf("%s 模型类型错误", endpoint)
		}
	}
	for raw, want := range map[string]int64{
		`"hello"`: EstimateTokens("hello"),
		`[{"type":"input_image","image_url":"data:image/png;base64,abc"}]`:                              ImageTokenEstimate,
		`[{"type":"message","id":"msg_1","role":"user","content":[{"type":"input_text","text":"你好"}]}]`: MessageOverheadTokens + EstimateTokens("你好"),
		`[{"type":"item_reference","id":"item_1"}]`:                                                     0,
		`[{"type":"function_call_output","call_id":"call_1","output":"done"}]`:                          EstimateTokens("done"),
		`[`: 0,
	} {
		if got := EstimateResponseTokens([]byte(raw)); got != want {
			t.Errorf("%s: %d != %d", raw, got, want)
		}
	}
}
