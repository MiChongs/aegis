package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	remote "aegis/internal/domain/remote"
)

// 远控节点（会合服务、中继）、经心跳下发的命令、节点事件、后台维护与总览（docs/remote-control.md）。

const remoteNodeColumns = `n.id, n.appid, n.node_id, n.kind, n.name, n.region, n.reported_region, n.enabled, n.note, n.key_cipher,
n.key_rotated_at, n.version, n.public, n.server_key, n.capacity_kbps, n.load, n.started_at, n.last_heartbeat_at, n.last_ip, n.created_by,
n.created_at, n.updated_at`

func scanRemoteNode(row pgx.Row) (*remote.Node, error) {
	var n remote.Node
	var public, load []byte
	if err := row.Scan(&n.ID, &n.AppID, &n.NodeID, &n.Kind, &n.Name, &n.Region, &n.ReportedRegion, &n.Enabled, &n.Note, &n.KeyCipher,
		&n.KeyRotatedAt, &n.Version, &public, &n.ServerKey, &n.CapacityKbps, &load, &n.StartedAt, &n.LastHeartbeatAt, &n.LastIP,
		&n.CreatedBy, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(public, &n.Public)
	_ = json.Unmarshal(load, &n.Load)
	return &n, nil
}

// CreateRemoteNode 登记一个节点；编号已被占用时 ErrRemoteNodeIDTaken。
func (r *Repository) CreateRemoteNode(ctx context.Context, n remote.Node) (*remote.Node, error) {
	node, err := scanRemoteNode(r.pool.QueryRow(ctx, `INSERT INTO remote_nodes AS n (appid, node_id, kind, name, region, enabled, note, key_cipher,
key_rotated_at, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW(),$9) RETURNING `+remoteNodeColumns,
		n.AppID, n.NodeID, n.Kind, n.Name, n.Region, n.Enabled, n.Note, n.KeyCipher, n.CreatedBy))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrRemoteNodeIDTaken
	}
	return node, err
}

// RemoteNodeIDsWithPrefix 已用的、以 prefix 开头的节点编号（生成下一个编号用）。
func (r *Repository) RemoteNodeIDsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT node_id FROM remote_nodes WHERE node_id LIKE $1`, escapeLike(prefix)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// GetRemoteNodeByNodeID 按编号取节点（节点接口认证用，不限应用）；没有时 ErrRemoteNodeNotFound。
func (r *Repository) GetRemoteNodeByNodeID(ctx context.Context, nodeID string) (*remote.Node, error) {
	n, err := scanRemoteNode(r.pool.QueryRow(ctx, `SELECT `+remoteNodeColumns+` FROM remote_nodes n WHERE n.node_id = $1`, nodeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteNodeNotFound
	}
	return n, err
}

// GetRemoteNode 应用里的一个节点（管理端）。
func (r *Repository) GetRemoteNode(ctx context.Context, appID int64, nodeID string) (*remote.Node, error) {
	n, err := scanRemoteNode(r.pool.QueryRow(ctx, `SELECT `+remoteNodeColumns+` FROM remote_nodes n WHERE n.appid = $1 AND n.node_id = $2`,
		appID, nodeID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteNodeNotFound
	}
	return n, err
}

// ListRemoteNodes 应用的节点；kind 为空时两种都要。
func (r *Repository) ListRemoteNodes(ctx context.Context, appID int64, kind string) ([]remote.Node, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+remoteNodeColumns+` FROM remote_nodes n WHERE n.appid = $1 AND ($2 = '' OR n.kind = $2)
ORDER BY n.kind, n.node_id`, appID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Node{}
	for rows.Next() {
		n, err := scanRemoteNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

// RemoteNodePatch 管理端修改节点（没带的字段不动）。
type RemoteNodePatch struct {
	Name    *string
	Region  *string
	Enabled *bool
	Note    *string
}

// UpdateRemoteNode 改名称、地区、启停、备注。
func (r *Repository) UpdateRemoteNode(ctx context.Context, appID int64, nodeID string, p RemoteNodePatch) (*remote.Node, error) {
	n, err := scanRemoteNode(r.pool.QueryRow(ctx, `UPDATE remote_nodes n SET name = COALESCE($3, n.name), region = COALESCE($4, n.region),
enabled = COALESCE($5, n.enabled), note = COALESCE($6, n.note), updated_at = NOW()
WHERE n.appid = $1 AND n.node_id = $2 RETURNING `+remoteNodeColumns, appID, nodeID, p.Name, p.Region, p.Enabled, p.Note))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteNodeNotFound
	}
	return n, err
}

// RotateRemoteNodeKey 换节点密钥（旧密钥立即失效）。
func (r *Repository) RotateRemoteNodeKey(ctx context.Context, appID int64, nodeID, cipher string) (*remote.Node, error) {
	n, err := scanRemoteNode(r.pool.QueryRow(ctx, `UPDATE remote_nodes n SET key_cipher = $3, key_rotated_at = NOW(), updated_at = NOW()
WHERE n.appid = $1 AND n.node_id = $2 RETURNING `+remoteNodeColumns, appID, nodeID, cipher))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRemoteNodeNotFound
	}
	return n, err
}

// DeleteRemoteNode 删除节点（它的命令与事件一并删除；会话里记的节点编号保留）。
func (r *Repository) DeleteRemoteNode(ctx context.Context, appID int64, nodeID string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM remote_nodes WHERE appid = $1 AND node_id = $2`, appID, nodeID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrRemoteNodeNotFound
	}
	return nil
}

// RecordRemoteHeartbeat 记一次心跳；restarted 表示节点启动时间变了（重启过，内存里的封禁表丢了）。
func (r *Repository) RecordRemoteHeartbeat(ctx context.Context, nodePK int64, hb remote.Heartbeat, ip string, now time.Time) (bool, error) {
	public, err := json.Marshal(hb.Public)
	if err != nil {
		return false, err
	}
	load, err := json.Marshal(hb.Load)
	if err != nil {
		return false, err
	}
	var started *time.Time
	if hb.StartedAt > 0 {
		t := time.UnixMilli(hb.StartedAt)
		started = &t
	}
	var previous *time.Time
	err = r.pool.QueryRow(ctx, `UPDATE remote_nodes n SET version = $2, reported_region = $3, public = $4,
server_key = CASE WHEN n.kind = 'rendezvous' THEN $5 ELSE n.server_key END, capacity_kbps = $6, load = $7, started_at = $8,
last_heartbeat_at = $9, last_ip = $10, updated_at = $9
FROM (SELECT started_at AS prev FROM remote_nodes WHERE id = $1) old
WHERE n.id = $1 RETURNING old.prev`,
		nodePK, truncate(hb.Version, 64), truncate(strings.ToLower(hb.Region), 32), public, hb.ServerKey, hb.CapacityKbps, load, started,
		now, ip).Scan(&previous)
	if err != nil {
		return false, err
	}
	restarted := previous != nil && started != nil && !previous.Equal(*started)
	return restarted, nil
}

func truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

// ── 命令 ──

// EnqueueRemoteCommands 排队命令（下次心跳带下去）。
func (r *Repository) EnqueueRemoteCommands(ctx context.Context, commands []remote.Command) error {
	if len(commands) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, c := range commands {
		batch.Queue(`INSERT INTO remote_node_commands (id, node_pk, type, sid, remote_id, until_at, expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (id) DO NOTHING`, c.ID, c.NodePK, c.Type, c.SID, c.RemoteID, c.Until, c.ExpiresAt)
	}
	return r.pool.SendBatch(ctx, batch).Close()
}

// TakeRemoteCommands 节点还没执行完的命令（每次心跳都带，直到节点回 command.done 或命令过期）。
func (r *Repository) TakeRemoteCommands(ctx context.Context, nodePK int64, now time.Time, limit int) ([]remote.Command, error) {
	rows, err := r.pool.Query(ctx, `UPDATE remote_node_commands c SET delivered_at = $2, delivery_count = c.delivery_count + 1
WHERE c.id IN (SELECT id FROM remote_node_commands WHERE node_pk = $1 AND done_at IS NULL AND expires_at > $2
ORDER BY created_at LIMIT $3)
RETURNING c.id::text, c.node_pk, c.type, c.sid, c.remote_id, c.until_at, c.expires_at, c.delivered_at, c.delivery_count, c.done_at, c.created_at`,
		nodePK, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Command{}
	for rows.Next() {
		var c remote.Command
		if err := rows.Scan(&c.ID, &c.NodePK, &c.Type, &c.SID, &c.RemoteID, &c.Until, &c.ExpiresAt, &c.DeliveredAt, &c.DeliveryCount,
			&c.DoneAt, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListRemoteCommands 管理端：一个节点最近的命令。
func (r *Repository) ListRemoteCommands(ctx context.Context, nodePK int64, limit int) ([]remote.Command, error) {
	rows, err := r.pool.Query(ctx, `SELECT c.id::text, c.node_pk, n.node_id, c.type, c.sid, c.remote_id, c.until_at, c.expires_at, c.delivered_at,
c.delivery_count, c.done_at, c.created_at FROM remote_node_commands c JOIN remote_nodes n ON n.id = c.node_pk
WHERE c.node_pk = $1 ORDER BY c.created_at DESC LIMIT $2`, nodePK, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []remote.Command{}
	for rows.Next() {
		var c remote.Command
		if err := rows.Scan(&c.ID, &c.NodePK, &c.NodeID, &c.Type, &c.SID, &c.RemoteID, &c.Until, &c.ExpiresAt, &c.DeliveredAt,
			&c.DeliveryCount, &c.DoneAt, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ── 事件 ──

// RemotePresenceChange 设备在线状态变了（推 remote.devices 给主人）。
type RemotePresenceChange struct {
	AppID       int64
	OwnerUserID int64
	DeviceID    string
	Online      bool
}

// RemoteEventOutcome 一条事件入库之后的结果。
type RemoteEventOutcome struct {
	// Duplicate 这条事件以前收过（按去重键），什么也没做。
	Duplicate bool
	// Ignored 入库了但没有可更新的对象（不认识的类型、找不到的设备码或会话）。
	Ignored  bool
	Presence *RemotePresenceChange
	// Started 会话因为这条事件第一次有了连上的迹象。
	Started *remote.Session
}

// ApplyRemoteNodeEvent 一条节点事件：按（节点、去重键）只入库一次，入库与更新设备 / 会话 / 命令在同一个事务里。
// 节点只能动自己应用里的设备与会话。
func (r *Repository) ApplyRemoteNodeEvent(ctx context.Context, node remote.Node, ev remote.NodeEvent, raw []byte, now time.Time) (*RemoteEventOutcome, error) {
	at := ev.AtTime(now)
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var eventAt *time.Time
	if ev.At > 0 {
		eventAt = &at
	}
	var inserted int64
	err = tx.QueryRow(ctx, `INSERT INTO remote_node_events (node_pk, event_key, type, sid, at, payload) VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (node_pk, event_key) DO NOTHING RETURNING id`, node.ID, ev.Key(), truncate(ev.Type, 32), truncate(ev.SID, 64), eventAt, raw).Scan(&inserted)
	if errors.Is(err, pgx.ErrNoRows) {
		return &RemoteEventOutcome{Duplicate: true}, nil
	}
	if err != nil {
		return nil, err
	}
	out := &RemoteEventOutcome{}
	switch ev.Type {
	case remote.EventPresence:
		out.Presence, out.Ignored, err = applyRemotePresenceTx(ctx, tx, node, ev, at)
	case remote.EventPunch, remote.EventRelayOpen, remote.EventRelayClose, remote.EventRelayUsage:
		out.Started, out.Ignored, err = applyRemoteSessionEventTx(ctx, tx, node, ev, at)
	case remote.EventCommandDone:
		if _, parseErr := uuid.Parse(ev.ID); parseErr != nil {
			out.Ignored = true
			break
		}
		var tag pgconn.CommandTag
		tag, err = tx.Exec(ctx, `UPDATE remote_node_commands SET done_at = COALESCE(done_at, $3) WHERE id = $1 AND node_pk = $2`, ev.ID, node.ID, now)
		out.Ignored = err == nil && tag.RowsAffected() == 0
	default:
		out.Ignored = true
	}
	if err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

func applyRemotePresenceTx(ctx context.Context, tx pgx.Tx, node remote.Node, ev remote.NodeEvent, at time.Time) (*RemotePresenceChange, bool, error) {
	if ev.Online == nil {
		return nil, true, nil
	}
	var id int64
	var owner *int64
	var deviceID, presenceNode string
	var wasOnline bool
	var presenceAt *time.Time
	err := tx.QueryRow(ctx, `SELECT id, owner_user_id, device_id, presence_online, presence_node, presence_at FROM remote_devices
WHERE appid = $1 AND remote_id = $2 FOR UPDATE`, node.AppID, ev.RID).Scan(&id, &owner, &deviceID, &wasOnline, &presenceNode, &presenceAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if presenceAt != nil && at.Before(*presenceAt) {
		return nil, true, nil // 比已知的更旧（乱序重发）
	}
	online := *ev.Online
	if online {
		if _, err := tx.Exec(ctx, `UPDATE remote_devices SET presence_online = TRUE, presence_node = $2, presence_at = $3,
last_seen_at = GREATEST(COALESCE(last_seen_at, $3), $3), last_ip = CASE WHEN $4::text = '' THEN last_ip ELSE $4::text END,
nat_type = CASE WHEN $5::text = '' THEN nat_type ELSE $5::text END, updated_at = NOW() WHERE id = $1`,
			id, node.NodeID, at, truncate(ev.IP, 64), truncate(ev.NAT, 16)); err != nil {
			return nil, false, err
		}
	} else {
		if presenceNode != "" && presenceNode != node.NodeID {
			return nil, true, nil // 设备已经登记到别的会合节点上，这里的离线不作数
		}
		if _, err := tx.Exec(ctx, `UPDATE remote_devices SET presence_online = FALSE, presence_at = $2,
last_seen_at = GREATEST(COALESCE(last_seen_at, $2), $2), updated_at = NOW() WHERE id = $1`, id, at); err != nil {
			return nil, false, err
		}
	}
	if wasOnline == online || owner == nil {
		return nil, false, nil
	}
	return &RemotePresenceChange{AppID: node.AppID, OwnerUserID: *owner, DeviceID: deviceID, Online: online}, false, nil
}

func applyRemoteSessionEventTx(ctx context.Context, tx pgx.Tx, node remote.Node, ev remote.NodeEvent, at time.Time) (*remote.Session, bool, error) {
	if _, err := uuid.Parse(ev.SID); err != nil {
		return nil, true, nil
	}
	s, err := scanRemoteSession(tx.QueryRow(ctx, `SELECT `+remoteSessionColumns+` FROM remote_sessions s WHERE s.appid = $1 AND s.sid = $2 FOR UPDATE`,
		node.AppID, ev.SID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	before := s.State
	start := false
	switch ev.Type {
	case remote.EventPunch:
		start = ev.Result == "ok"
		_, err = tx.Exec(ctx, `UPDATE remote_sessions SET punch_count = punch_count + 1, last_punch_result = $2,
nat_controller = CASE WHEN $3::text = '' THEN nat_controller ELSE $3::text END, nat_target = CASE WHEN $4::text = '' THEN nat_target ELSE $4::text END,
last_event_at = GREATEST(COALESCE(last_event_at, $5), $5) WHERE id = $1`,
			s.ID, truncate(ev.Result, 32), truncate(ev.NATController, 16), truncate(ev.NATTarget, 16), at)
	case remote.EventRelayOpen:
		start = true
		_, err = tx.Exec(ctx, `UPDATE remote_sessions SET relay_used_node = $2, relay_via = $3, relay_pairs_open = relay_pairs_open + 1,
last_relay_at = GREATEST(COALESCE(last_relay_at, $4), $4), last_event_at = GREATEST(COALESCE(last_event_at, $4), $4) WHERE id = $1`,
			s.ID, node.NodeID, truncate(ev.Via, 8), at)
	case remote.EventRelayClose:
		_, err = tx.Exec(ctx, `UPDATE remote_sessions SET relay_pairs_open = GREATEST(relay_pairs_open - 1, 0),
relay_bytes_up = relay_bytes_up + GREATEST($2, 0), relay_bytes_down = relay_bytes_down + GREATEST($3, 0), relay_live_up = 0, relay_live_down = 0,
relay_used_node = CASE WHEN relay_used_node = '' THEN $5 ELSE relay_used_node END,
last_relay_at = GREATEST(COALESCE(last_relay_at, $4), $4), last_event_at = GREATEST(COALESCE(last_event_at, $4), $4) WHERE id = $1`,
			s.ID, ev.BytesUp, ev.BytesDown, at, node.NodeID)
	case remote.EventRelayUsage:
		start = true
		_, err = tx.Exec(ctx, `UPDATE remote_sessions SET relay_live_up = GREATEST($2, 0), relay_live_down = GREATEST($3, 0),
relay_used_node = CASE WHEN relay_used_node = '' THEN $5 ELSE relay_used_node END,
last_relay_at = GREATEST(COALESCE(last_relay_at, $4), $4), last_event_at = GREATEST(COALESCE(last_event_at, $4), $4) WHERE id = $1`,
			s.ID, ev.BytesUp, ev.BytesDown, at, node.NodeID)
	}
	if err != nil {
		return nil, false, err
	}
	if start && before == remote.SessionIssued {
		if _, err := tx.Exec(ctx, `UPDATE remote_sessions SET state = 'active', started_at = COALESCE(started_at, $2) WHERE id = $1`, s.ID, at); err != nil {
			return nil, false, err
		}
		s.State = remote.SessionActive
		if s.StartedAt == nil {
			s.StartedAt = &at
		}
		return s, false, nil
	}
	return nil, false, nil
}

// ── 维护 ──

// SweepRemotePresence 报告设备在线的会合节点 90 秒没心跳（或已停用、已删除）时，把这些设备记为离线。
// 返回状态变了的、有主人的设备（推 remote.devices offline）。
func (r *Repository) SweepRemotePresence(ctx context.Context, now time.Time, limit int) ([]RemotePresenceChange, error) {
	rows, err := r.pool.Query(ctx, `UPDATE remote_devices d SET presence_online = FALSE, presence_at = $1,
last_seen_at = GREATEST(COALESCE(d.last_seen_at, n.beat), COALESCE(n.beat, d.last_seen_at)), updated_at = $1
FROM (SELECT d2.id, n2.last_heartbeat_at AS beat FROM remote_devices d2
      LEFT JOIN remote_nodes n2 ON n2.node_id = d2.presence_node AND n2.enabled
      WHERE d2.presence_online AND (n2.id IS NULL OR n2.last_heartbeat_at IS NULL OR n2.last_heartbeat_at < $2)
      LIMIT $3) n
WHERE d.id = n.id RETURNING d.appid, d.owner_user_id, d.device_id`, now, now.Add(-remote.PresenceFreshFor), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RemotePresenceChange
	for rows.Next() {
		var appID int64
		var owner *int64
		var deviceID string
		if err := rows.Scan(&appID, &owner, &deviceID); err != nil {
			return nil, err
		}
		if owner != nil {
			out = append(out, RemotePresenceChange{AppID: appID, OwnerUserID: *owner, DeviceID: deviceID, Online: false})
		}
	}
	return out, rows.Err()
}

// RemoteCleanupResult 一轮清理删掉了多少。
type RemoteCleanupResult struct {
	Blocks   int64
	Bans     int64
	Commands int64
	Events   int64
}

// CleanupRemote 过期禁令删除、封禁到期清空、命令（完成或过期一天后）与事件（保留 eventRetention）删除。每类至多 batch 行。
func (r *Repository) CleanupRemote(ctx context.Context, now time.Time, eventRetention time.Duration, batch int) (RemoteCleanupResult, error) {
	var res RemoteCleanupResult
	tag, err := r.pool.Exec(ctx, `DELETE FROM remote_blocks WHERE id IN (SELECT id FROM remote_blocks WHERE expires_at <= $1 LIMIT $2)`, now, batch)
	if err != nil {
		return res, err
	}
	res.Blocks = tag.RowsAffected()
	tag, err = r.pool.Exec(ctx, `UPDATE remote_devices SET banned_until = NULL, ban_reason = '', banned_by = '', updated_at = $1
WHERE id IN (SELECT id FROM remote_devices WHERE banned_until IS NOT NULL AND banned_until <= $1 LIMIT $2)`, now, batch)
	if err != nil {
		return res, err
	}
	res.Bans = tag.RowsAffected()
	tag, err = r.pool.Exec(ctx, `DELETE FROM remote_node_commands WHERE id IN (SELECT id FROM remote_node_commands
WHERE (done_at IS NOT NULL AND done_at < $1) OR expires_at < $1 LIMIT $2)`, now.Add(-24*time.Hour), batch)
	if err != nil {
		return res, err
	}
	res.Commands = tag.RowsAffected()
	tag, err = r.pool.Exec(ctx, `DELETE FROM remote_node_events WHERE id IN (SELECT id FROM remote_node_events WHERE received_at < $1
ORDER BY received_at LIMIT $2)`, now.Add(-eventRetention), batch)
	if err != nil {
		return res, err
	}
	res.Events = tag.RowsAffected()
	return res, nil
}

// ── 总览 ──

// RemoteOverview 管理端总览的计数。
type RemoteOverview struct {
	Devices            int64 `json:"devices"`
	OwnedDevices       int64 `json:"ownedDevices"`
	OnlineDevices      int64 `json:"onlineDevices"`
	BannedDevices      int64 `json:"bannedDevices"`
	ActiveSessions     int64 `json:"activeSessions"`
	TodaySessions      int64 `json:"todaySessions"`
	TodayRelaySessions int64 `json:"todayRelaySessions"`
	TodayRelayBytes    int64 `json:"todayRelayBytes"`
	ActiveBlocks       int64 `json:"activeBlocks"`
}

// RemoteOverviewCounts 设备、会话、禁令的计数；dayStart 是今天零点（应用时区）。
func (r *Repository) RemoteOverviewCounts(ctx context.Context, appID int64, dayStart, now time.Time) (*RemoteOverview, error) {
	out := &RemoteOverview{}
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE d.owner_user_id IS NOT NULL),
COUNT(*) FILTER (WHERE d.presence_online AND n.last_heartbeat_at > $2), COUNT(*) FILTER (WHERE d.banned_until > $3)`+remoteDeviceFrom+
		`WHERE d.appid = $1`, appID, now.Add(-remote.PresenceFreshFor), now).Scan(
		&out.Devices, &out.OwnedDevices, &out.OnlineDevices, &out.BannedDevices); err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE state <> 'ended'), COUNT(*) FILTER (WHERE created_at >= $2),
COUNT(*) FILTER (WHERE created_at >= $2 AND relay_used_node <> ''),
COALESCE(SUM(relay_bytes_up + relay_bytes_down + relay_live_up + relay_live_down) FILTER (WHERE created_at >= $2), 0)::bigint
FROM remote_sessions WHERE appid = $1 AND (state <> 'ended' OR created_at >= $2)`, appID, dayStart).Scan(
		&out.ActiveSessions, &out.TodaySessions, &out.TodayRelaySessions, &out.TodayRelayBytes); err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM remote_blocks WHERE appid = $1 AND expires_at > $2`, appID, now).Scan(&out.ActiveBlocks); err != nil {
		return nil, err
	}
	return out, nil
}

// RemoteNodeIDNumber 编号末尾的序号（rly-hk-12 → 12）；不是数字时为 0。
func RemoteNodeIDNumber(nodeID, prefix string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(nodeID, prefix))
	if err != nil {
		return 0
	}
	return n
}
