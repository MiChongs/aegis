package geopolicy

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

// Key etcd 里地理策略发布的键（与场景发布 /aegis/risk/release/scenes/ 并列）
const Key = "/aegis/risk/release/geo"

// Publish 写发布
func Publish(ctx context.Context, cli *clientv3.Client, p Policy) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = cli.Put(ctx, Key, string(raw))
	return err
}

// Withdraw 撤下发布（全部地理判定停止）
func Withdraw(ctx context.Context, cli *clientv3.Client) error {
	_, err := cli.Delete(ctx, Key)
	return err
}

// Status 监听方的状态（risk-decision 与主服务的状态接口展示）
type Status struct {
	Version  string    `json:"version,omitempty"`
	Checksum string    `json:"checksum,omitempty"`
	LoadedAt time.Time `json:"loadedAt,omitzero"`
	Error    string    `json:"error,omitempty"` // 最近一次加载失败的原因（旧版本仍在用）
	Zones    int       `json:"zones"`
	Rules    int       `json:"rules"`
}

// Watcher 盯着 etcd 里的发布，编译通过才换上；没有发布时 Current 为 nil（全部放行、没有区域）
type Watcher struct {
	cli  *clientv3.Client
	logf func(string, ...any)

	cur   atomic.Pointer[Program]
	mu    sync.RWMutex
	st    Status
	ready chan struct{}
	once  sync.Once
	// OnChange 换上新版本（或撤下）之后调用
	OnChange func(*Program)
}

// NewWatcher 新建
func NewWatcher(cli *clientv3.Client, logf func(string, ...any)) *Watcher {
	return &Watcher{cli: cli, logf: logf, ready: make(chan struct{})}
}

// Current 当前生效的策略；没有发布时为 nil
func (w *Watcher) Current() *Program {
	if w == nil {
		return nil
	}
	return w.cur.Load()
}

// Ready 首次加载完成
func (w *Watcher) Ready() <-chan struct{} { return w.ready }

// Status 状态
func (w *Watcher) Status() Status {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.st
}

// Run 读一遍后持续 watch，直到 ctx 结束；连接中断 2 秒后重连
func (w *Watcher) Run(ctx context.Context) error {
	for {
		rev, err := w.load(ctx)
		if err == nil {
			w.once.Do(func() { close(w.ready) })
			err = w.watch(ctx, rev+1)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log("地理策略 watch 中断，2 秒后重连：%v", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *Watcher) log(format string, args ...any) {
	if w.logf != nil {
		w.logf(format, args...)
	}
}

func (w *Watcher) load(ctx context.Context) (int64, error) {
	resp, err := w.cli.Get(ctx, Key)
	if err != nil {
		return 0, err
	}
	if len(resp.Kvs) == 0 {
		w.set(nil)
	} else {
		w.Apply(resp.Kvs[0].Value)
	}
	return resp.Header.Revision, nil
}

func (w *Watcher) watch(ctx context.Context, from int64) error {
	wctx, cancel := context.WithCancel(clientv3.WithRequireLeader(ctx))
	defer cancel()
	for wr := range w.cli.Watch(wctx, Key, clientv3.WithRev(from)) {
		if err := wr.Err(); err != nil {
			return err
		}
		for _, ev := range wr.Events {
			if ev.Type == clientv3.EventTypeDelete {
				w.set(nil)
				continue
			}
			w.Apply(ev.Kv.Value)
		}
	}
	return errors.New("watch 通道关闭")
}

// Apply 编译一份发布并换上；失败时旧版本继续生效（测试与单机模式也直接调它）
func (w *Watcher) Apply(raw []byte) {
	var p Policy
	err := json.Unmarshal(raw, &p)
	var prog *Program
	if err == nil {
		prog, err = Compile(p)
	}
	if err != nil {
		w.mu.Lock()
		w.st.Error = err.Error()
		w.mu.Unlock()
		w.log("地理策略加载失败，沿用旧版本：%v", err)
		return
	}
	w.set(prog)
	w.log("地理策略已加载版本 %s（区域 %d、规则 %d）", p.Version, len(p.Zones), len(p.Rules))
}

func (w *Watcher) set(prog *Program) {
	w.cur.Store(prog)
	st := Status{LoadedAt: time.Now()}
	if prog != nil {
		st.Version, st.Checksum, st.Zones, st.Rules = prog.Policy.Version, prog.Policy.Checksum, len(prog.Policy.Zones), len(prog.Policy.Rules)
	}
	w.mu.Lock()
	w.st = st
	w.mu.Unlock()
	if w.OnChange != nil {
		w.OnChange(prog)
	}
}
