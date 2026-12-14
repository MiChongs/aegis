package service

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	appdomain "aegis/internal/domain/app"
	apperrors "aegis/pkg/errors"
)

// 工具变更与工具目录（docs/releases.md「工具变更」）。
//
// 一个版本除了给人看的更新说明，还按工具记录变更：哪个工具、新上架 / 功能更新 / 问题修复、几条说明。
// 客户端靠它点亮工具格子上的角标、列出更新日志；说明正文末尾的「工具更新」一节也由它生成，
// 作者不必把同样的内容再写一遍。
//
// toolId 必须是工具目录里有的：目录由应用仓库的 CI 从源码推送（PUT /releases/tool-catalog），
// 拼错的 id 在保存时就被拦下，不会发到客户端变成一条点不开的记录。

const (
	releaseToolChangesMax   = 200
	releaseToolNotesMax     = 20
	releaseToolNoteMaxRunes = 500
	toolCatalogMax          = 2000
)

var toolIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,63}$`)

// releaseToolChangeLabels 生成说明时各类型的小标题，顺序即说明里的先后。
var releaseToolChangeLabels = []struct {
	Type  string
	Label string
}{
	{appdomain.ReleaseToolChangeNew, "新上架"},
	{appdomain.ReleaseToolChangeImproved, "功能更新"},
	{appdomain.ReleaseToolChangeFixed, "问题修复"},
}

// ToolCatalog 应用的工具目录；还没推送过时返回空目录。
func (s *ReleaseService) ToolCatalog(ctx context.Context, appID int64) (*appdomain.ToolCatalog, error) {
	catalog, err := s.pg.GetToolCatalog(ctx, appID)
	if err != nil {
		return nil, err
	}
	if catalog == nil {
		return &appdomain.ToolCatalog{Tools: []appdomain.ToolCatalogEntry{}}, nil
	}
	return catalog, nil
}

// SaveToolCatalog 整份替换工具目录。已发布版本里的工具名称是保存时的快照，不随目录变化。
func (s *ReleaseService) SaveToolCatalog(ctx context.Context, appID int64, tools []appdomain.ToolCatalogEntry, source string, adminID *int64) (*appdomain.ToolCatalog, error) {
	normalized, err := normalizeToolCatalog(tools)
	if err != nil {
		return nil, err
	}
	source = strings.TrimSpace(source)
	if len([]rune(source)) > 255 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "来源说明不超过 255 个字符")
	}
	if err := s.pg.SaveToolCatalog(ctx, appID, normalized, source, adminID); err != nil {
		return nil, err
	}
	return s.ToolCatalog(ctx, appID)
}

func normalizeToolCatalog(tools []appdomain.ToolCatalogEntry) ([]appdomain.ToolCatalogEntry, error) {
	if len(tools) == 0 || len(tools) > toolCatalogMax {
		return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具目录要有 1 到 %d 个工具", toolCatalogMax))
	}
	seen := make(map[string]struct{}, len(tools))
	out := make([]appdomain.ToolCatalogEntry, 0, len(tools))
	for index, tool := range tools {
		id := strings.TrimSpace(tool.ID)
		title := strings.TrimSpace(tool.Title)
		category := strings.TrimSpace(tool.Category)
		if !toolIDPattern.MatchString(id) {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("第 %d 个工具的 id 只能由小写字母、数字与下划线组成", index+1))
		}
		if _, ok := seen[id]; ok {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具 id %s 重复", id))
		}
		seen[id] = struct{}{}
		if title == "" || len([]rune(title)) > 64 {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具 %s 的名称不能为空且不超过 64 个字符", id))
		}
		if len([]rune(category)) > 32 {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具 %s 的分类不超过 32 个字符", id))
		}
		out = append(out, appdomain.ToolCatalogEntry{ID: id, Title: title, Category: category})
	}
	return out, nil
}

// resolveReleaseToolChanges 校验一次保存里的工具变更，并从工具目录补上名称快照。
func (s *ReleaseService) resolveReleaseToolChanges(ctx context.Context, appID int64, changes []appdomain.ReleaseToolChange) ([]appdomain.ReleaseToolChange, error) {
	if len(changes) == 0 {
		return []appdomain.ReleaseToolChange{}, nil
	}
	catalog, err := s.ToolCatalog(ctx, appID)
	if err != nil {
		return nil, err
	}
	return normalizeReleaseToolChanges(changes, catalog.Tools)
}

func normalizeReleaseToolChanges(changes []appdomain.ReleaseToolChange, tools []appdomain.ToolCatalogEntry) ([]appdomain.ReleaseToolChange, error) {
	if len(changes) > releaseToolChangesMax {
		return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("一个版本最多记录 %d 个工具的变更", releaseToolChangesMax))
	}
	if len(changes) > 0 && len(tools) == 0 {
		return nil, apperrors.New(40045, http.StatusBadRequest, "这个应用还没有同步工具目录，无法记录工具变更")
	}
	titles := make(map[string]string, len(tools))
	for _, tool := range tools {
		titles[tool.ID] = tool.Title
	}
	seen := make(map[string]struct{}, len(changes))
	out := make([]appdomain.ReleaseToolChange, 0, len(changes))
	for index, change := range changes {
		id := strings.TrimSpace(change.ToolID)
		title, ok := titles[id]
		if !ok {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("第 %d 条工具变更：工具目录里没有 %q", index+1, id))
		}
		if _, dup := seen[id]; dup {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具「%s」在这个版本里记了不止一次，请合并成一条", title))
		}
		seen[id] = struct{}{}
		changeType := strings.TrimSpace(change.Type)
		if _, ok := appdomain.ValidReleaseToolChangeTypes[changeType]; !ok {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具「%s」的变更类型只能是 new、improved 或 fixed", title))
		}
		notes := make([]string, 0, len(change.Notes))
		for _, note := range change.Notes {
			note = strings.TrimSpace(strings.ReplaceAll(note, "\r", ""))
			if note == "" {
				continue
			}
			if strings.Contains(note, "\n") {
				return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具「%s」的每条说明只能写一行", title))
			}
			if len([]rune(note)) > releaseToolNoteMaxRunes {
				return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具「%s」的每条说明不超过 %d 个字符", title, releaseToolNoteMaxRunes))
			}
			notes = append(notes, note)
		}
		if len(notes) > releaseToolNotesMax {
			return nil, apperrors.New(40045, http.StatusBadRequest, fmt.Sprintf("工具「%s」最多写 %d 条说明", title, releaseToolNotesMax))
		}
		out = append(out, appdomain.ReleaseToolChange{ToolID: id, Title: title, Type: changeType, Notes: notes})
	}
	return out, nil
}

// releaseToolChangesMarkdown 由工具变更生成说明正文末尾的「工具更新」一节；没有变更时为空串。
//
// 按新上架、功能更新、问题修复分组，组内保持作者排列的顺序。一条说明写在工具名后面，
// 多条时列成下一级列表。
func releaseToolChangesMarkdown(changes []appdomain.ReleaseToolChange) string {
	if len(changes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("### 🧰 工具更新")
	for _, group := range releaseToolChangeLabels {
		first := true
		for _, change := range changes {
			if change.Type != group.Type {
				continue
			}
			if first {
				b.WriteString("\n\n**" + group.Label + "**\n\n")
				first = false
			} else {
				b.WriteString("\n")
			}
			b.WriteString("- **" + change.Title + "**")
			switch len(change.Notes) {
			case 0:
			case 1:
				b.WriteString("：" + change.Notes[0])
			default:
				for _, note := range change.Notes {
					b.WriteString("\n  - " + note)
				}
			}
		}
	}
	return b.String()
}

// releaseToolChangesOf 发给客户端的工具变更，复制一份；没有时为空数组，JSON 里不出现 null。
func releaseToolChangesOf(rel *appdomain.Release) []appdomain.ReleaseToolChange {
	out := make([]appdomain.ReleaseToolChange, 0, len(rel.ToolChanges))
	for _, change := range rel.ToolChanges {
		change.Notes = append([]string{}, change.Notes...)
		out = append(out, change)
	}
	return out
}

// joinReleaseMarkdown 作者原文与生成的「工具更新」一节接成一份 Markdown，两段之间空一行。
func joinReleaseMarkdown(author string, generated string) string {
	switch {
	case generated == "":
		return author
	case author == "":
		return generated
	default:
		return author + "\n\n" + generated
	}
}
