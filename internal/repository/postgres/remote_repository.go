package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	remote "aegis/internal/domain/remote"
)

// 远程控制（docs/remote-control.md）：应用配置、被控设备、举报禁令、会话记录。节点、命令与事件在 remote_node_repository.go。
//
// 号码目标的不变式「每个账号至多一台 number_target」由部分唯一索引兜底；会改动它的操作（登记、解绑、
// 设为目标、关掉被远控）先按主人取事务级 advisory lock（多个主人按 ID 升序），再锁设备行，
// 所以同一账号的这些操作互相串行，不会因为加锁顺序不同而死锁。

var (
	// ErrRemoteDeviceConflict 登记时设备的现状与调用方读到的不一致（并发登记、改绑），重读后再判。
	ErrRemoteDeviceConflict = errors.New("remote device changed concurrently")
	// ErrRemoteDeviceNotFound 设备不存在（或不属于这个人）。
	ErrRemoteDeviceNotFound = errors.New("remote device not found")
	// ErrRemoteSessionNotFound 会话不存在。
	ErrRemoteSessionNotFound = errors.New("remote session not found")
	// ErrRemoteNodeNotFound 节点不存在。
	ErrRemoteNodeNotFound = errors.New("remote node not found")
	// ErrRemoteNodeIDTaken 节点编号已被占用。
	ErrRemoteNodeIDTaken = errors.New("remote node id taken")
)

// ════════════════════════════════════════════════════════════
//  应用配置
// ════════════════════════════════════════════════════════════

// GetRemoteConfig 应用的远控配置；没配过时为默认配置、saved=false。库里缺的新项补默认值。
func (r *Repository) GetRemoteConfig(ctx context.Context, appID int64) (remote.Config, bool, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT settings FROM app_remote_configs WHERE appid = $1`, appID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return remote.DefaultConfig(), false, nil
	}
	if err != nil {
		return remote.Config{}, false, err
	}
	var cfg remote.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return remote.Config{}, false, err
	}
	cfg.FillDefaults()
	return cfg, true, nil
}

// SaveRemoteConfig 保存（整份覆盖；部分更新由服务层先合并）。
func (r *Repository) SaveRemoteConfig(ctx context.Context, appID int64, cfg remote.Config, operator string) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO app_remote_configs (appid, settings, updated_by, updated_at) VALUES ($1, $2, $3, NOW())
ON CONFLICT (appid) DO UPDATE SET settings = EXCLUDED.settings, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		appID, raw, operator)
	return err
}

// ════════════════════════════════════════════════════════════
//  用户资料（票据与列表里展示的那几项）
// ════════════════════════════════════════════════════════════

// RemoteUser 远控里展示的一个账号。
type RemoteUser struct {
	ID        int64
	PublicID  int64
	Number    string
	Account   string
	Nickname  string
	RawAvatar string
	Enabled   bool
	CreatedAt time.Time
}

// GetRemoteUsers 一批用户（主键 → 资料），不存在的不出现在结果里。
func (r *Repository) GetRemoteUsers(ctx context.Context, appID int64, ids []int64) (map[int64]RemoteUser, error) {
	out := make(map[int64]RemoteUser, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT u.id, u.public_id, u.number, u.account, COALESCE(p.nickname, ''), COALESCE(p.avatar, ''),
u.enabled, u.created_at
FROM users u LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.appid = $1 AND u.id = ANY($2)`, appID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u RemoteUser
		if err := rows.Scan(&u.ID, &u.PublicID, &u.Number, &u.Account, &u.Nickname, &u.RawAvatar, &u.Enabled, &u.CreatedAt); err != nil {
			return nil, err
		}
		out[u.ID] = u
	}
	return out, rows.Err()
}

// ════════════════════════════════════════════════════════════
//  设备
// ════════════════════════════════════════════════════════════

const remoteDeviceColumns = `d.id, d.appid, d.device_id, d.remote_id, d.owner_user_id, d.number_target, d.name, d.name_custom,
d.platform, d.os, d.os_version, d.app_version, d.engine_version, d.pk, d.pk_hash, d.pk_changed_at, d.capabilities, d.settings,
d.registered_ip, d.registered_at, d.last_register_at, d.presence_online, d.presence_node, d.presence_at, d.last_ip, d.nat_type,
d.last_seen_at, n.last_heartbeat_at, d.banned_until, d.ban_reason, d.banned_by, d.created_at, d.updated_at`

// remoteDeviceFrom 设备连上报告它在线的那个会合节点（在线判定要看节点还活着）。
const remoteDeviceFrom = ` FROM remote_devices d LEFT JOIN remote_nodes n ON n.node_id = d.presence_node AND n.enabled `

func scanRemoteDevice(row pgx.Row) (*remote.Device, error) {
	var d remote.Device
	var caps, settings []byte
	if err := row.Scan(&d.ID, &d.AppID, &d.DeviceID, &d.RemoteID, &d.OwnerUserID, &d.NumberTarget, &d.Name, &d.NameCustom,
		&d.Platform, &d.OS, &d.OSVersion, &d.AppVersion, &d.EngineVersion, &d.PK, &d.PKHash, &d.PKChangedAt, &caps, &settings,
		&d.RegisteredIP, &d.RegisteredAt, &d.LastRegister, &d.Presence, &d.PresenceNode, &d.PresenceAt, &d.LastIP, &d.NATType,
		&d.LastSeenAt, &d.NodeBeatAt, &d.BannedUntil, &d.BanReason, &d.BannedBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, err
	}
	d.Capabilities = map[string]any{}
	_ = json.Unmarshal(caps, &d.Capabilities)
	d.Settings = remote.DefaultDeviceSettings()
	_ = json.Unmarshal(settings, &d.Settings)
	if d.Settings.Permissions == nil {
		d.Settings.Permissions = []string{}
	}
	d.Settings.NumberTarget = d.NumberTarget
	return &d, nil
}

func (r *Repository) remoteDevice(ctx context.Context, q pgxQuerier, where string, args ...any) (*remote.Device, error) {
	d, err := scanRemoteDevice(q.QueryRow(ctx, `SELECT `+remoteDeviceColumns+remoteDeviceFrom+`WHERE `+where, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

// GetRemoteDeviceByDeviceID 按设备号取设备；没有时为 nil。
func (r *Repository) GetRemoteDeviceByDeviceID(ctx context.Context, appID int64, deviceID string) (*remote.Device, error) {
	return r.remoteDevice(ctx, r.pool, `d.appid = $1 AND d.device_id = $2`, appID, deviceID)
}

// GetRemoteDeviceByRemoteID 按设备码取设备；没有时为 nil。
func (r *Repository) GetRemoteDeviceByRemoteID(ctx context.Context, appID int64, remoteID string) (*remote.Device, error) {
	return r.remoteDevice(ctx, r.pool, `d.appid = $1 AND d.remote_id = $2`, appID, remoteID)
}

// GetRemoteDevice 按主键取设备；没有时为 nil。
func (r *Repository) GetRemoteDevice(ctx context.Context, appID, id int64) (*remote.Device, error) {
	return r.remoteDevice(ctx, r.pool, `d.appid = $1 AND d.id = $2`, appID, id)
}

// ListRemoteDevicesByOwner 一个账号的全部设备，最近在线的在前。
func (r *Repository) ListRemoteDevicesByOwner(ctx context.Context, appID, ownerID int64) ([]remote.Device, error) {
	return r.listRemoteDevices(ctx, r.pool, `d.appid = $1 AND d.owner_user_id = $2 ORDER BY d.last_seen_at DESC NULLS LAST, d.id DESC`,
		appID, ownerID)
}

func (r *Repository) listRemoteDevices(ctx context.Context, q pgxQuerier, where string, args ...any) ([]remote.Device, error) {
	rows, err := q.Query(ctx, `SELECT `+remoteDeviceColumns+remoteDeviceFrom+`WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Device{}
	for rows.Next() {
		d, err := scanRemoteDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// lockRemoteOwners 按主人取事务级 advisory lock（升序，去重、跳过 0）。
func lockRemoteOwners(ctx context.Context, tx pgx.Tx, appID int64, owners ...int64) error {
	ids := make([]int64, 0, len(owners))
	seen := map[int64]bool{}
	for _, id := range owners {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
			"aegis.remote.owner:"+strconv.FormatInt(appID, 10)+":"+strconv.FormatInt(id, 10)); err != nil {
			return err
		}
	}
	return nil
}

func ownerOf(d *remote.Device) int64 {
	if d == nil || d.OwnerUserID == nil {
		return 0
	}
	return *d.OwnerUserID
}

// RemoteDeviceTouch 号码目标被连带改动的设备（推 remote.devices 用）。
type RemoteDeviceTouch struct {
	OwnerUserID int64
	DeviceID    string
}

// ownedDevicesTx 锁内读一个主人的设备（选接任者用）。
func ownedDevicesTx(ctx context.Context, tx pgx.Tx, appID, ownerID int64, now time.Time) ([]remote.Device, []remote.OwnedDevice, error) {
	rows, err := tx.Query(ctx, `SELECT `+remoteDeviceColumns+remoteDeviceFrom+`WHERE d.appid = $1 AND d.owner_user_id = $2 ORDER BY d.id`,
		appID, ownerID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var devices []remote.Device
	var owned []remote.OwnedDevice
	for rows.Next() {
		d, err := scanRemoteDevice(rows)
		if err != nil {
			return nil, nil, err
		}
		devices = append(devices, *d)
		owned = append(owned, remote.OwnedDevice{ID: d.ID, Enabled: d.Settings.Enabled, NumberTarget: d.NumberTarget,
			Online: d.Online(now), LastSeenAt: d.LastSeenAt})
	}
	return devices, owned, rows.Err()
}

// handOverNumberTargetTx 号码目标离开（解绑、改绑、关掉被远控）后，从这个主人剩下的设备里选一台接任。
func handOverNumberTargetTx(ctx context.Context, tx pgx.Tx, appID, ownerID, leavingID int64, now time.Time) (*RemoteDeviceTouch, error) {
	devices, owned, err := ownedDevicesTx(ctx, tx, appID, ownerID, now)
	if err != nil {
		return nil, err
	}
	for _, d := range owned {
		if d.NumberTarget && d.ID != leavingID {
			return nil, nil // 已经有别的目标（不该发生，保持现状）
		}
	}
	next := remote.Successor(owned, leavingID)
	if next == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE remote_devices SET number_target = TRUE, updated_at = $3 WHERE appid = $1 AND id = $2`,
		appID, next, now); err != nil {
		return nil, err
	}
	for _, d := range devices {
		if d.ID == next {
			return &RemoteDeviceTouch{OwnerUserID: ownerID, DeviceID: d.DeviceID}, nil
		}
	}
	return nil, nil
}

// RemoteDeviceExpect 登记时调用方读到的现状（乐观校验，不一致回 ErrRemoteDeviceConflict）。
type RemoteDeviceExpect struct {
	ID     int64
	PKHash string
	Owner  int64
}

// RemoteDeviceRegistration 一次登记（4.1）。是否允许换钥、改绑由服务层判定，这里照做并维护号码目标。
type RemoteDeviceRegistration struct {
	AppID    int64
	DeviceID string
	Now      time.Time
	// Expect 为 nil 表示调用方认为还没有这台设备。
	Expect *RemoteDeviceExpect
	// Owner 登记后的主人（0 = 无主）。
	Owner         int64
	Name          string
	Platform      string
	OS            string
	OSVersion     string
	AppVersion    string
	EngineVersion string
	PK            string
	PKHash        string
	Capabilities  map[string]any
	Settings      remote.DeviceSettings
	// NumberTarget 请求里的 numberTarget；nil 表示没带（保留原值，账号的第一台默认为真）。
	NumberTarget *bool
	IP           string
}

// RemoteDeviceRegisterResult 登记结果。
type RemoteDeviceRegisterResult struct {
	Device        remote.Device
	Created       bool
	PKChanged     bool
	PreviousOwner int64
	// Touched 号码目标被连带改动的其他设备。
	Touched []RemoteDeviceTouch
}

// RegisterRemoteDevice 登记或刷新一台设备：新设备随机分配设备码，已有设备更新资料、公钥、设置与主人，并维护号码目标。
func (r *Repository) RegisterRemoteDevice(ctx context.Context, reg RemoteDeviceRegistration) (*RemoteDeviceRegisterResult, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	prevOwner := int64(0)
	if reg.Expect != nil {
		prevOwner = reg.Expect.Owner
	}
	if err := lockRemoteOwners(ctx, tx, reg.AppID, prevOwner, reg.Owner); err != nil {
		return nil, err
	}
	current, err := scanRemoteDevice(tx.QueryRow(ctx, `SELECT `+remoteDeviceColumns+remoteDeviceFrom+
		`WHERE d.appid = $1 AND d.device_id = $2 FOR UPDATE OF d`, reg.AppID, reg.DeviceID))
	if errors.Is(err, pgx.ErrNoRows) {
		current = nil
	} else if err != nil {
		return nil, err
	}
	switch {
	case reg.Expect == nil && current != nil,
		reg.Expect != nil && current == nil,
		reg.Expect != nil && (current.ID != reg.Expect.ID || current.PKHash != reg.Expect.PKHash || ownerOf(current) != reg.Expect.Owner):
		return nil, ErrRemoteDeviceConflict
	}

	result := &RemoteDeviceRegisterResult{}
	ownerChanged := prevOwner != reg.Owner
	if ownerChanged {
		result.PreviousOwner = prevOwner
	}
	prevTarget := current != nil && current.NumberTarget

	// 这台设备的号码目标
	flag := false
	if reg.Owner > 0 {
		switch {
		case reg.NumberTarget != nil:
			flag = *reg.NumberTarget
		case !ownerChanged:
			flag = prevTarget
		default:
			var others int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM remote_devices WHERE appid = $1 AND owner_user_id = $2 AND device_id <> $3`,
				reg.AppID, reg.Owner, reg.DeviceID).Scan(&others); err != nil {
				return nil, err
			}
			flag = others == 0 // 账号的第一台登记设备默认为真
		}
		if !reg.Settings.Enabled {
			flag = false // 关掉被远控的设备不做号码目标
		}
	}
	if flag {
		rows, err := tx.Query(ctx, `UPDATE remote_devices SET number_target = FALSE, updated_at = $4
WHERE appid = $1 AND owner_user_id = $2 AND device_id <> $3 AND number_target RETURNING device_id`, reg.AppID, reg.Owner, reg.DeviceID, reg.Now)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			result.Touched = append(result.Touched, RemoteDeviceTouch{OwnerUserID: reg.Owner, DeviceID: id})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	caps, err := json.Marshal(remote.CleanCapabilities(reg.Capabilities))
	if err != nil {
		return nil, err
	}
	settings := reg.Settings
	settings.NumberTarget = flag
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var owner *int64
	if reg.Owner > 0 {
		owner = &reg.Owner
	}

	var id int64
	if current == nil {
		for attempt := 0; ; attempt++ {
			code, err := remote.GenerateRemoteID()
			if err != nil {
				return nil, err
			}
			sp, err := tx.Begin(ctx)
			if err != nil {
				return nil, err
			}
			err = sp.QueryRow(ctx, `INSERT INTO remote_devices (appid, device_id, remote_id, owner_user_id, number_target, name, platform,
os, os_version, app_version, engine_version, pk, pk_hash, capabilities, settings, registered_ip, registered_at, last_register_at,
created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$17,$17,$17) RETURNING id`,
				reg.AppID, reg.DeviceID, code, owner, flag, reg.Name, reg.Platform, reg.OS, reg.OSVersion, reg.AppVersion, reg.EngineVersion,
				reg.PK, reg.PKHash, caps, settingsJSON, reg.IP, reg.Now).Scan(&id)
			if err == nil {
				if err := sp.Commit(ctx); err != nil {
					return nil, err
				}
				break
			}
			_ = sp.Rollback(ctx)
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				if pgErr.ConstraintName == "uq_remote_devices_app_remote_id" && attempt < 20 {
					continue // 设备码撞了，换一个
				}
				return nil, ErrRemoteDeviceConflict // 同一设备号并发首次登记
			}
			return nil, err
		}
		result.Created = true
	} else {
		id = current.ID
		result.PKChanged = current.PKHash != reg.PKHash
		name := reg.Name
		if current.NameCustom || name == "" {
			name = current.Name
		}
		if _, err := tx.Exec(ctx, `UPDATE remote_devices SET owner_user_id = $3, number_target = $4, name = $5, platform = $6, os = $7,
os_version = $8, app_version = $9, engine_version = $10, pk = $11, pk_hash = $12::text,
pk_changed_at = CASE WHEN pk_hash <> $12::text THEN $17 ELSE pk_changed_at END,
capabilities = $13, settings = $14, registered_ip = $15, last_register_at = $17, updated_at = $17,
name_custom = CASE WHEN $16 THEN FALSE ELSE name_custom END
WHERE appid = $1 AND id = $2`,
			reg.AppID, id, owner, flag, name, reg.Platform, reg.OS, reg.OSVersion, reg.AppVersion, reg.EngineVersion, reg.PK, reg.PKHash,
			caps, settingsJSON, reg.IP, ownerChanged, reg.Now); err != nil {
			return nil, err
		}
	}

	// 原主人失去了号码目标：改绑走了，或这台关掉了被远控
	if prevOwner > 0 && prevTarget && (ownerChanged || !reg.Settings.Enabled) {
		touch, err := handOverNumberTargetTx(ctx, tx, reg.AppID, prevOwner, id, reg.Now)
		if err != nil {
			return nil, err
		}
		if touch != nil {
			result.Touched = append(result.Touched, *touch)
		}
	}

	device, err := scanRemoteDevice(tx.QueryRow(ctx, `SELECT `+remoteDeviceColumns+remoteDeviceFrom+`WHERE d.appid = $1 AND d.id = $2`,
		reg.AppID, id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	result.Device = *device
	return result, nil
}

// RenameRemoteDevice 主人给设备改名（之后登记不再用客户端上报的名字覆盖）。
func (r *Repository) RenameRemoteDevice(ctx context.Context, appID, ownerID int64, deviceID, name string, now time.Time) (*remote.Device, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE remote_devices SET name = $4, name_custom = TRUE, updated_at = $5
WHERE appid = $1 AND owner_user_id = $2 AND device_id = $3`, appID, ownerID, deviceID, name, now)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrRemoteDeviceNotFound
	}
	return r.GetRemoteDeviceByDeviceID(ctx, appID, deviceID)
}

// UnbindRemoteDevice 解绑：设备变成无主（仍可凭设备码 + 密码被连），号码目标交给同账号的另一台。
// requireOwner 为 0 时不校验主人（管理端）。返回原主人与接任的设备。
func (r *Repository) UnbindRemoteDevice(ctx context.Context, appID int64, deviceID string, requireOwner int64, now time.Time) (int64, *RemoteDeviceTouch, error) {
	device, err := r.GetRemoteDeviceByDeviceID(ctx, appID, deviceID)
	if err != nil {
		return 0, nil, err
	}
	if device == nil || !device.Owned() || (requireOwner > 0 && !device.OwnedBy(requireOwner)) {
		return 0, nil, ErrRemoteDeviceNotFound
	}
	owner := *device.OwnerUserID
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockRemoteOwners(ctx, tx, appID, owner); err != nil {
		return 0, nil, err
	}
	var wasTarget bool
	err = tx.QueryRow(ctx, `UPDATE remote_devices d SET owner_user_id = NULL, number_target = FALSE, updated_at = $4
FROM (SELECT id, number_target FROM remote_devices WHERE appid = $1 AND device_id = $2 AND owner_user_id = $3 FOR UPDATE) old
WHERE d.id = old.id RETURNING old.number_target`, appID, deviceID, owner, now).Scan(&wasTarget)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, ErrRemoteDeviceNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	var touch *RemoteDeviceTouch
	if wasTarget {
		if touch, err = handOverNumberTargetTx(ctx, tx, appID, owner, device.ID, now); err != nil {
			return 0, nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, nil, err
	}
	return owner, touch, nil
}

// SetRemoteNumberTarget 把主人的一台设备设为号码连接的目标，同账号其余设备置假。返回被置假的设备号。
func (r *Repository) SetRemoteNumberTarget(ctx context.Context, appID, ownerID int64, deviceID string, now time.Time) ([]string, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := lockRemoteOwners(ctx, tx, appID, ownerID); err != nil {
		return nil, err
	}
	var id int64
	var already bool
	err = tx.QueryRow(ctx, `SELECT id, number_target FROM remote_devices WHERE appid = $1 AND owner_user_id = $2 AND device_id = $3 FOR UPDATE`,
		appID, ownerID, deviceID).Scan(&id, &already)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	cleared := []string{}
	if !already {
		rows, err := tx.Query(ctx, `UPDATE remote_devices SET number_target = FALSE, updated_at = $4
WHERE appid = $1 AND owner_user_id = $2 AND id <> $3 AND number_target RETURNING device_id`, appID, ownerID, id, now)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var other string
			if err := rows.Scan(&other); err != nil {
				rows.Close()
				return nil, err
			}
			cleared = append(cleared, other)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE remote_devices SET number_target = TRUE, updated_at = $3 WHERE appid = $1 AND id = $2`,
			appID, id, now); err != nil {
			return nil, err
		}
	}
	return cleared, tx.Commit(ctx)
}

// BanRemoteDevice 封禁（until 非空）或解封（until 为空）设备码。返回设备。
func (r *Repository) BanRemoteDevice(ctx context.Context, appID int64, remoteID string, until *time.Time, reason, operator string, now time.Time) (*remote.Device, error) {
	if until == nil {
		reason, operator = "", ""
	}
	tag, err := r.pool.Exec(ctx, `UPDATE remote_devices SET banned_until = $3, ban_reason = $4, banned_by = $5, updated_at = $6
WHERE appid = $1 AND remote_id = $2`, appID, remoteID, until, reason, operator, now)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrRemoteDeviceNotFound
	}
	return r.GetRemoteDeviceByRemoteID(ctx, appID, remoteID)
}

// ActiveRemoteBans 应用里此刻仍在封禁期的设备码（节点重启后补发 block 命令用）。
func (r *Repository) ActiveRemoteBans(ctx context.Context, appID int64, now time.Time) ([]remote.Device, error) {
	return r.listRemoteDevices(ctx, r.pool, `d.appid = $1 AND d.banned_until > $2 ORDER BY d.id LIMIT 5000`, appID, now)
}

// RemoteDeviceQuery 管理端设备列表的筛选。
type RemoteDeviceQuery struct {
	AppID    int64
	Keyword  string
	OwnerID  int64
	Online   *bool
	Banned   *bool
	Platform string
	Now      time.Time
	Limit    int
	Offset   int
}

// ListRemoteDevicesAdmin 管理端设备列表：关键字匹配设备码、设备号、名称、主人的号码或对外 ID。
func (r *Repository) ListRemoteDevicesAdmin(ctx context.Context, q RemoteDeviceQuery) ([]remote.Device, int64, error) {
	where := []string{"d.appid = $1"}
	args := []any{q.AppID}
	add := func(clause string, arg any) {
		args = append(args, arg)
		where = append(where, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(args))))
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		// 数字形态（去掉空格与连字符）比设备码、主人的号码与对外 ID；原文比设备号与名称
		args = append(args, strings.NewReplacer(" ", "", "-", "").Replace(kw), kw, "%"+escapeLike(kw)+"%")
		digits, text, like := "$"+strconv.Itoa(len(args)-2)+"::text", "$"+strconv.Itoa(len(args)-1)+"::text", "$"+strconv.Itoa(len(args))+"::text"
		where = append(where, `(d.remote_id = `+digits+` OR d.device_id = `+text+` OR d.name ILIKE `+like+` OR d.owner_user_id IN (
SELECT u.id FROM users u WHERE u.appid = d.appid AND (u.number::text = `+digits+` OR u.public_id::text = `+digits+`)))`)
	}
	if q.OwnerID > 0 {
		add("d.owner_user_id = ?", q.OwnerID)
	}
	if q.Platform != "" {
		add("d.platform = ?", q.Platform)
	}
	if q.Online != nil {
		args = append(args, q.Now.Add(-remote.PresenceFreshFor))
		clause := "(d.presence_online AND n.last_heartbeat_at > $" + strconv.Itoa(len(args)) + ")"
		if !*q.Online {
			clause = "NOT COALESCE(" + clause + ", FALSE)"
		}
		where = append(where, clause)
	}
	if q.Banned != nil {
		args = append(args, q.Now)
		clause := "d.banned_until > $" + strconv.Itoa(len(args))
		if !*q.Banned {
			clause = "(d.banned_until IS NULL OR NOT " + clause + ")"
		}
		where = append(where, clause)
	}
	clause := strings.Join(where, " AND ")
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+remoteDeviceFrom+`WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, q.Limit, q.Offset)
	items, err := r.listRemoteDevices(ctx, r.pool, clause+fmt.Sprintf(` ORDER BY d.last_seen_at DESC NULLS LAST, d.id DESC LIMIT $%d OFFSET $%d`,
		len(args)-1, len(args)), args...)
	return items, total, err
}

// ════════════════════════════════════════════════════════════
//  举报禁令
// ════════════════════════════════════════════════════════════

const remoteBlockColumns = `b.id, b.appid, b.controller_user_id, b.target_device_pk, COALESCE(d.remote_id, ''), COALESCE(b.sid::text, ''),
b.reason, b.detail, b.ticket_no, b.created_by, b.expires_at, b.created_at`

func scanRemoteBlock(row pgx.Row) (*remote.Block, error) {
	var b remote.Block
	if err := row.Scan(&b.ID, &b.AppID, &b.ControllerUserID, &b.TargetDevicePK, &b.TargetRemoteID, &b.SID, &b.Reason, &b.Detail,
		&b.TicketNo, &b.CreatedBy, &b.ExpiresAt, &b.CreatedAt); err != nil {
		return nil, err
	}
	return &b, nil
}

// UpsertRemoteBlock 禁止一个控制者连一台设备到 expires_at（已有禁令时取更晚的到期时间）。
func (r *Repository) UpsertRemoteBlock(ctx context.Context, b remote.Block) (*remote.Block, error) {
	var sid any
	if parsed, err := uuid.Parse(b.SID); err == nil {
		sid = parsed
	}
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO remote_blocks (appid, controller_user_id, target_device_pk, sid, reason, detail, ticket_no,
created_by, expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (appid, controller_user_id, target_device_pk) DO UPDATE SET expires_at = GREATEST(remote_blocks.expires_at, EXCLUDED.expires_at),
sid = EXCLUDED.sid, reason = EXCLUDED.reason, detail = EXCLUDED.detail, ticket_no = EXCLUDED.ticket_no, created_by = EXCLUDED.created_by,
created_at = NOW()
RETURNING id`, b.AppID, b.ControllerUserID, b.TargetDevicePK, sid, b.Reason, b.Detail, b.TicketNo, b.CreatedBy, b.ExpiresAt).Scan(&id); err != nil {
		return nil, err
	}
	return scanRemoteBlock(r.pool.QueryRow(ctx, `SELECT `+remoteBlockColumns+` FROM remote_blocks b
LEFT JOIN remote_devices d ON d.id = b.target_device_pk WHERE b.id = $1`, id))
}

// ActiveRemoteBlock 这个控制者此刻是否被禁止连这台设备；没有时为 nil。
func (r *Repository) ActiveRemoteBlock(ctx context.Context, appID, controllerID, devicePK int64, now time.Time) (*remote.Block, error) {
	b, err := scanRemoteBlock(r.pool.QueryRow(ctx, `SELECT `+remoteBlockColumns+` FROM remote_blocks b
LEFT JOIN remote_devices d ON d.id = b.target_device_pk
WHERE b.appid = $1 AND b.controller_user_id = $2 AND b.target_device_pk = $3 AND b.expires_at > $4`, appID, controllerID, devicePK, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// ListRemoteBlocks 管理端：仍有效的禁令，最近的在前。
func (r *Repository) ListRemoteBlocks(ctx context.Context, appID int64, now time.Time, limit, offset int) ([]remote.Block, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM remote_blocks WHERE appid = $1 AND expires_at > $2`, appID, now).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT `+remoteBlockColumns+` FROM remote_blocks b LEFT JOIN remote_devices d ON d.id = b.target_device_pk
WHERE b.appid = $1 AND b.expires_at > $2 ORDER BY b.created_at DESC, b.id DESC LIMIT $3 OFFSET $4`, appID, now, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []remote.Block{}
	for rows.Next() {
		b, err := scanRemoteBlock(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *b)
	}
	return out, total, rows.Err()
}

// DeleteRemoteBlock 管理端提前解除一条禁令。
func (r *Repository) DeleteRemoteBlock(ctx context.Context, appID, id int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM remote_blocks WHERE appid = $1 AND id = $2`, appID, id)
	return tag.RowsAffected() > 0, err
}

// ════════════════════════════════════════════════════════════
//  会话
// ════════════════════════════════════════════════════════════

const remoteSessionColumns = `s.id, s.appid, s.sid::text, s.controller_user_id, s.controller_device_id, s.controller_remote_id, s.target_device_pk,
s.target_device_id, s.target_remote_id, s.target_owner_user_id, s.target_by, s.target_name, s.same_account, s.passwordless, s.route, s.kind,
s.permissions, s.relay_node, s.relay_kbps, s.controller_ip, s.controller_location, s.target_ip, s.target_location, s.state,
s.ticket_expires_at, s.started_at, s.ended_at, s.ended_by, s.end_reason, s.path, s.auth_failures, s.punch_count, s.last_punch_result,
s.nat_controller, s.nat_target, s.relay_used_node, s.relay_via, s.relay_pairs_open, s.relay_bytes_up, s.relay_bytes_down,
s.relay_pairs, s.last_relay_at, s.last_event_at, s.controller_report, s.target_report, s.abuse_ticket_no,
s.abuse_reported_at, s.created_at`

func scanRemoteSession(row pgx.Row) (*remote.Session, error) {
	var s remote.Session
	var perms, pairs, controllerReport, targetReport []byte
	if err := row.Scan(&s.ID, &s.AppID, &s.SID, &s.ControllerUserID, &s.ControllerDeviceID, &s.ControllerRemoteID, &s.TargetDevicePK,
		&s.TargetDeviceID, &s.TargetRemoteID, &s.TargetOwnerUserID, &s.TargetBy, &s.TargetName, &s.SameAccount, &s.Passwordless, &s.Route,
		&s.Kind, &perms, &s.RelayNode, &s.RelayKbps, &s.ControllerIP, &s.ControllerLocation, &s.TargetIP, &s.TargetLocation, &s.State,
		&s.TicketExpiresAt, &s.StartedAt, &s.EndedAt, &s.EndedBy, &s.EndReason, &s.Path, &s.AuthFailures, &s.PunchCount,
		&s.LastPunchResult, &s.NATController, &s.NATTarget, &s.RelayUsedNode, &s.RelayVia, &s.RelayPairsOpen, &s.RelayBytesUp,
		&s.RelayBytesDown, &pairs, &s.LastRelayAt, &s.LastEventAt, &controllerReport, &targetReport,
		&s.AbuseTicketNo, &s.AbuseReportedAt, &s.CreatedAt); err != nil {
		return nil, err
	}
	s.Permissions = []string{}
	_ = json.Unmarshal(perms, &s.Permissions)
	s.RelayPairs = map[string]remote.RelayPair{}
	_ = json.Unmarshal(pairs, &s.RelayPairs)
	if len(controllerReport) > 0 {
		s.ControllerReport = &remote.Report{}
		_ = json.Unmarshal(controllerReport, s.ControllerReport)
	}
	if len(targetReport) > 0 {
		s.TargetReport = &remote.Report{}
		_ = json.Unmarshal(targetReport, s.TargetReport)
	}
	return &s, nil
}

// CreateRemoteSession 签票时建会话。
func (r *Repository) CreateRemoteSession(ctx context.Context, s remote.Session) error {
	perms, err := json.Marshal(s.Permissions)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO remote_sessions (appid, sid, controller_user_id, controller_device_id, controller_remote_id,
target_device_pk, target_device_id, target_remote_id, target_owner_user_id, target_by, target_name, same_account, passwordless, route, kind,
permissions, relay_node, relay_kbps, controller_ip, controller_location, target_ip, target_location, state, ticket_expires_at, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,'issued',$23,$24)`,
		s.AppID, s.SID, s.ControllerUserID, s.ControllerDeviceID, s.ControllerRemoteID, s.TargetDevicePK, s.TargetDeviceID, s.TargetRemoteID,
		s.TargetOwnerUserID, s.TargetBy, s.TargetName, s.SameAccount, s.Passwordless, s.Route, s.Kind, perms, s.RelayNode, s.RelayKbps,
		s.ControllerIP, s.ControllerLocation, s.TargetIP, s.TargetLocation, s.TicketExpiresAt, s.CreatedAt)
	return err
}

// GetRemoteSession 按会话号取；不存在时 ErrRemoteSessionNotFound。
func (r *Repository) GetRemoteSession(ctx context.Context, appID int64, sid string) (*remote.Session, error) {
	if _, err := uuid.Parse(sid); err != nil {
		return nil, ErrRemoteSessionNotFound
	}
	s, err := scanRemoteSession(r.pool.QueryRow(ctx, `SELECT `+remoteSessionColumns+` FROM remote_sessions s WHERE s.appid = $1 AND s.sid = $2`,
		appID, sid))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteSessionNotFound
	}
	return s, err
}

// RemoteAuthFailures 这个控制者对这台设备从 since 起累计的密码错误次数（双方报告取大的那个）。
func (r *Repository) RemoteAuthFailures(ctx context.Context, appID, controllerID, devicePK int64, since time.Time) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COALESCE(SUM(auth_failures), 0) FROM remote_sessions
WHERE controller_user_id = $2 AND target_device_pk = $3 AND appid = $1 AND created_at >= $4`, appID, controllerID, devicePK, since).Scan(&n)
	return n, err
}

// RemoteSessionChange 报告、事件或断开之后会话的变化（推 remote.session 用）。
type RemoteSessionChange struct {
	Session remote.Session
	Started bool
	Ended   bool
}

// ApplyRemoteSessionReport 记一方的会话报告：报告优先于事件与推断（开始取报告里最早的，结束取最晚的）。
func (r *Repository) ApplyRemoteSessionReport(ctx context.Context, appID int64, sid, role string, report remote.Report) (*RemoteSessionChange, error) {
	if _, err := uuid.Parse(sid); err != nil {
		return nil, ErrRemoteSessionNotFound
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	s, err := scanRemoteSession(tx.QueryRow(ctx, `SELECT `+remoteSessionColumns+` FROM remote_sessions s WHERE s.appid = $1 AND s.sid = $2 FOR UPDATE`,
		appID, sid))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteSessionNotFound
	}
	if err != nil {
		return nil, err
	}
	before := s.State
	if role == remote.RoleController {
		s.ControllerReport = &report
	} else {
		s.TargetReport = &report
	}
	var starts, ends []time.Time
	path, reason, failures := "", "", 0
	for _, rep := range []*remote.Report{s.ControllerReport, s.TargetReport} {
		if rep == nil {
			continue
		}
		if rep.StartedAt != nil {
			starts = append(starts, *rep.StartedAt)
		}
		if rep.EndedAt != nil {
			ends = append(ends, *rep.EndedAt)
		}
		if path == "" {
			path = rep.Path
		}
		if reason == "" {
			reason = rep.EndReason
		}
		if rep.AuthFailures > failures {
			failures = rep.AuthFailures
		}
	}
	if len(starts) > 0 {
		earliest := starts[0]
		for _, t := range starts[1:] {
			if t.Before(earliest) {
				earliest = t
			}
		}
		s.StartedAt = &earliest
	}
	if len(ends) > 0 {
		last := ends[0]
		for _, t := range ends[1:] {
			if t.After(last) {
				last = t
			}
		}
		s.EndedAt = &last
		s.State = remote.SessionEnded
		s.EndedBy = remote.EndedByReport
		if reason != "" {
			s.EndReason = reason
		}
	} else if s.State == remote.SessionIssued && s.StartedAt != nil {
		s.State = remote.SessionActive
	}
	if path != "" {
		s.Path = path
	}
	s.AuthFailures = failures
	controllerJSON, err := json.Marshal(s.ControllerReport)
	if err != nil {
		return nil, err
	}
	targetJSON, err := json.Marshal(s.TargetReport)
	if err != nil {
		return nil, err
	}
	if s.ControllerReport == nil {
		controllerJSON = nil
	}
	if s.TargetReport == nil {
		targetJSON = nil
	}
	if _, err := tx.Exec(ctx, `UPDATE remote_sessions SET controller_report = $3, target_report = $4, started_at = $5, ended_at = $6,
state = $7, ended_by = $8, end_reason = $9, path = $10, auth_failures = $11 WHERE appid = $1 AND id = $2`,
		appID, s.ID, controllerJSON, targetJSON, s.StartedAt, s.EndedAt, s.State, s.EndedBy, s.EndReason, s.Path, s.AuthFailures); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &RemoteSessionChange{Session: *s, Started: before == remote.SessionIssued && s.State != remote.SessionIssued,
		Ended: before != remote.SessionEnded && s.State == remote.SessionEnded}, nil
}

// EndRemoteSession 结束一个还没结束的会话（管理端断开、举报、封禁、推断）。已结束的不动，changed=false。
func (r *Repository) EndRemoteSession(ctx context.Context, appID int64, sid, endedBy, reason string, at time.Time) (*remote.Session, bool, error) {
	if _, err := uuid.Parse(sid); err != nil {
		return nil, false, ErrRemoteSessionNotFound
	}
	s, err := scanRemoteSession(r.pool.QueryRow(ctx, `UPDATE remote_sessions s SET state = 'ended', ended_at = COALESCE(s.ended_at, $3),
ended_by = $4, end_reason = $5 WHERE s.appid = $1 AND s.sid = $2 AND s.state <> 'ended' RETURNING `+remoteSessionColumns,
		appID, sid, at, endedBy, reason))
	if errors.Is(err, pgx.ErrNoRows) {
		current, getErr := r.GetRemoteSession(ctx, appID, sid)
		if getErr != nil {
			return nil, false, getErr
		}
		return current, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return s, true, nil
}

// ClaimRemoteSessionAbuse 第一次举报这个会话时占位（返回 true）；已经举报过时返回原来的工单号。
func (r *Repository) ClaimRemoteSessionAbuse(ctx context.Context, appID int64, sid string, now time.Time) (bool, string, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE remote_sessions SET abuse_reported_at = $3 WHERE appid = $1 AND sid = $2 AND abuse_reported_at IS NULL`,
		appID, sid, now)
	if err != nil {
		return false, "", err
	}
	if tag.RowsAffected() == 1 {
		return true, "", nil
	}
	var ticketNo string
	err = r.pool.QueryRow(ctx, `SELECT abuse_ticket_no FROM remote_sessions WHERE appid = $1 AND sid = $2`, appID, sid).Scan(&ticketNo)
	return false, ticketNo, err
}

// SetRemoteSessionAbuseTicket 举报工单建好后记下工单号。
func (r *Repository) SetRemoteSessionAbuseTicket(ctx context.Context, appID int64, sid, ticketNo string) error {
	_, err := r.pool.Exec(ctx, `UPDATE remote_sessions SET abuse_ticket_no = $3 WHERE appid = $1 AND sid = $2`, appID, sid, ticketNo)
	return err
}

// RemoteSessionQuery 会话列表的筛选。
type RemoteSessionQuery struct {
	AppID int64
	// UserID 用户端：我发起的或连入我设备的；管理端：控制者或被控端主人是这个人。
	UserID int64
	// Role 用户端只看某一侧：controller / target；空为两侧。
	Role     string
	RemoteID string
	Route    string
	State    string
	From     *time.Time
	To       *time.Time
	Limit    int
	Offset   int
}

// ListRemoteSessions 会话列表，最近的在前。
func (r *Repository) ListRemoteSessions(ctx context.Context, q RemoteSessionQuery) ([]remote.Session, int64, error) {
	where := []string{"s.appid = $1"}
	args := []any{q.AppID}
	add := func(clause string, values ...any) {
		for _, v := range values {
			args = append(args, v)
			clause = strings.Replace(clause, "?", "$"+strconv.Itoa(len(args)), 1)
		}
		where = append(where, clause)
	}
	if q.UserID > 0 {
		switch q.Role {
		case remote.RoleController:
			add("s.controller_user_id = ?", q.UserID)
		case remote.RoleTarget:
			add("s.target_owner_user_id = ?", q.UserID)
		default:
			add("(s.controller_user_id = ? OR s.target_owner_user_id = ?)", q.UserID, q.UserID)
		}
	}
	if q.RemoteID != "" {
		add("(s.target_remote_id = ? OR s.controller_remote_id = ?)", q.RemoteID, q.RemoteID)
	}
	if q.Route != "" {
		add("s.route = ?", q.Route)
	}
	if q.State != "" {
		add("s.state = ?", q.State)
	}
	if q.From != nil {
		add("s.created_at >= ?", *q.From)
	}
	if q.To != nil {
		add("s.created_at < ?", *q.To)
	}
	clause := strings.Join(where, " AND ")
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM remote_sessions s WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, q.Limit, q.Offset)
	rows, err := r.pool.Query(ctx, `SELECT `+remoteSessionColumns+` FROM remote_sessions s WHERE `+clause+
		fmt.Sprintf(` ORDER BY s.created_at DESC, s.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []remote.Session{}
	for rows.Next() {
		s, err := scanRemoteSession(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *s)
	}
	return out, total, rows.Err()
}

// RemoteOpenSessionFilter 还没结束的会话的筛选。
type RemoteOpenSessionFilter struct {
	// AppID 为 0 时全部应用（后台推断）。
	AppID int64
	// DeviceID 非空时只要这台设备参与的（作为被控端或控制端）。
	DeviceID string
	// UserID 非 0 时只要这个人参与的（控制者或被控端主人）。
	UserID int64
	// After 只要创建时间晚于它的（按创建时间升序翻页）。
	After time.Time
	Limit int
}

// ListOpenRemoteSessions 还没结束的会话（按创建时间升序）：后台推断、封禁与管理端断开用。
func (r *Repository) ListOpenRemoteSessions(ctx context.Context, f RemoteOpenSessionFilter) ([]remote.Session, error) {
	where := []string{"s.state <> 'ended'", "s.created_at > $1"}
	args := []any{f.After}
	if f.AppID > 0 {
		args = append(args, f.AppID)
		where = append(where, "s.appid = $"+strconv.Itoa(len(args)))
	}
	if f.DeviceID != "" {
		args = append(args, f.DeviceID)
		n := strconv.Itoa(len(args))
		where = append(where, "(s.target_device_id = $"+n+" OR s.controller_device_id = $"+n+")")
	}
	if f.UserID > 0 {
		args = append(args, f.UserID)
		n := strconv.Itoa(len(args))
		where = append(where, "(s.controller_user_id = $"+n+" OR s.target_owner_user_id = $"+n+")")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 500
	}
	args = append(args, limit)
	rows, err := r.pool.Query(ctx, `SELECT `+remoteSessionColumns+` FROM remote_sessions s WHERE `+strings.Join(where, " AND ")+
		` ORDER BY s.created_at, s.id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Session{}
	for rows.Next() {
		s, err := scanRemoteSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// RemoteSessionEvent 管理端会话详情里的一条节点事件。
type RemoteSessionEvent struct {
	Type       string          `json:"type"`
	NodeID     string          `json:"nodeId"`
	At         *time.Time      `json:"at,omitempty"`
	Payload    json.RawMessage `json:"payload"`
	ReceivedAt time.Time       `json:"receivedAt"`
}

// ListRemoteSessionEvents 一个会话的节点事件（只看这个应用的节点）。
func (r *Repository) ListRemoteSessionEvents(ctx context.Context, appID int64, sid string, limit int) ([]RemoteSessionEvent, error) {
	rows, err := r.pool.Query(ctx, `SELECT e.type, n.node_id, e.at, e.payload, e.received_at FROM remote_node_events e
JOIN remote_nodes n ON n.id = e.node_pk WHERE n.appid = $1 AND e.sid = $2 ORDER BY e.id LIMIT $3`, appID, sid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RemoteSessionEvent{}
	for rows.Next() {
		var e RemoteSessionEvent
		var payload []byte
		if err := rows.Scan(&e.Type, &e.NodeID, &e.At, &payload, &e.ReceivedAt); err != nil {
			return nil, err
		}
		e.Payload = json.RawMessage(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}
