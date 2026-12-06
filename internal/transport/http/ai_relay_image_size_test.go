package httptransport

import (
	"bytes"
	"mime"
	"mime/multipart"
	"testing"
)

func TestImageSizeOrDefault(t *testing.T) {
	cases := map[string]string{
		"":          aiRelayDefaultImageSize,
		"auto":      aiRelayDefaultImageSize,
		"AUTO":      aiRelayDefaultImageSize,
		"1536x1024": "1536x1024",
		"1024x1024": "1024x1024",
	}
	for input, want := range cases {
		if got := imageSizeOrDefault(input); got != want {
			t.Errorf("imageSizeOrDefault(%q) = %q, want %q", input, got, want)
		}
	}
}

// 改图的 multipart 请求没带 size 时，转给上游的表单里补上默认尺寸，其余字段原样保留。
func TestImageEditFormFillsDefaultSize(t *testing.T) {
	form := &aiRelayForm{form: &multipart.Form{Value: map[string][]string{"prompt": {"cat"}}}}
	body, contentType, err := form.builder(map[string]string{"size": imageSizeOrDefault(form.value("size", ""))})("gpt-image-2")
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"size": aiRelayDefaultImageSize, "model": "gpt-image-2", "prompt": "cat"}
	for key, value := range want {
		if got := parsed.Value[key]; len(got) != 1 || got[0] != value {
			t.Errorf("%s = %v, want [%s]", key, got, value)
		}
	}
}
