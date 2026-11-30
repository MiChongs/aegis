package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	apperrors "aegis/pkg/errors"
)

// 机器人查询永久会员。
//
// 调用方是接入方自己的机器人（群机器人、客服机器人），它手里只有用户报给它的号码或对外 ID，
// 没有用户令牌。凭据仍是应用服务端密钥（X-Aegis-Function-Key），答案只有一个布尔。
//
// 这条路按调用方给出的标识查人，回答的是「这个号码当前是不是永久会员」。
// 号码由用户自己报出，机器人要据此发放权益时，须先自行确认对方确实是这个号码的主人。

// lifetimeLookupKey 机器人传来的用户标识的归类结果
type lifetimeLookupKey struct {
	// PublicID 16 位对外 ID（/me 的 id）；按号码查时为 0
	PublicID int64
	// Number 用户号码（5–12 位，资料页展示的那个）；按对外 ID 查时为 0
	Number int64
}

// parseLifetimeLookupKey 把机器人传来的标识归为对外 ID 或号码。
//
// 两者靠号段区分：对外 ID 落在 [10^15, 2^53−1]，号码最长 12 位，不会进入这个号段。
func parseLifetimeLookupKey(raw string) (lifetimeLookupKey, bool) {
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value <= 0 {
		return lifetimeLookupKey{}, false
	}
	if value >= userPublicIDMin {
		if value > userPublicIDMax {
			return lifetimeLookupKey{}, false
		}
		return lifetimeLookupKey{PublicID: value}, true
	}
	return lifetimeLookupKey{Number: value}, true
}

// userPublicIDMax 对外用户 ID 号段的上界（2^53−1，与迁移 000112 的 CHECK 约束一致）
const userPublicIDMax int64 = 1<<53 - 1

// IsLifetimeMember 按号码或对外 ID 判断用户当前是否为本应用的永久会员。
//
// 查无此人与「不是永久会员」给出同一个 false：机器人只关心能不能认作永久会员，
// 而区分两者等于让任何持有密钥的调用方能逐个探测号码是否有人在用。
func (s *VipService) IsLifetimeMember(ctx context.Context, appID int64, user string) (bool, error) {
	if appID <= 0 {
		return false, apperrors.New(40000, http.StatusBadRequest, "应用ID不能为空")
	}
	key, ok := parseLifetimeLookupKey(user)
	if !ok {
		return false, apperrors.New(40000, http.StatusBadRequest, "user 须为用户号码或 16 位对外 ID")
	}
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
		return false, err
	}
	if userID == 0 {
		return false, nil
	}
	return s.pg.UserHasVipLifetime(ctx, appID, userID)
}
