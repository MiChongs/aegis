package service

import (
	"strings"
	"testing"

	appdomain "aegis/internal/domain/app"
)

var testToolCatalog = []appdomain.ToolCatalogEntry{
	{ID: "notes", Title: "便签", Category: "效率"},
	{ID: "piano", Title: "钢琴", Category: "音乐"},
	{ID: "weather", Title: "天气", Category: "生活"},
}

func TestNormalizeReleaseToolChangesFillsTitleAndTrims(t *testing.T) {
	got, err := normalizeReleaseToolChanges([]appdomain.ReleaseToolChange{
		{ToolID: " piano ", Title: "旧名", Type: "new", Notes: []string{" 88 键 ", "", "节拍器"}},
		{ToolID: "notes", Type: "fixed"},
	}, testToolCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ToolID != "piano" || got[0].Title != "钢琴" {
		t.Fatalf("title snapshot not taken from catalog: %+v", got)
	}
	if strings.Join(got[0].Notes, "|") != "88 键|节拍器" {
		t.Fatalf("notes not trimmed: %q", got[0].Notes)
	}
	if got[1].Notes == nil || len(got[1].Notes) != 0 {
		t.Fatalf("empty notes should be an empty slice: %#v", got[1].Notes)
	}
}

func TestNormalizeReleaseToolChangesRejects(t *testing.T) {
	cases := map[string][]appdomain.ReleaseToolChange{
		"unknown tool":   {{ToolID: "nope", Type: "new"}},
		"duplicate tool": {{ToolID: "notes", Type: "new"}, {ToolID: "notes", Type: "fixed"}},
		"bad type":       {{ToolID: "notes", Type: "removed"}},
		"multi-line":     {{ToolID: "notes", Type: "fixed", Notes: []string{"a\nb"}}},
		"too long":       {{ToolID: "notes", Type: "fixed", Notes: []string{strings.Repeat("字", releaseToolNoteMaxRunes+1)}}},
	}
	for name, changes := range cases {
		if _, err := normalizeReleaseToolChanges(changes, testToolCatalog); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := normalizeReleaseToolChanges([]appdomain.ReleaseToolChange{{ToolID: "notes", Type: "new"}}, nil); err == nil {
		t.Error("changes without a catalog should be rejected")
	}
	if got, err := normalizeReleaseToolChanges(nil, nil); err != nil || len(got) != 0 {
		t.Errorf("no changes without catalog: %v %v", got, err)
	}
}

func TestNormalizeToolCatalog(t *testing.T) {
	if _, err := normalizeToolCatalog([]appdomain.ToolCatalogEntry{{ID: "Notes", Title: "便签"}}); err == nil {
		t.Error("uppercase id should be rejected")
	}
	if _, err := normalizeToolCatalog([]appdomain.ToolCatalogEntry{{ID: "a", Title: "A"}, {ID: "a", Title: "B"}}); err == nil {
		t.Error("duplicate id should be rejected")
	}
	if _, err := normalizeToolCatalog(nil); err == nil {
		t.Error("empty catalog should be rejected")
	}
	got, err := normalizeToolCatalog([]appdomain.ToolCatalogEntry{{ID: "line_collage", Title: " 长图拼接 ", Category: " 图片 "}})
	if err != nil || got[0].Title != "长图拼接" || got[0].Category != "图片" {
		t.Fatalf("catalog not normalized: %+v %v", got, err)
	}
}

func TestReleaseToolChangesMarkdownGroupsByType(t *testing.T) {
	md := releaseToolChangesMarkdown([]appdomain.ReleaseToolChange{
		{ToolID: "notes", Title: "便签", Type: "fixed", Notes: []string{"保存不再丢字"}},
		{ToolID: "piano", Title: "钢琴", Type: "new"},
		{ToolID: "weather", Title: "天气", Type: "improved", Notes: []string{"雷达图", "空气质量"}},
	})
	want := strings.Join([]string{
		"### 🧰 工具更新",
		"",
		"**新上架**",
		"",
		"- **钢琴**",
		"",
		"**功能更新**",
		"",
		"- **天气**",
		"  - 雷达图",
		"  - 空气质量",
		"",
		"**问题修复**",
		"",
		"- **便签**：保存不再丢字",
	}, "\n")
	if md != want {
		t.Fatalf("markdown mismatch:\n%s\n---\n%s", md, want)
	}
	if releaseToolChangesMarkdown(nil) != "" {
		t.Fatal("no changes should produce no section")
	}
}

func TestApplyReleaseNotesAppendsToolSection(t *testing.T) {
	changes := []appdomain.ReleaseToolChange{{ToolID: "piano", Title: "钢琴", Type: "new", Notes: []string{"88 键"}}}

	md := appdomain.Release{ToolChanges: changes}
	if err := applyReleaseNotes(&md, appdomain.ReleaseMutation{NotesFormat: strptr("markdown"), NotesMarkdown: strptr("修复若干问题")}); err != nil {
		t.Fatal(err)
	}
	if md.NotesMarkdown != "修复若干问题" {
		t.Fatalf("stored markdown must stay author-only: %q", md.NotesMarkdown)
	}
	if !strings.Contains(md.Notes, "<p>修复若干问题</p>") || !strings.Contains(md.Notes, "<strong>钢琴</strong>：88 键") {
		t.Fatalf("rendered notes missing sections: %s", md.Notes)
	}
	if !strings.Contains(md.Summary, "钢琴") {
		t.Fatalf("summary should cover the tool section: %q", md.Summary)
	}
	if got := releaseNotesMarkdownOf(&md); !strings.HasPrefix(got, "修复若干问题\n\n### 🧰 工具更新") {
		t.Fatalf("public markdown should append the section: %q", got)
	}

	// html 格式：保存两次不叠两遍，管理端视图去掉生成的一节
	html := appdomain.Release{ToolChanges: changes}
	if err := applyReleaseNotes(&html, appdomain.ReleaseMutation{NotesFormat: strptr("html"), Notes: strptr("<p>正文</p>")}); err != nil {
		t.Fatal(err)
	}
	first := html.Notes
	if err := applyReleaseNotes(&html, appdomain.ReleaseMutation{NotesFormat: strptr("html"), Notes: strptr(html.Notes)}); err != nil {
		t.Fatal(err)
	}
	if html.Notes != first || strings.Count(html.Notes, "工具更新") != 1 {
		t.Fatalf("tool section duplicated on resave:\n%s", html.Notes)
	}
	if got := stripReleaseToolSection(html.Notes); got != "<p>正文</p>" {
		t.Fatalf("admin view should drop the generated section: %q", got)
	}

	// 只有工具变更、没有正文
	only := appdomain.Release{ToolChanges: changes}
	if err := applyReleaseNotes(&only, appdomain.ReleaseMutation{NotesFormat: strptr("markdown"), NotesMarkdown: strptr("")}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(only.Notes, "钢琴") || releaseNotesMarkdownOf(&only) == "" {
		t.Fatalf("tool-only release lost its section: %+v", only)
	}
}

func TestPublicReleaseCarriesToolChanges(t *testing.T) {
	rel := appdomain.Release{NotesFormat: "markdown", ToolChanges: []appdomain.ReleaseToolChange{{ToolID: "notes", Title: "便签", Type: "fixed"}}}
	got := publicRelease(&rel)
	if len(got.ToolChanges) != 1 || got.ToolChanges[0].ToolID != "notes" {
		t.Fatalf("public release lost tool changes: %+v", got.ToolChanges)
	}
	empty := publicRelease(&appdomain.Release{})
	if empty.ToolChanges == nil {
		t.Fatal("tool changes should be an empty array, not null")
	}
}
