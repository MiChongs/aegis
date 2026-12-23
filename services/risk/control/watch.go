package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

// Key etcd 里开关快照的键
const Key = "/aegis/risk/release/control"

// Publish 写快照；内容与现有的一样时不写
func Publish(ctx context.Context, cli *clientv3.Client, s *Snapshot) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	cur, err := cli.Get(ctx, Key)
	if err != nil {
		return err
	}
	if len(cur.Kvs) > 0 && bytes.Equal(cur.Kvs[0].Value, raw) {
		return nil
	}
	_, err = cli.Put(ctx, Key, string(raw))
	return err
}

// Watcher 盯着快照；没有快照或读不到时按最后一次读到的判，从没读到过时全部开启
type Watcher struct {
	cli  *clientv3.Client
	logf func(string, ...any)
	cur  atomic.Pointer[Snapshot]
}

// NewWatcher 新建
func NewWatcher(cli *clientv3.Client, logf func(string, ...any)) *Watcher {
	return &Watcher{cli: cli, logf: logf}
}

// Current 当前快照；nil 的 Watcher 与没有快照时返回 nil（Snapshot 的判定方法在 nil 上全部放开）
func (w *Watcher) Current() *Snapshot {
	if w == nil {
		return nil
	}
	return w.cur.Load()
}

// Set 直接换上一份（测试用）
func (w *Watcher) Set(s *Snapshot) { w.cur.Store(s) }

func (w *Watcher) apply(raw []byte) {
	s, err := ParseSnapshot(raw)
	if err != nil {
		w.log("风控开关加载失败，沿用上一份：%v", err)
		return
	}
	w.cur.Store(s)
	w.log("风控开关已更新（平台 %v，单独设置的应用 %d 个）", s.Platform.Enabled, len(s.Apps))
}

func (w *Watcher) log(format string, args ...any) {
	if w.logf != nil {
		w.logf(format, args...)
	}
}

// Run 读一遍后持续 watch，直到 ctx 结束；连接中断 2 秒后重连
func (w *Watcher) Run(ctx context.Context) error {
	for {
		err := w.follow(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log("风控开关 watch 中断，2 秒后重连：%v", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *Watcher) follow(ctx context.Context) error {
	resp, err := w.cli.Get(ctx, Key)
	if err != nil {
		return err
	}
	if len(resp.Kvs) > 0 {
		w.apply(resp.Kvs[0].Value)
	} else {
		w.cur.Store(nil)
	}
	wctx, cancel := context.WithCancel(clientv3.WithRequireLeader(ctx))
	defer cancel()
	for wr := range w.cli.Watch(wctx, Key, clientv3.WithRev(resp.Header.Revision+1)) {
		if err := wr.Err(); err != nil {
			return err
		}
		for _, ev := range wr.Events {
			if ev.Type == clientv3.EventTypeDelete {
				w.cur.Store(nil)
				continue
			}
			w.apply(ev.Kv.Value)
		}
	}
	return errors.New("watch 通道关闭")
}
