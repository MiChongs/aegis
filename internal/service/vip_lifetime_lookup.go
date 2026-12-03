package service

import (
	"aegis/internal/domain/usernumber"
	"context"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	apperrors "aegis/pkg/errors"
)

// 机器人查询永久会员。
//
// 调用方是接入方自己的机器人（群机器人、客服机器人），它手里只有用户报给它的号码、对外 ID 或邮箱，
// 没有用户令牌。凭据仍是应用服务端密钥（X-Aegis-Function-Key），应答是「是否永久会员」与「累计被查次数」。
//
// 这条路按调用方给出的标识查人，回答的是「这个标识当前是不是永久会员」。
// 标识由用户自己报出，机器人要据此发放权益时，须先自行确认对方确实是这个标识的主人。

// lifetimeLookupMaxEmailAccounts 一个邮箱最多看几个账号（管理员导入、历史数据会让一个邮箱挂多个账号）
const lifetimeLookupMaxEmailAccounts = 20

// lifetimeLookupKey 机器人传来的用户标识的归类结果，三个字段恰有一个非零
type lifetimeLookupKey struct {
	// PublicID 16 位对外 ID（/me 的 id）
	PublicID int64
	// Number 用户号码（1–12 位数字串，首位可以是 0，资料页展示的那个）
	Number string
	// Email 资料里的邮箱，原样保留大小写（查询时不区分大小写）
	Email string
}

// parseLifetimeLookupKey 把机器人传来的标识归为邮箱、对外 ID 或号码。
//
// 含 @ 的按邮箱处理，须是不带显示名的纯地址；纯数字靠号段区分：
// 对外 ID 落在 [10^15, 2^53−1]，号码最长 12 位，不会进入这个号段。
func parseLifetimeLookupKey(raw string) (lifetimeLookupKey, bool) {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "@") {
		address, err := mail.ParseAddress(raw)
		if err != nil || address.Name != "" || address.Address != raw {
			return lifetimeLookupKey{}, false
		}
		return lifetimeLookupKey{Email: raw}, true
	}
	// 号码最长 12 位，按原样认（「007」不是「7」）
	if usernumber.IsNumberText(raw) {
		return lifetimeLookupKey{Number: raw}, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < userPublicIDMin || value > userPublicIDMax {
		return lifetimeLookupKey{}, false
	}
	return lifetimeLookupKey{PublicID: value}, true
}

// userPublicIDMax 对外用户 ID 号段的上界（2^53−1，与迁移 000112 的 CHECK 约束一致）
const userPublicIDMax int64 = 1<<53 - 1

// LifetimeLookupResult 机器人查询永久会员的结论
type LifetimeLookupResult struct {
	// Lifetime 当前是否为本应用的永久会员；查无此人为 false
	Lifetime bool
	// QueryCount 这个用户累计被查询的次数，含本次；查无此人为 0
	QueryCount int64
}

// LookupLifetimeMember 按号码、对外 ID 或邮箱判断用户当前是否为本应用的永久会员，并记一次查询。
//
// 一个邮箱挂在多个账号上时，只要其中有永久会员就算是，计数记在被选中的那个账号上
// （优先永久会员，其次最早注册的账号）。
func (s *VipService) LookupLifetimeMember(ctx context.Context, appID int64, user string) (LifetimeLookupResult, error) {
	if appID <= 0 {
		return LifetimeLookupResult{}, apperrors.New(40000, http.StatusBadRequest, "应用ID不能为空")
	}
	key, ok := parseLifetimeLookupKey(user)
	if !ok {
		return LifetimeLookupResult{}, apperrors.New(40000, http.StatusBadRequest, "user 须为用户号码、16 位对外 ID 或邮箱")
	}
	var candidates []int64
	switch {
	case key.Email != "":
		ids, err := s.pg.ListUserIDsByProfileEmail(ctx, appID, key.Email, lifetimeLookupMaxEmailAccounts)
		if err != nil {
			return LifetimeLookupResult{}, err
		}
		candidates = ids
	default:
		var (
			userID int64
			err    error
		)
		if key.PublicID > 0 {
			userID, err = s.pg.FindUserIDByPublicID(ctx, appID, key.PublicID)
		} else {
			userID, err = s.pg.FindUserIDByNumber(ctx, appID, key.Number)
		}
		if err != nil {
			return LifetimeLookupResult{}, err
		}
		if userID > 0 {
			candidates = []int64{userID}
		}
	}
	lookup, err := s.pg.RecordVipLifetimeLookup(ctx, appID, candidates)
	if err != nil {
		return LifetimeLookupResult{}, err
	}
	return LifetimeLookupResult{Lifetime: lookup.Lifetime, QueryCount: lookup.QueryCount}, nil
}
