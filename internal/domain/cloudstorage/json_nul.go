package cloudstorage

import (
	"bytes"
	"encoding/json"
	"strings"
)

// StripJSONNul 去掉 JSON 字符串（含对象的键）里的 NUL 字符（`\u0000`）。
//
// PostgreSQL 的 jsonb 与 text 都存不了 NUL，带着它写入会报 22P05（unsupported Unicode escape sequence），
// 整批同步失败、客户端无限重试。客户端从系统剪贴板、外部文件读来的文字偶尔带 NUL，它本身不可见，去掉不影响内容。
//
// 只在出现 `\u0000` 转义时才重新编码：按 JSON 规则逐个解析，字面的 `\\u0000`（反斜杠加文字）原样保留；
// 数字用 json.Number 保持原文，不转义 HTML 字符。键的顺序会变，jsonb 本来就不保留键序。
func StripJSONNul(raw []byte) ([]byte, error) {
	if !bytes.Contains(raw, []byte(`\u0000`)) {
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	value, changed := stripNul(value)
	if !changed {
		return raw, nil
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

func stripNul(value any) (any, bool) {
	switch v := value.(type) {
	case string:
		if strings.ContainsRune(v, 0) {
			return strings.ReplaceAll(v, "\x00", ""), true
		}
		return v, false
	case []any:
		changed := false
		for i, item := range v {
			next, c := stripNul(item)
			v[i] = next
			changed = changed || c
		}
		return v, changed
	case map[string]any:
		changed := false
		out := make(map[string]any, len(v))
		for key, item := range v {
			next, c := stripNul(item)
			cleanKey := key
			if strings.ContainsRune(key, 0) {
				cleanKey = strings.ReplaceAll(key, "\x00", "")
				c = true
			}
			// 去掉 NUL 后撞上同名键时保留原本就没有 NUL 的那个
			if _, exists := out[cleanKey]; exists && cleanKey != key {
				changed = true
				continue
			}
			out[cleanKey] = next
			changed = changed || c
		}
		return out, changed
	default:
		return v, false
	}
}
