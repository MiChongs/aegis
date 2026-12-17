package service

import (
	"context"
	"net/http"

	appdomain "aegis/internal/domain/app"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 名称敏感词（docs/account-setup.md「名称敏感词」）。
//
// 执行点：用户自己取名的地方都要过 AppService.CheckName ——
// 密码注册（账号与昵称）、短信建号（昵称）、账号初始化与修改用户名（含实时检查与推荐）、改资料（昵称）。
// 第三方建号带来的昵称命中时不拦登录，只是不采用这个昵称（filterProviderNickname）。
// 管理员改名不受限制。

const (
	// errCodeNameBlocked 用户名或昵称含有应用设定的敏感词
	errCodeNameBlocked = 42269
	// errCodeNameFilterInvalid 敏感词表不合法
	errCodeNameFilterInvalid = 42250
)

// 名称的种类，决定拒绝时的说法。
const (
	nameKindAccount  = "account"
	nameKindNickname = "nickname"
)

// NameFilterView 管理端读写名称敏感词的结果。
type NameFilterView struct {
	Filter   appdomain.NameFilter `json:"filter"`
	MaxWords int                  `json:"maxWords"`
	MaxRunes int                  `json:"maxWordLength"`
}

// NameFilter 应用的名称敏感词。读不到应用时为空表：敏感词表的故障不该挡住注册与改名。
func (s *AppService) NameFilter(ctx context.Context, appID int64) appdomain.NameFilter {
	if s == nil {
		return appdomain.NameFilter{}
	}
	app, err := s.GetApp(ctx, appID)
	if err != nil {
		s.log.Warn("读取名称敏感词失败，放行", zap.Int64("appid", appID), zap.Error(err))
		return appdomain.NameFilter{}
	}
	if app == nil {
		return appdomain.NameFilter{}
	}
	return appdomain.NameFilterFromSettings(app.Settings)
}

// CheckName 名称含敏感词时返回 42269；空名称、没有配置时放行。
func (s *AppService) CheckName(ctx context.Context, appID int64, kind, name string) error {
	if name == "" || s == nil {
		return nil
	}
	if s.NameFilter(ctx, appID).Match(name) == "" {
		return nil
	}
	return nameBlockedError(kind)
}

func nameBlockedError(kind string) *apperrors.AppError {
	message := "用户名包含不允许使用的词语，请换一个"
	if kind == nameKindNickname {
		message = "昵称包含不允许使用的词语，请换一个"
	}
	return apperrors.New(errCodeNameBlocked, http.StatusUnprocessableEntity, message)
}

// filterProviderNickname 第三方资料带来的昵称含敏感词时不采用，返回空串。
func (s *AppService) filterProviderNickname(ctx context.Context, appID int64, nickname string) string {
	if s.CheckName(ctx, appID, nameKindNickname, nickname) != nil {
		return ""
	}
	return nickname
}

// NameFilterView 管理端读名称敏感词。
func (s *AppService) NameFilterView(ctx context.Context, appID int64) (*NameFilterView, error) {
	app, err := s.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, apperrors.New(40470, http.StatusNotFound, "应用不存在")
	}
	return &NameFilterView{
		Filter:   appdomain.NameFilterFromSettings(app.Settings),
		MaxWords: appdomain.NameFilterMaxWords,
		MaxRunes: appdomain.NameFilterMaxWordRunes,
	}, nil
}

// SaveNameFilter 管理端保存名称敏感词。只影响之后的取名与改名，已有的名字不变。
func (s *AppService) SaveNameFilter(ctx context.Context, appID int64, filter appdomain.NameFilter) (*NameFilterView, error) {
	normalized, err := appdomain.NormalizeNameFilter(filter)
	if err != nil {
		return nil, apperrors.New(errCodeNameFilterInvalid, http.StatusBadRequest, err.Error())
	}
	app, err := s.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, apperrors.New(40470, http.StatusNotFound, "应用不存在")
	}
	settings := cloneSettingsMap(app.Settings)
	settings[appdomain.NameFilterSettingsKey] = normalized.ToMap()
	if _, err := s.SaveApp(ctx, appdomain.AppMutation{ID: appID, Settings: settings}); err != nil {
		return nil, err
	}
	return s.NameFilterView(ctx, appID)
}
