// Package backfill 从主库把历史关系回灌进关系图（NebulaGraph）与设备向量（Milvus）。
//
// 风控平台上线前的注册、登录、设备、第三方绑定、邀请、支付等记录都只在主库里，图上只有上线后
// 实时事件写进来的那一点。这里按来源逐个读主库（只读、在 SQL 里先聚合），写成与实时事件同一套点与边：
// 首次时间取最小、最近时间取最大、次数取较大值，所以可以反复执行，不会把次数越加越多。
package backfill

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"aegis/services/risk/events"
	"aegis/services/risk/internal/graph"
	"aegis/services/risk/internal/proxyip"
	"aegis/services/risk/internal/vector"

	"github.com/jackc/pgx/v5"
)

// Step 一个来源的进度
type Step struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Detail  string `json:"detail"`
	Status  string `json:"status"` // pending / running / done / skipped / failed
	Rows    int64  `json:"rows"`
	Error   string `json:"error,omitempty"`
	Seconds int64  `json:"seconds"`
}

// Progress 一次回灌的整体进度
type Progress struct {
	Status     string           `json:"status"` // running / done / failed
	StartedAt  time.Time        `json:"startedAt"`
	FinishedAt *time.Time       `json:"finishedAt,omitempty"`
	Steps      []Step           `json:"steps"`
	Written    map[string]int64 `json:"written"` // 按点类型 / 边类型统计写入条数
	Users      int64            `json:"users"`
	Devices    int64            `json:"devices"`
	IPs        int64            `json:"ips"`
	Vectors    int64            `json:"vectors"`
	ProxyIPs   int64            `json:"proxyIps"`   // 从图里删掉的代理 / CDN 地址数
	BadDevices int64            `json:"badDevices"` // 从图里删掉的假设备码（占位值、UA 摘要）数
	// SkippedDeleted 来源表里属于已删除账号、没有写进图的点与边数
	SkippedDeleted int64 `json:"skippedDeleted"`
	// DeletedUsers 回灌之后的清扫：关系图里还留着、主库里已经删除的账号数（收尾后从图里删掉）
	DeletedUsers int64 `json:"deletedUsers"`
	V6Lines      int64 `json:"v6Lines"`    // IPv6 线路（/64）数
	V6Addrs      int64 `json:"v6Addrs"`    // 这些线路上出现过的 IPv6 地址数（合并前每个地址一个点）
	HostingIPs   int64 `json:"hostingIps"` // 标成机房 / 云主机出口的 IP 数
	SharedIPs    int64 `json:"sharedIps"`  // 标成共享出口的 IP 数
	// AccessSubnets 以前给大陆接入网地址建的网段点（/24）：网段里是同一出口池的陌生人，回灌删掉
	AccessSubnets int64 `json:"accessSubnets"`
	// FailedOnlyEdges 以前把登录失败也记成「用过」的设备 / IP 边：这些端点之间只有失败记录，回灌末尾删掉
	FailedOnlyEdges int64 `json:"failedOnlyEdges"`
	// StaleAccounts 不对应任何现有用户名的登录名点（第三方昵称、输入的号码 / 邮箱、改名前的旧名），回灌末尾删掉
	StaleAccounts int64  `json:"staleAccounts"`
	Error         string `json:"error,omitempty"`
}

// Runner 执行一次回灌
type Runner struct {
	MainDSN string
	Graph   *graph.Client
	Vector  *vector.Client // 可为 nil：不写设备向量
	Logf    func(string, ...any)
	// OnProgress 每个来源开始 / 结束时回调（拷贝）
	OnProgress func(Progress)

	mu   sync.Mutex
	prog Progress

	batch   *graph.Batch
	ips     map[string]*ipInfo
	devices map[string]*deviceInfo         // app:device
	proxies map[string]bool                // 遇到的代理 / CDN / 内网地址
	badDevs map[string]bool                // 遇到的假设备码原值（占位值、UA 摘要），最后从图里删掉
	v6Addrs map[string]map[string]struct{} // IPv6 线路（/64）→ 出现过的地址
	// users 主库里现有的账号（用户 ID → 应用 ID）。流水表（登录地理、支付订单、业务流水……）在删号后可能还留着
	// 这个账号的行，回灌只按现有账号写图，已删除的账号不会被写回来。
	users map[int64]int64
	// deadRows 因属于已删除账号而跳过的写入（行级判断处计数，写入层再挡下的算在 batch.Skipped）
	deadRows int64
	// used 本次回灌按「用过」写出的 uses_device / uses_ip 边；failed 登录失败涉及的同端点 uses_* 边。
	// 在 failed 里而不在 used 里的，是以前把登录失败当成「用过」写进图的，收尾时删掉（见 purgeFailedOnly）
	used, failed map[edgeKey]struct{}
	// accounts 现有账号用户名对应的登录名点（srcUsers 收集）；不在里面的登录名点收尾时删掉（见 purgeStaleAccounts）
	accounts map[string]struct{}
}

// edgeKey 一条边（类型 + 两端点 ID）
type edgeKey struct{ edge, src, dst string }

type ipInfo struct {
	users                           map[string]struct{} // 用过它的不同用户（应用:用户）
	first, last                     int64
	proxy, vpn, tor, dc, hasRiskRow bool // 主服务外部 IP 情报（ip_risk_records）
}

type deviceInfo struct {
	appID, userID int64
	id            string
	attrs         map[string]string
	first, last   int64
	banned        bool
}

// source 一个来源
type source struct {
	key, label, detail string
	run                func(ctx context.Context, conn *pgx.Conn, r *Runner) (int64, error)
}

// Source 一个来源的说明（控制台展示用）
type Source interface {
	Info() (key, label, detail string)
}

// Info 来源的键、名称与说明
func (s source) Info() (string, string, string) { return s.key, s.label, s.detail }

// Sources 全部来源（顺序即执行顺序；控制台按这个列表展示）
func Sources() []Source {
	out := make([]Source, len(sources))
	for i, s := range sources {
		out[i] = s
	}
	return out
}

// Run 执行全部来源。单个来源失败（比如某张表在这个部署里不存在）记在该步骤上，继续下一个。
func (r *Runner) Run(ctx context.Context) (Progress, error) {
	if r.Graph == nil {
		return Progress{}, graph.ErrNotReady
	}
	if r.MainDSN == "" {
		return Progress{}, errors.New("没有配置主库连接（RISK_PG_ADMIN_DSN）")
	}
	conn, err := pgx.Connect(ctx, r.MainDSN)
	if err != nil {
		return Progress{}, err
	}
	defer conn.Close(ctx)
	// 只读事务级别的保护：回灌绝不写主库
	if _, err := conn.Exec(ctx, "SET default_transaction_read_only = on"); err != nil {
		return Progress{}, err
	}

	if r.users, err = LiveUsers(ctx, conn); err != nil {
		return Progress{}, fmt.Errorf("读现有账号：%w", err)
	}
	r.batch = r.Graph.NewBatch(graph.MaxStatements)
	r.batch.Skip = r.deletedVID
	r.ips = map[string]*ipInfo{}
	r.devices = map[string]*deviceInfo{}
	r.proxies = map[string]bool{}
	r.badDevs = map[string]bool{}
	r.v6Addrs = map[string]map[string]struct{}{}
	r.used, r.failed = map[edgeKey]struct{}{}, map[edgeKey]struct{}{}
	r.accounts = map[string]struct{}{}
	r.prog = Progress{Status: "running", StartedAt: time.Now(), Written: map[string]int64{}}
	for _, s := range sources {
		r.prog.Steps = append(r.prog.Steps, Step{Key: s.key, Label: s.label, Detail: s.detail, Status: "pending"})
	}
	r.emit()

	failed := 0
	for i, s := range sources {
		if err := ctx.Err(); err != nil {
			return r.finish(err)
		}
		started := time.Now()
		r.update(func(p *Progress) { p.Steps[i].Status = "running" })
		n, err := s.run(ctx, conn, r)
		if err == nil {
			err = r.batch.Flush()
		}
		r.update(func(p *Progress) {
			st := &p.Steps[i]
			st.Rows, st.Seconds = n, int64(time.Since(started).Seconds())
			switch {
			case errors.Is(err, errMissingTable):
				st.Status, st.Error = "skipped", "这个部署里没有这张表"
			case err != nil:
				st.Status, st.Error = "failed", err.Error()
				failed++
			default:
				st.Status = "done"
			}
			for k, v := range r.batch.Written {
				p.Written[k] = int64(v)
			}
			p.SkippedDeleted = r.deadRows + int64(r.batch.Skipped)
		})
		if err != nil && !errors.Is(err, errMissingTable) && r.Logf != nil {
			r.Logf("关系图回灌：%s 失败：%v", s.label, err)
		}
	}
	if failed > 0 {
		return r.finish(fmt.Errorf("%d 个来源失败", failed))
	}
	return r.finish(nil)
}

func (r *Runner) finish(err error) (Progress, error) {
	now := time.Now()
	r.update(func(p *Progress) {
		p.FinishedAt = &now
		p.Status = "done"
		if err != nil {
			p.Status, p.Error = "failed", err.Error()
		}
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.copyLocked(), err
}

func (r *Runner) update(fn func(*Progress)) {
	r.mu.Lock()
	fn(&r.prog)
	r.prog.IPs, r.prog.Devices = int64(len(r.ips)), int64(len(r.devices))
	r.mu.Unlock()
	r.emit()
}

func (r *Runner) emit() {
	if r.OnProgress == nil {
		return
	}
	r.mu.Lock()
	p := r.copyLocked()
	r.mu.Unlock()
	r.OnProgress(p)
}

func (r *Runner) copyLocked() Progress {
	p := r.prog
	p.Steps = append([]Step(nil), r.prog.Steps...)
	p.Written = make(map[string]int64, len(r.prog.Written))
	for k, v := range r.prog.Written {
		p.Written[k] = v
	}
	return p
}

var errMissingTable = errors.New("missing table")

// query 跑一条查询逐行处理；表不存在返回 errMissingTable
func query(ctx context.Context, conn *pgx.Conn, sql string, each func(pgx.Rows) error) (int64, error) {
	rows, err := conn.Query(ctx, sql)
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") && strings.Contains(err.Error(), "relation") {
			return 0, errMissingTable
		}
		return 0, err
	}
	defer rows.Close()
	var n int64
	for rows.Next() {
		if err := each(rows); err != nil {
			return n, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		if strings.Contains(err.Error(), "does not exist") && strings.Contains(err.Error(), "relation") {
			return 0, errMissingTable
		}
		return n, err
	}
	return n, nil
}

// ── 写入辅助 ──

// alive 这个账号现在还在主库里（应用也对得上）；不在时记一次跳过
func (r *Runner) alive(appID, uid int64) bool {
	if r.exists(appID, uid) {
		return true
	}
	r.deadRows++
	return false
}

func (r *Runner) exists(appID, uid int64) bool {
	if r.users == nil {
		return true
	}
	a, ok := r.users[uid]
	return ok && a == appID
}

// deletedVID 写图前的过滤：指向已删除账号的点与边都不写
func (r *Runner) deletedVID(vid string) bool {
	appID, uid, ok := graph.ParseUserVID(vid)
	return ok && !r.exists(appID, uid)
}

// LiveUsers 主库里现有的全部账号（用户 ID → 应用 ID）
func LiveUsers(ctx context.Context, conn *pgx.Conn) (map[int64]int64, error) {
	out := map[int64]int64{}
	_, err := query(ctx, conn, `SELECT id, appid FROM users`, func(row pgx.Rows) error {
		var id, appID int64
		if err := row.Scan(&id, &appID); err != nil {
			return err
		}
		out[id] = appID
		return nil
	})
	return out, err
}

func (r *Runner) user(appID, uid, first, last int64, sets ...string) error {
	if appID <= 0 || uid <= 0 {
		return nil
	}
	all := append([]string{graph.SetInt("app_id", appID), graph.SetInt("uid", uid)}, sets...)
	return r.batch.Vertex(graph.TagUser, graph.UserVID(appID, uid), first, last, graph.Sets(all...)...)
}

// useIP 用户用过某个 IP（记下 IP，最后统一写 IP 点与网段）
func (r *Runner) useIP(edge string, appID, uid int64, ip string, first, last, count int64) error {
	ip = r.clientIP(ip)
	if ip == "" || appID <= 0 || uid <= 0 || !r.alive(appID, uid) {
		return nil
	}
	r.noteIP(ip, first, last).addUser(appID, uid)
	src, dst := graph.UserVID(appID, uid), graph.IPVID(ip)
	if edge == graph.EdgeUsesIP {
		r.used[edgeKey{edge, src, dst}] = struct{}{}
	}
	return r.batch.Edge(edge, src, dst, first, last, count)
}

// failedLoginIP 有人从这个 IP 登录这个账号失败（login_failed）。
// 不计入「用过这个 IP 的不同用户」：登录的人不一定是账号本人，算进去会让共享出口的判定跟着偏移。
func (r *Runner) failedLoginIP(appID, uid int64, ip string, first, last, count int64) error {
	ip = r.clientIP(ip)
	if ip == "" || appID <= 0 || uid <= 0 || !r.alive(appID, uid) {
		return nil
	}
	r.noteIP(ip, first, last)
	src, dst := graph.UserVID(appID, uid), graph.IPVID(ip)
	r.failed[edgeKey{graph.EdgeUsesIP, src, dst}] = struct{}{}
	return r.batch.Edge(graph.EdgeLoginFailed, src, dst, first, last, count)
}

// failedLoginDevice 有人在这台设备上登录这个账号失败（login_failed）。
// 设备只收型号等属性，不把这个账号记成设备的使用者（设备向量里的使用者账号）。
func (r *Runner) failedLoginDevice(appID, uid int64, deviceID string, first, last, count int64) error {
	if deviceID = r.deviceKey(deviceID); deviceID == "" || appID <= 0 || uid <= 0 || !r.alive(appID, uid) {
		return nil
	}
	r.noteDevice(appID, 0, deviceID, first, last, nil)
	src, dst := graph.UserVID(appID, uid), graph.DeviceVID(deviceID)
	r.failed[edgeKey{graph.EdgeUsesDevice, src, dst}] = struct{}{}
	return r.batch.Edge(graph.EdgeLoginFailed, src, dst, first, last, count)
}

// purgeFailedOnly 删掉只由登录失败写出的 uses_device / uses_ip 边。
// 以前回灌与实时事件都把登录失败当成「用过」：别人在自己设备上输错一次某个账号的密码，
// 这个账号就和那台设备、那个 IP 连成「用过」，进而被关联账号、被封邻居这类判定算进去。
// 现在这类记录写成 login_failed；同一对端点上没有任何「用过」的来源时，旧的 uses_* 边删掉。
func (r *Runner) purgeFailedOnly() error {
	if err := r.batch.Flush(); err != nil {
		return err
	}
	byEdge := r.failedOnlyEdges()
	var n int64
	for edge, pairs := range byEdge {
		slices.Sort(pairs)
		for i := 0; i < len(pairs); i += 50 {
			if _, err := r.Graph.Exec("DELETE EDGE " + edge + " " + strings.Join(pairs[i:min(i+50, len(pairs))], ", ")); err != nil {
				return err
			}
		}
		n += int64(len(pairs))
	}
	r.prog.FailedOnlyEdges = n
	if r.Logf != nil && n > 0 {
		r.Logf("关系图回灌：删除只由登录失败写出的设备 / IP「用过」边 %d 条（改记为 login_failed）", n)
	}
	return nil
}

// purgeStaleAccounts 删掉不对应任何现有用户名的登录名点（连同边）。
//
// 登录名点只代表账号的用户名。以前核对密码、首次第三方登录建号之前的评估把对方输入的字符串也建成了登录名点：
// 第三方昵称、号码、邮箱、打错的名字。号码「1」与 QQ 昵称「1」于是成了同一个登录名，
// 把互不相识的人连在一起，进而被当成「同一个登录名」的强关联。
// 删之前从主库再读一遍用户名：回灌期间新注册的账号不会被误删（之后的登录事件也会把点写回来）。
func (r *Runner) purgeStaleAccounts(ctx context.Context, conn *pgx.Conn) error {
	if len(r.accounts) == 0 || r.Graph == nil {
		return nil // 用户名一个都没读到（来源失败）时不清理，免得把全部登录名点当成多余的删掉
	}
	if err := r.batch.Flush(); err != nil {
		return err
	}
	vids, err := r.Graph.AccountVIDs(2 * time.Minute)
	if err != nil {
		if r.Logf != nil {
			r.Logf("关系图回灌：列不出登录名点，跳过清理：%v", err)
		}
		return nil
	}
	if _, err := query(ctx, conn, `SELECT appid, account FROM users WHERE coalesce(account, '') <> ''`, func(row pgx.Rows) error {
		var appID int64
		var account string
		if err := row.Scan(&appID, &account); err != nil {
			return err
		}
		r.accounts[graph.AccountVID(appID, account)] = struct{}{}
		return nil
	}); err != nil {
		return err
	}
	stale := staleAccounts(vids, r.accounts)
	for i := 0; i < len(stale); i += 50 {
		if _, err := r.Graph.Exec("DELETE VERTEX " + strings.Join(stale[i:min(i+50, len(stale))], ", ") + " WITH EDGE"); err != nil {
			return err
		}
	}
	r.prog.StaleAccounts = int64(len(stale))
	if r.Logf != nil && len(stale) > 0 {
		r.Logf("关系图回灌：删除不对应现有用户名的登录名点 %d 个", len(stale))
	}
	return nil
}

// staleAccounts 图里有、现有用户名里没有的登录名点（已加引号，可直接拼进 DELETE VERTEX）
func staleAccounts(vids []string, live map[string]struct{}) []string {
	var out []string
	for _, v := range vids {
		if _, ok := live[v]; !ok && graph.Kind(v) == graph.TagAccount {
			out = append(out, graph.Quote(v))
		}
	}
	slices.Sort(out)
	return out
}

// failedOnlyEdges 要删的 uses_* 边：按边类型分组，每条写成 nGQL 的 "起点" -> "终点"。
// 本次回灌里有「用过」来源的端点对不删；已删除账号的边由删号清扫负责，这里不碰
func (r *Runner) failedOnlyEdges() map[string][]string {
	byEdge := map[string][]string{}
	for k := range r.failed {
		if _, ok := r.used[k]; ok || r.deletedVID(k.src) {
			continue
		}
		byEdge[k.edge] = append(byEdge[k.edge], graph.Quote(k.src)+" -> "+graph.Quote(k.dst))
	}
	return byEdge
}

func (i *ipInfo) addUser(appID, uid int64) {
	if appID <= 0 || uid <= 0 {
		return
	}
	if i.users == nil {
		i.users = map[string]struct{}{}
	}
	i.users[fmt.Sprintf("%d:%d", appID, uid)] = struct{}{}
}

func (r *Runner) noteIP(ip string, first, last int64) *ipInfo {
	info := r.ips[ip]
	if info == nil {
		info = &ipInfo{first: first, last: last}
		r.ips[ip] = info
	}
	if first > 0 && (info.first == 0 || first < info.first) {
		info.first = first
	}
	if last > info.last {
		info.last = last
	}
	return info
}

// useDevice 用户用过某台设备（设备属性累积起来，最后统一写设备点与向量）
func (r *Runner) useDevice(edge string, appID, uid int64, deviceID string, first, last, count int64, attrs map[string]string) error {
	if deviceID = r.deviceKey(deviceID); deviceID == "" || appID <= 0 {
		return nil
	}
	// 已删除账号留下的行整行跳过：设备只被它用过的话，删号时已经清掉了，不该以无主设备的样子回来
	if uid > 0 && !r.alive(appID, uid) {
		return nil
	}
	r.noteDevice(appID, uid, deviceID, first, last, attrs)
	if uid <= 0 {
		return nil
	}
	src, dst := graph.UserVID(appID, uid), graph.DeviceVID(deviceID)
	if edge == graph.EdgeUsesDevice {
		r.used[edgeKey{edge, src, dst}] = struct{}{}
	}
	return r.batch.Edge(edge, src, dst, first, last, count)
}

func (r *Runner) noteDevice(appID, uid int64, deviceID string, first, last int64, attrs map[string]string) *deviceInfo {
	// 占位值、UA 摘要不是设备：给一个不入表的空记录，调用方照常改它的字段也不会建点
	if deviceID = r.deviceKey(deviceID); deviceID == "" {
		return &deviceInfo{attrs: map[string]string{}}
	}
	key := fmt.Sprintf("%d:%s", appID, deviceID)
	d := r.devices[key]
	if d == nil {
		d = &deviceInfo{appID: appID, id: deviceID, attrs: map[string]string{}, first: first, last: last}
		r.devices[key] = d
	}
	if uid > 0 && (d.userID == 0 || last >= d.last) {
		d.userID = uid
	}
	if first > 0 && (d.first == 0 || first < d.first) {
		d.first = first
	}
	if last > d.last {
		d.last = last
	}
	for k, v := range attrs {
		if v = strings.TrimSpace(v); v != "" && d.attrs[k] == "" {
			d.attrs[k] = v
		}
	}
	return d
}

func cleanIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if i := strings.IndexByte(ip, '/'); i > 0 { // inet 文本可能带掩码
		ip = ip[:i]
	}
	if _, err := netip.ParseAddr(ip); err != nil {
		return ""
	}
	return ip
}

// clientIP 用户自己的出口 IP；代理 / CDN / 内网地址记下来（最后从图里删掉）并返回空
// 返回的是图里 IP 点的键：IPv4 是地址本身，IPv6 是所在的 /64（见 graph.IPKey）
func (r *Runner) clientIP(ip string) string {
	ip = cleanIP(ip)
	if ip == "" {
		return ""
	}
	if proxyip.IsProxy(ip) {
		r.proxies[ip] = true
		return ""
	}
	key := graph.IPKey(ip)
	if key != ip {
		// IPv6：记下这条线路上出现过的地址（统计个数，也用来删掉以前按单个地址建的点）
		if r.v6Addrs[key] == nil {
			r.v6Addrs[key] = map[string]struct{}{}
		}
		r.v6Addrs[key][ip] = struct{}{}
	}
	return key
}

// mask 付款账号这类标识的打码显示
func mask(v string) string {
	r := []rune(v)
	switch {
	case len(r) <= 2:
		return "**"
	case len(r) <= 6:
		return string(r[:1]) + "****" + string(r[len(r)-1:])
	}
	return string(r[:3]) + "****" + string(r[len(r)-3:])
}

func lowerPlatform(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	switch {
	case strings.Contains(p, "android"):
		return "android"
	case strings.Contains(p, "ios"), strings.Contains(p, "iphone"), strings.Contains(p, "ipad"):
		return "ios"
	case strings.Contains(p, "windows"):
		return "windows"
	case strings.Contains(p, "mac"):
		return "macos"
	case strings.Contains(p, "linux"):
		return "linux"
	case strings.Contains(p, "harmony"):
		return "harmonyos"
	}
	return p
}

// deviceKey 有效设备码原样返回；占位值、UA 摘要返回空串，并记下原值（以前按原值建过点，最后要删）
func (r *Runner) deviceKey(raw string) string {
	id := events.NormalizeDeviceID(raw)
	if id == "" {
		if t := strings.TrimSpace(raw); t != "" {
			r.badDevs[t] = true
			r.badDevs[raw] = true
		}
	}
	return id
}
