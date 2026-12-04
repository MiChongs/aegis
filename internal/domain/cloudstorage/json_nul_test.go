package cloudstorage

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestStripJSONNulRemovesEscapedNul(t *testing.T) {
	raw := []byte(`{"title":"a\u0000b","tags":["x\u0000","y"],"n":12345678901234567890,"html":"<b>&"}`)
	got, err := StripJSONNul(raw)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(got))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	if value["title"] != "ab" {
		t.Fatalf("title = %q", value["title"])
	}
	if tags := value["tags"].([]any); tags[0] != "x" || tags[1] != "y" {
		t.Fatalf("tags = %v", tags)
	}
	if value["n"].(json.Number).String() != "12345678901234567890" {
		t.Fatalf("大数字应原样保留，得到 %v", value["n"])
	}
	if value["html"] != "<b>&" || json.Valid(got) == false {
		t.Fatalf("HTML 字符不应被转义：%s", got)
	}
}

func TestStripJSONNulKeepsLiteralBackslashU(t *testing.T) {
	// 字面的反斜杠加 u0000 不是 NUL：原样返回同一份字节
	raw := []byte(`{"path":"C:\\u0000dir"}`)
	got, err := StripJSONNul(raw)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(raw) {
		t.Fatalf("不应改动：%s", got)
	}
}

func TestStripJSONNulCleansKeys(t *testing.T) {
	got, err := StripJSONNul([]byte(`{"a\u0000":1,"b":{"c\u0000d":"e"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":1,"b":{"cd":"e"}}` {
		t.Fatalf("got %s", got)
	}
}

func TestStripJSONNulKeyCollisionKeepsCleanOne(t *testing.T) {
	got, err := StripJSONNul([]byte(`{"a":"keep","a\u0000":"drop"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":"keep"}` {
		t.Fatalf("got %s", got)
	}
}

func TestStripJSONNulUntouchedWithoutNul(t *testing.T) {
	raw := []byte(`{"z":1,"a":2}`)
	got, err := StripJSONNul(raw)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("没有 NUL 时应原样返回：%s / %v", got, err)
	}
}
