package service

import "testing"

func TestMergeFeedbackClient(t *testing.T) {
	metadata := map[string]any{"client": map[string]any{"platform": "android", "version": "1.0.26 (1002699)", "device": "OPPO PKD130"}}

	merged, changed := mergeFeedbackClient(metadata, &FeedbackClient{Platform: "android", Version: "1.1.1 (1010199)", Device: "OPPO PKD130"})
	if !changed || merged["version"] != "1.1.1 (1010199)" || merged["device"] != "OPPO PKD130" {
		t.Fatalf("升级后回复应换成新版本，得到 changed=%v %v", changed, merged)
	}

	// 没给的字段照旧，原来的 metadata 不被改动。
	merged, changed = mergeFeedbackClient(metadata, &FeedbackClient{Version: "1.1.2"})
	if !changed || merged["platform"] != "android" || merged["device"] != "OPPO PKD130" || merged["version"] != "1.1.2" {
		t.Fatalf("只给版本时其余字段应保留，得到 %v", merged)
	}
	if metadata["client"].(map[string]any)["version"] != "1.0.26 (1002699)" {
		t.Fatalf("合并不应改动原 metadata")
	}

	if _, changed = mergeFeedbackClient(metadata, &FeedbackClient{Platform: "android", Version: "1.0.26 (1002699)"}); changed {
		t.Fatalf("同一版本再回复不算变化")
	}
	if merged, changed = mergeFeedbackClient(metadata, nil); merged != nil || changed {
		t.Fatalf("没带客户端信息时不动工单")
	}

	// 提交时没带客户端信息的旧工单：回复带了就补上。
	merged, changed = mergeFeedbackClient(map[string]any{}, &FeedbackClient{Platform: "windows", Version: "1.1.2"})
	if !changed || merged["platform"] != "windows" {
		t.Fatalf("旧工单应补上客户端信息，得到 %v", merged)
	}
}

func TestFeedbackClientLabel(t *testing.T) {
	cases := []struct {
		client map[string]any
		want   string
	}{
		{map[string]any{"platform": "android", "version": "1.1.1 (1010199)"}, "Android v1.1.1 (1010199)"},
		{map[string]any{"platform": "ios", "version": "v2.0"}, "iOS v2.0"},
		{map[string]any{"platform": "windows", "version": "1.1.2"}, "windows v1.1.2"},
		{map[string]any{"version": "1.1.2"}, "v1.1.2"},
		{map[string]any{"platform": "android"}, ""},
		{nil, ""},
	}
	for _, c := range cases {
		if got := feedbackClientLabel(c.client); got != c.want {
			t.Errorf("feedbackClientLabel(%v) = %q, want %q", c.client, got, c.want)
		}
	}
}
