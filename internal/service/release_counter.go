package service

import (
	"context"
	"hash/fnv"
	"strconv"
	"strings"
	"sync"
	"time"

	appdomain "aegis/internal/domain/app"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 漏斗计数与活跃客户端的内存聚合：检测与上报只改内存，后台每几秒合并成一批写库。
// 同一个版本一天只有几行，热门版本发布时逐条 UPSERT 会全部挤在同一行的行锁上。

const (
	releaseFlushInterval = 5 * time.Second
	// releaseCounterMax 积压到这么多不同的键就提前落库；数据库不可用时也以它为上限，不无限占内存
	releaseCounterMax = 20000
	// releaseSightingTTL 环境没变的客户端隔多久更新一次最近出现时间
	releaseSightingTTL = 6 * time.Hour
	releaseSightingMax = 200000
)

type releaseCountKey struct {
	releaseID             int64
	day, dimension, value string
}

type releaseDownloadKey struct{ releaseID, assetID int64 }

type releaseIssueKey struct {
	releaseID  int64
	day, event string
	detail     appdomain.ReleaseInstallDetail
}

type releaseSightingKey struct {
	appID   int64
	subject string
}

type releaseSighting struct {
	fingerprint uint64
	at          time.Time
}

type releaseCounter struct {
	mu        sync.Mutex
	counts    map[releaseCountKey]*appdomain.ReleaseFunnel
	downloads map[releaseDownloadKey]int64
	issues    map[releaseIssueKey]int64
	clients   map[releaseSightingKey]pgrepo.ReleaseClientRow
	// seen 最近写过的客户端，用来跳过没有变化的重复写入
	seen map[releaseSightingKey]releaseSighting
	// flushMu 保证落库是串行的：主动读统计前的 flush 要等到前一批真正写完
	flushMu sync.Mutex
}

func newReleaseCounter() *releaseCounter {
	c := &releaseCounter{seen: map[releaseSightingKey]releaseSighting{}}
	c.reset()
	return c
}

func (c *releaseCounter) reset() {
	c.counts = map[releaseCountKey]*appdomain.ReleaseFunnel{}
	c.downloads = map[releaseDownloadKey]int64{}
	c.issues = map[releaseIssueKey]int64{}
	c.clients = map[releaseSightingKey]pgrepo.ReleaseClientRow{}
}

func (c *releaseCounter) add(key releaseCountKey, delta appdomain.ReleaseFunnel) {
	cell := c.counts[key]
	if cell == nil {
		if len(c.counts) >= releaseCounterMax {
			return
		}
		cell = &appdomain.ReleaseFunnel{}
		c.counts[key] = cell
	}
	cell.Offered += delta.Offered
	cell.Downloaded += delta.Downloaded
	cell.Installed += delta.Installed
	cell.Failed += delta.Failed
	cell.Dismissed += delta.Dismissed
}

// event 计一次漏斗事件，连同各维度。
func (c *releaseCounter) event(releaseID, assetID int64, event, day string, dimensions map[string]string) {
	var delta appdomain.ReleaseFunnel
	switch event {
	case appdomain.ReleaseEventOffered:
		delta.Offered = 1
	case appdomain.ReleaseEventDownloaded:
		delta.Downloaded = 1
	case appdomain.ReleaseEventInstalled:
		delta.Installed = 1
	case appdomain.ReleaseEventFailed:
		delta.Failed = 1
	case appdomain.ReleaseEventDismissed:
		delta.Dismissed = 1
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(releaseCountKey{releaseID: releaseID, day: day}, delta)
	for dimension, value := range dimensions {
		if value != "" {
			c.add(releaseCountKey{releaseID, day, dimension, value}, delta)
		}
	}
	if delta.Downloaded > 0 {
		c.downloads[releaseDownloadKey{releaseID, 0}]++
		if assetID > 0 {
			c.downloads[releaseDownloadKey{releaseID, assetID}]++
		}
	}
}

func (c *releaseCounter) issue(releaseID int64, event, day string, detail appdomain.ReleaseInstallDetail) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := releaseIssueKey{releaseID, day, event, detail}
	if _, ok := c.issues[key]; ok || len(c.issues) < releaseCounterMax {
		c.issues[key]++
	}
}

// sight 记一个客户端最近一次检测时的环境；环境没变且刚写过的略过。
func (c *releaseCounter) sight(appID int64, client appdomain.ReleaseClient, now time.Time) {
	subject := releaseSubject(client)
	if subject == "" {
		return
	}
	key := releaseSightingKey{appID, subject}
	fingerprint := releaseClientFingerprint(client)
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.seen[key]; ok && last.fingerprint == fingerprint && now.Sub(last.at) < releaseSightingTTL {
		return
	}
	if _, ok := c.clients[key]; !ok && len(c.clients) >= releaseCounterMax {
		return
	}
	if len(c.seen) >= releaseSightingMax {
		clear(c.seen)
	}
	c.seen[key] = releaseSighting{fingerprint, now}
	c.clients[key] = pgrepo.ReleaseClientRow{AppID: appID, Subject: subject, Client: client, SeenAt: now}
}

func (c *releaseCounter) pending(appID int64, subject string) (appdomain.ReleaseClient, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row, ok := c.clients[releaseSightingKey{appID, subject}]
	return row.Client, ok
}

func (c *releaseCounter) full() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.counts)+len(c.clients)+len(c.issues) >= releaseCounterMax/2
}

// take 取走全部积压。
func (c *releaseCounter) take() (pgrepo.ReleaseCountBatch, []pgrepo.ReleaseClientRow) {
	c.mu.Lock()
	defer c.mu.Unlock()
	batch := pgrepo.ReleaseCountBatch{}
	for key, funnel := range c.counts {
		batch.Counts = append(batch.Counts, pgrepo.ReleaseCountRow{ReleaseID: key.releaseID, Day: key.day, Dimension: key.dimension, Value: key.value, ReleaseFunnel: *funnel})
	}
	for key, count := range c.downloads {
		batch.Downloads = append(batch.Downloads, pgrepo.ReleaseAssetDownload{ReleaseID: key.releaseID, AssetID: key.assetID, Count: count})
	}
	for key, count := range c.issues {
		batch.Issues = append(batch.Issues, pgrepo.ReleaseIssueRow{ReleaseID: key.releaseID, Day: key.day,
			ReleaseInstallIssue: appdomain.ReleaseInstallIssue{Event: key.event, ReleaseInstallDetail: key.detail, Count: count}})
	}
	clients := make([]pgrepo.ReleaseClientRow, 0, len(c.clients))
	for _, row := range c.clients {
		clients = append(clients, row)
	}
	c.reset()
	return batch, clients
}

// putBack 写库失败时把计数放回去，下一轮再写；活跃客户端丢了无妨，下次检测会补上。
func (c *releaseCounter) putBack(batch pgrepo.ReleaseCountBatch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, row := range batch.Counts {
		c.add(releaseCountKey{row.ReleaseID, row.Day, row.Dimension, row.Value}, row.ReleaseFunnel)
	}
	for _, row := range batch.Downloads {
		c.downloads[releaseDownloadKey{row.ReleaseID, row.AssetID}] += row.Count
	}
	for _, row := range batch.Issues {
		c.issues[releaseIssueKey{row.ReleaseID, row.Day, row.Event, row.ReleaseInstallDetail}] += row.Count
	}
}

// forget 客户端没写成时撤掉「刚写过」的标记，下次检测会补上。
func (c *releaseCounter) forget(clients []pgrepo.ReleaseClientRow) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, row := range clients {
		delete(c.seen, releaseSightingKey{row.AppID, row.Subject})
	}
}

// flush 把积压写进库。读统计之前也会调用，自己这个实例的数据立刻可见。
func (s *ReleaseService) flush(ctx context.Context) {
	s.counter.flushMu.Lock()
	defer s.counter.flushMu.Unlock()
	batch, clients := s.counter.take()
	sortReleaseBatch(&batch, clients)
	if err := s.pg.FlushReleaseCounts(ctx, batch); err != nil {
		s.log.Warn("flush release counts failed", zap.Int("rows", len(batch.Counts)), zap.Error(err))
		s.counter.putBack(batch)
	}
	for start := 0; start < len(clients); start += 1000 {
		if err := s.pg.UpsertReleaseClients(ctx, clients[start:min(start+1000, len(clients))]); err != nil {
			s.log.Warn("flush release clients failed", zap.Int("rows", len(clients)-start), zap.Error(err))
			s.counter.forget(clients[start:])
			return
		}
	}
}

func releaseClientFingerprint(c appdomain.ReleaseClient) uint64 {
	h := fnv.New64a()
	for _, part := range []string{c.Platform, strconv.FormatInt(c.VersionCode, 10), c.VersionName, c.OSName, c.OSVersionName, strconv.Itoa(c.OSVersion),
		c.Brand, c.DeviceModel, c.Locale, c.Region, c.Country, c.Province, c.City, c.ISP, c.DeviceID, strings.Join(c.Abis, ",")} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	sum := h.Sum64()
	// map 遍历无序，逐项哈希后异或
	for key, value := range c.Attributes {
		item := fnv.New64a()
		_, _ = item.Write([]byte(key + "\x00" + value))
		sum ^= item.Sum64()
	}
	return sum
}

// releaseDimensionsOf 统计维度的取值。来源版本不低于目标版本时不计来源：那是装完之后才上报的。
func releaseDimensionsOf(client appdomain.ReleaseClient, targetCode int64) map[string]string {
	out := map[string]string{
		appdomain.ReleaseDimensionBrand:  foldKey(client.Brand),
		appdomain.ReleaseDimensionRegion: strings.ToUpper(client.Region),
	}
	if client.VersionCode > 0 && client.VersionCode < targetCode {
		out[appdomain.ReleaseDimensionSource] = strconv.FormatInt(client.VersionCode, 10)
	}
	if version := clientOSVersion(&client); version != "" {
		major, _, _ := strings.Cut(version, ".")
		out[appdomain.ReleaseDimensionOS] = truncateRunes(strings.TrimSpace(client.OSName+" "+major), 40)
	}
	return out
}
