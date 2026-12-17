package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	authdomain "aegis/internal/domain/auth"
	userdomain "aegis/internal/domain/user"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"
)

// 修改用户名（docs/account-setup.md「修改用户名」）。
//
// 用户名已经设过的账号，可以在账号安全里自助修改：要核对当前密码，半年只能改一次；改掉的旧用户名保留一个月，
// 期间别人不能注册或改成它，本人可以改回。管理员改名不受半年限制，旧名同样保留一个月。
// 快速登录建的号第一次设用户名走账号初始化（POST /me/account-setup），不算在这里的次数里。

const (
	accountRenameSourceSelf  = "self"
	accountRenameSourceAdmin = "admin"

	// accountRenameCooldown 两次自助改名至少间隔半年
	accountRenameCooldown = 180 * 24 * time.Hour
	// accountRenameReserve 旧用户名保留一个月
	accountRenameReserve = 30 * 24 * time.Hour

	// errCodeAccountRenameCooldown 距上次自助改名不满半年
	errCodeAccountRenameCooldown = 42925
	// errCodeAccountRenameNeedsPassword 没有密码的账号要先设置密码才能改名
	errCodeAccountRenameNeedsPassword = 42249
)

// AccountRenameStatus GET /me/account/rename：现在能不能改、下次什么时候能改。
type AccountRenameStatus struct {
	Account         string                   `json:"account"`
	CanRename       bool                     `json:"canRename"`
	HasPassword     bool                     `json:"hasPassword"`
	LastRenamedAt   *time.Time               `json:"lastRenamedAt,omitempty"`
	NextAvailableAt *time.Time               `json:"nextAvailableAt,omitempty"`
	CooldownDays    int                      `json:"cooldownDays"`
	ReserveDays     int                      `json:"reserveDays"`
	Rules           userdomain.UsernameRules `json:"rules"`
}

// AccountRenameResult POST /me/account/rename 的结果。
type AccountRenameResult struct {
	Account string               `json:"account"`
	Status  *AccountRenameStatus `json:"status"`
}

// accountRenameWindow 按上次自助改名的时刻算下次能改的时刻；没改过返回 nil。纯计算。
func accountRenameWindow(lastRenamedAt *time.Time) *time.Time {
	if lastRenamedAt == nil {
		return nil
	}
	next := lastRenamedAt.Add(accountRenameCooldown)
	return &next
}

// buildAccountRenameStatus 纯计算：冷却期内或没有密码时不能改。
func buildAccountRenameStatus(user *userdomain.User, lastRenamedAt *time.Time, now time.Time) *AccountRenameStatus {
	status := &AccountRenameStatus{
		Account:       user.Account,
		HasPassword:   user.PasswordHash != "",
		LastRenamedAt: lastRenamedAt,
		CooldownDays:  int(accountRenameCooldown / (24 * time.Hour)),
		ReserveDays:   int(accountRenameReserve / (24 * time.Hour)),
		Rules:         userdomain.DefaultUsernameRules(),
	}
	if next := accountRenameWindow(lastRenamedAt); next != nil && now.Before(*next) {
		status.NextAvailableAt = next
	}
	status.CanRename = status.HasPassword && status.NextAvailableAt == nil
	return status
}

// AccountRenameStatusOf 会话用户的改名状态。
func (s *AuthService) AccountRenameStatusOf(ctx context.Context, session *authdomain.Session) (*AccountRenameStatus, error) {
	user, err := s.sessionUser(ctx, session)
	if err != nil {
		return nil, err
	}
	last, err := s.pg.LatestAccountRename(ctx, user.ID, accountRenameSourceSelf)
	if err != nil {
		return nil, err
	}
	return buildAccountRenameStatus(user, last, timeutil.NowUTC()), nil
}

// RenameOwnAccount POST /me/account/rename：核对当前密码后改用户名。
func (s *AuthService) RenameOwnAccount(ctx context.Context, session *authdomain.Session, account, currentPassword string) (*AccountRenameResult, error) {
	user, err := s.sessionUser(ctx, session)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	last, err := s.pg.LatestAccountRename(ctx, user.ID, accountRenameSourceSelf)
	if err != nil {
		return nil, err
	}
	status := buildAccountRenameStatus(user, last, now)
	if !status.HasPassword {
		return nil, apperrors.New(errCodeAccountRenameNeedsPassword, http.StatusUnprocessableEntity, "请先在账号安全中设置密码，再修改用户名")
	}
	if status.NextAvailableAt != nil {
		return nil, apperrors.New(errCodeAccountRenameCooldown, http.StatusTooManyRequests,
			"用户名半年只能修改一次，"+status.NextAvailableAt.In(timeutil.DefaultLocation()).Format("2006 年 1 月 2 日")+"后可再次修改")
	}
	account = strings.TrimSpace(account)
	if err := userdomain.ValidateUsername(account); err != nil {
		return nil, apperrors.New(40005, http.StatusBadRequest, err.Error())
	}
	if account == user.Account {
		return nil, apperrors.New(40005, http.StatusBadRequest, "新用户名与当前用户名相同")
	}
	if err := s.app.CheckName(ctx, user.AppID, nameKindAccount, account); err != nil {
		return nil, err
	}
	if !verifyPassword(user.PasswordHash, currentPassword) {
		return nil, currentPasswordIncorrectError()
	}
	if err := s.ensureUsernameAvailable(ctx, user, account); err != nil {
		return nil, err
	}
	oldAccount := user.Account
	if err := s.recordedRename(ctx, user, account, accountRenameSourceSelf, now); err != nil {
		return nil, err
	}
	user.Account = account
	userID, appID := user.ID, user.AppID
	s.runDetached("account_rename.audit", 3*time.Second, func(actx context.Context) {
		_ = s.pg.InsertLoginAudit(actx, appID, userID, "account_rename", "", "", "", session.DeviceID, "", "success",
			map[string]any{"from": oldAccount, "to": account})
	})
	return &AccountRenameResult{Account: account, Status: buildAccountRenameStatus(user, &now, now)}, nil
}

// recordedRename 改名落库并记录（旧名保留一个月），再刷新各处缓存。
func (s *AuthService) recordedRename(ctx context.Context, user *userdomain.User, account, source string, now time.Time) error {
	err := s.pg.RenameUserAccountRecorded(ctx, user.AppID, user.ID, account, pgrepo.AccountRenameRecord{
		Source:        source,
		OldAccount:    user.Account,
		ReservedUntil: now.Add(accountRenameReserve),
	})
	if err != nil {
		if err == pgrepo.ErrAccountAlreadyExists {
			return apperrors.New(errCodeUsernameTaken, http.StatusConflict, "该用户名已被使用")
		}
		if err == pgrepo.ErrUserNotFound {
			return apperrors.New(40401, http.StatusNotFound, "用户不存在")
		}
		return err
	}
	s.afterAccountRenamed(ctx, user, account)
	return nil
}

// accountReserved 旧用户名还在别人的保留期里时返回 true。exceptUserID 是保留者本人时不算（本人可以改回）。
// 查询出错时放行，与注销保留期的处理一致：不让这张表的故障挡住注册。
func (s *AuthService) accountReserved(ctx context.Context, appID int64, account string, exceptUserID int64) bool {
	account = strings.TrimSpace(account)
	if account == "" {
		return false
	}
	holder, err := s.pg.AccountReservedBy(ctx, appID, account, timeutil.NowUTC())
	if err != nil {
		s.log.Warn("查询用户名保留失败")
		return false
	}
	return holder > 0 && holder != exceptUserID
}

// accountReservedError 注册、改名撞上保留中的旧用户名。
func accountReservedError() *apperrors.AppError {
	return apperrors.New(errCodeUsernameTaken, http.StatusConflict, "该用户名暂不可用")
}
