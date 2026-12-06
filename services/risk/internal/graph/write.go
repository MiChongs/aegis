package graph

import (
	"fmt"
	"strings"

	"aegis/services/risk/events"
	"aegis/services/risk/internal/proxyip"
	"aegis/services/risk/netgeo"
)

// 边的 UPSERT：首次见到记 first_seen，之后只推 last_seen 与次数。
// at-least-once 投递下重放会让 count 多加，count 只作参考展示，判定都看 last_seen。
func upsertEdge(b *strings.Builder, edge, src, dst string, ts int64) {
	fmt.Fprintf(b, "UPSERT EDGE ON %s %s -> %s SET first_seen = CASE WHEN first_seen == 0 THEN %d ELSE first_seen END, last_seen = CASE WHEN last_seen < %d THEN %d ELSE last_seen END, count = count + 1;",
		edge, Quote(src), Quote(dst), ts, ts, ts)
}

func upsertVertex(b *strings.Builder, tag, vid string, ts int64, sets ...string) {
	all := append([]string{
		fmt.Sprintf("first_seen = CASE WHEN first_seen == 0 THEN %d ELSE first_seen END", ts),
		fmt.Sprintf("last_seen = CASE WHEN last_seen < %d THEN %d ELSE last_seen END", ts, ts),
	}, sets...)
	fmt.Fprintf(b, "UPSERT VERTEX ON %s %s SET %s;", tag, Quote(vid), strings.Join(all, ", "))
}

func setStr(k, v string) string { return k + " = " + Quote(v) }

// Statements 一个事件对应的图更新（一条 nGQL 里多个分号分隔的语句）
func Statements(e events.Event) string {
	ts := e.TS / 1000
	if ts <= 0 {
		return ""
	}
	var b strings.Builder
	prop := func(k string) string {
		v, _ := e.Props[k].(string)
		return strings.TrimSpace(v)
	}
	identityProvider, identityKey := prop(events.PropIdentityProvider), prop(events.PropIdentityKey)

	// 登录名点只代表账号的用户名，只在事件带着用户 ID 时写（发事件的一方传的是用户名，见 docs/risk-platform.md）。
	// 没有用户 ID 的事件（核对密码、建号之前的评估）里，账号字段是对方输入的字符串：可能打错、根本不存在，
	// 也可能是别人的号码或第三方昵称。拿它建点，号码「1」、QQ 昵称「1」和用户名「1」就成了同一个登录名
	var subject string
	switch {
	case e.UserID > 0:
		subject = UserVID(e.AppID, e.UserID)
		sets := []string{fmt.Sprintf("app_id = %d", e.AppID), fmt.Sprintf("uid = %d", e.UserID)}
		if e.Type == events.TypeDecision && e.Action != "" {
			sets = append(sets, setStr("last_action", e.Action), setStr("risk_level", e.Level))
		}
		// 登录失败不改用户名：旧版主服务发来的账号是对方输入的标识
		if e.Account != "" && e.Type != events.TypeLoginFail {
			sets = append(sets, setStr("name", e.Account))
		}
		switch e.Type {
		case events.TypeAccountBan:
			sets = append(sets, "banned = true", setStr("status", "banned"))
		case events.TypeAccountUnban:
			sets = append(sets, "banned = false", setStr("status", "active"))
		}
		upsertVertex(&b, TagUser, subject, ts, sets...)
		if e.Account != "" {
			acc := AccountVID(e.AppID, e.Account)
			upsertVertex(&b, TagAccount, acc, ts, fmt.Sprintf("app_id = %d", e.AppID), setStr("name", e.Account))
			upsertEdge(&b, EdgeAccountOf, acc, subject, ts)
		}
	case identityProvider != "" && identityKey != "" && e.Type != events.TypeOAuthUnbind:
		// 还没对应账号的第三方身份（首次第三方登录、建号之前的评估）：设备与 IP 连到这个第三方身份上，
		// 建号后「用户 → 绑定 → 第三方身份」把它接到新账号
		subject = identityVertex(&b, identityProvider, identityKey, prop(events.PropIdentityNickname), ts)
	default:
		subject = ""
	}
	// 登录失败：认出的账号不一定是登录的人，设备与 IP 记成 login_failed，不当作「用过」
	usesDevice, usesIP := EdgeUsesDevice, EdgeUsesIP
	if e.Type == events.TypeLoginFail && e.UserID > 0 {
		usesDevice, usesIP = EdgeLoginFailed, EdgeLoginFailed
	}

	if e.DeviceID != "" {
		dv := DeviceVID(e.DeviceID)
		sets := []string{setStr("device_id", e.DeviceID)}
		for _, k := range []string{"platform", "brand", "model"} {
			if v := e.Device[k]; v != "" {
				sets = append(sets, setStr(k, v))
			}
		}
		if e.Device["emulator"] == "true" {
			sets = append(sets, "emulator = true")
		}
		if e.Device["rooted"] == "true" {
			sets = append(sets, "rooted = true")
		}
		upsertVertex(&b, TagDevice, dv, ts, sets...)
		if subject != "" {
			upsertEdge(&b, usesDevice, subject, dv, ts)
		}
	}
	// 代理 / CDN / 内网地址不是用户的出口，不进图（否则会把大量无关用户连在一起）
	if e.IP != "" && !proxyip.IsProxy(e.IP) {
		key := IPKey(e.IP)
		iv := "ip:" + key
		sets := []string{setStr("addr", key)}
		if IsV6Net(key) {
			sets = append(sets, "v6 = true")
		}
		// 属地与 ASN 一律按地址离线查（netgeo），与决策、回灌同一个结果，不取事件里发送方各自查的属地
		info := netgeo.LookupIP(key)
		if info.Country != "" {
			sets = append(sets, setStr("country", info.Country))
		}
		if info.Province != "" {
			sets = append(sets, setStr("province", info.Province))
		}
		if info.City != "" {
			sets = append(sets, setStr("city", info.City))
		}
		if info.ISP != "" {
			sets = append(sets, setStr("isp", info.ISP))
		}
		if info.ASN > 0 {
			sets = append(sets, fmt.Sprintf("asn = %d", info.ASN))
		}
		// 机房出口、大陆接入网的共享出口当场就能认出来；其余共享出口要按用户数统计，由每日回灌更新
		if proxyip.IsHosting(key) {
			sets = append(sets, "hosting = true")
		}
		if proxyip.IsShared(key, 0) {
			sets = append(sets, "shared = true")
		}
		upsertVertex(&b, TagIP, iv, ts, sets...)
		if subject != "" {
			upsertEdge(&b, usesIP, subject, iv, ts)
		}
		if e.IPSubnet != "" { // 大陆接入网没有网段（netclass.Subnet），不挂
			sv := SubnetVID(e.IPSubnet)
			upsertVertex(&b, TagSubnet, sv, ts, setStr("cidr", e.IPSubnet))
			upsertEdge(&b, EdgeInSubnet, iv, sv, ts)
		}
	}
	if e.UserID > 0 && e.Phone != "" {
		pv := PhoneVID(e.Phone)
		upsertVertex(&b, TagPhone, pv, ts, setStr("masked", MaskPhone(e.Phone)), setStr("prefix", e.PhonePrefix))
		upsertEdge(&b, EdgeHasPhone, subject, pv, ts)
	}
	if e.UserID > 0 && e.Email != "" {
		ev := EmailVID(e.Email)
		upsertVertex(&b, TagEmail, ev, ts, setStr("masked", MaskEmail(e.Email)), setStr("domain", e.EmailDomain))
		upsertEdge(&b, EdgeHasEmail, subject, ev, ts)
	}
	// 第三方账号、授权过的应用、通行密钥：事件里只带摘要（events.Digest），与回灌用同一个点
	if e.UserID > 0 {
		if identityProvider != "" && identityKey != "" && e.Type != events.TypeOAuthUnbind {
			iv := identityVertex(&b, identityProvider, identityKey, prop(events.PropIdentityNickname), ts)
			upsertEdge(&b, EdgeBoundIdentity, subject, iv, ts)
		}
		if id := prop(events.PropClientID); id != "" && e.Type == events.TypeOAuth2Authorize {
			cv := ClientVID(id)
			sets := []string{setStr("client_id", id)}
			if n := prop(events.PropClientName); n != "" {
				sets = append(sets, setStr("name", n))
			}
			upsertVertex(&b, TagClient, cv, ts, sets...)
			upsertEdge(&b, EdgeAuthorized, subject, cv, ts)
		}
		if key := prop(events.PropPasskeyKey); key != "" && e.Type == events.TypePasskeyRegister {
			pv := "pk:" + key
			var sets []string
			if n := prop(events.PropPasskeyName); n != "" {
				sets = append(sets, setStr("name", n))
			}
			upsertVertex(&b, TagPasskey, pv, ts, sets...)
			upsertEdge(&b, EdgeHasPasskey, subject, pv, ts)
		}
	}
	if e.UserID > 0 && e.TargetUserID > 0 && e.TargetUserID != e.UserID {
		target := UserVID(e.AppID, e.TargetUserID)
		upsertVertex(&b, TagUser, target, ts, fmt.Sprintf("app_id = %d", e.AppID), fmt.Sprintf("uid = %d", e.TargetUserID))
		edge := EdgeTargets
		if e.Type == events.TypeInviteBind {
			// 邀请绑定事件里 user 是被邀请人、target 是邀请人：边从邀请人指向被邀请人
			edge = EdgeInvited
			upsertEdge(&b, edge, target, subject, ts)
		} else {
			upsertEdge(&b, edge, subject, target, ts)
		}
	}
	return b.String()
}

// identityVertex 写第三方身份点（provider 小写；昵称有就带上），返回点 ID
func identityVertex(b *strings.Builder, provider, key, nickname string, ts int64) string {
	iv := IdentityVIDFromKey(provider, key)
	sets := []string{setStr("provider", strings.ToLower(provider))}
	if nickname != "" {
		sets = append(sets, setStr("nickname", nickname))
	}
	upsertVertex(b, TagIdentity, iv, ts, sets...)
	return iv
}

// Apply 写入一批事件。按语句数分段提交：一次提交的语句太多，Nebula 的执行计划树会超过 512 层直接报错。
func (c *Client) Apply(evs []events.Event) error {
	var b strings.Builder
	n := 0
	flush := func() error {
		if n == 0 {
			return nil
		}
		_, err := c.Exec(b.String())
		b.Reset()
		n = 0
		return err
	}
	for _, e := range evs {
		if e.Shadow {
			continue
		}
		stmts := Statements(e)
		if stmts == "" {
			continue
		}
		k := strings.Count(stmts, ";")
		if n > 0 && n+k > MaxStatements {
			if err := flush(); err != nil {
				return err
			}
		}
		b.WriteString(stmts)
		n += k
	}
	return flush()
}

// SetBanned 标记封禁状态（设备 / IP 进黑名单、账号封禁时）
func (c *Client) SetBanned(vid string, banned bool) error {
	tag := Kind(vid)
	switch tag {
	case TagUser, TagDevice, TagIP:
	default:
		return nil
	}
	_, err := c.Exec(fmt.Sprintf("UPSERT VERTEX ON %s %s SET banned = %t;", tag, Quote(vid), banned))
	return err
}
