package bootstrap

import (
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

// 事件流（auth.> / user.> / firewall.>）上 Worker 与 API 的队列订阅。
//
// 不能直接 js.QueueSubscribe(subject, queue, cb)：消费者不存在时 nats.go 自己建一个（DeliverAll），
// 并记下「这是我建的」，于是 Unsubscribe / Drain 时把它删掉。进程每次退出都要 Drain（等在途消息 Ack），
// 下次启动再建出来的新消费者从流的第一条重放 —— 每次发版或重启都把留存的签到、登录事件整个重放一遍，
// 用户收到成堆的旧「签到成功」站内信，审计表里登录与会话记录成倍重复（反馈 #789、#790）。
//
// 这里自己建持久消费者（只投新消息），再用 nats.Bind 绑上去：库不认为消费者归它，Drain 不会删。
// 已经存在的消费者（以前的版本由库建的）原样沿用，只把重投上限补上。
const (
	// 一条消息最多投递几次：第一次加上按 [queueRetryDelays] 的重试，之后不再重投
	queueMaxDeliver = 8
	// 处理没有 Ack 的等待时间（handler 卡住、进程被杀）
	queueAckWait = 30 * time.Second
)

// 处理失败的第 n 次重试前等多久（n 从 1 数起，超出取最后一项）。以前失败就 Nak()，立刻重投，
// 外键失败这类永远不会成功的消息会每秒重投上万次。
var queueRetryDelays = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// jsQueueSubscribe 在 [stream] 上订阅 [subject]，同一 [queue] 的实例分摊消息；手动 Ack。
func jsQueueSubscribe(js nats.JetStreamContext, stream, subject, queue string, cb nats.MsgHandler) (*nats.Subscription, error) {
	if err := ensureQueueConsumer(js, stream, subject, queue); err != nil {
		return nil, err
	}
	return js.QueueSubscribe(subject, queue, cb, nats.Bind(stream, queue), nats.ManualAck())
}

// ensureQueueConsumer 确保 [queue] 这个持久推送消费者存在：没有就建（只投新消息），有就补上重投上限。
func ensureQueueConsumer(js nats.JetStreamContext, stream, subject, queue string) error {
	info, err := js.ConsumerInfo(stream, queue)
	if err == nil {
		cfg := info.Config
		if cfg.DeliverGroup != queue || cfg.FilterSubject != subject {
			return fmt.Errorf("JetStream 消费者 %q 的投递组或主题与订阅不一致（%q / %q）", queue, cfg.DeliverGroup, cfg.FilterSubject)
		}
		if cfg.MaxDeliver == queueMaxDeliver && cfg.AckWait == queueAckWait {
			return nil
		}
		cfg.MaxDeliver = queueMaxDeliver
		cfg.AckWait = queueAckWait
		if _, err := js.UpdateConsumer(stream, &cfg); err != nil {
			return fmt.Errorf("更新 JetStream 消费者 %q 失败：%w", queue, err)
		}
		return nil
	}
	if !errors.Is(err, nats.ErrConsumerNotFound) {
		return fmt.Errorf("查询 JetStream 消费者 %q 失败：%w", queue, err)
	}
	if _, err = js.AddConsumer(stream, queueConsumerConfig(subject, queue)); err != nil {
		// 多个实例同时启动：别人先建好了，照用
		if _, infoErr := js.ConsumerInfo(stream, queue); infoErr == nil {
			return nil
		}
		return fmt.Errorf("创建 JetStream 消费者 %q 失败：%w", queue, err)
	}
	return nil
}

// queueConsumerConfig 新建的队列消费者：持久、只投建好之后的新消息、显式 Ack。
func queueConsumerConfig(subject, queue string) *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:        queue,
		DeliverSubject: "_aegis.deliver." + queue,
		DeliverGroup:   queue,
		FilterSubject:  subject,
		DeliverPolicy:  nats.DeliverNewPolicy,
		AckPolicy:      nats.AckExplicitPolicy,
		AckWait:        queueAckWait,
		MaxDeliver:     queueMaxDeliver,
	}
}

// queueRetryDelay 处理失败后第 [delivered] 次投递（从 1 数起）之后要等多久再投。
func queueRetryDelay(delivered uint64) time.Duration {
	index := int(min(delivered, uint64(len(queueRetryDelays)))) - 1
	return queueRetryDelays[max(index, 0)]
}

// settleFailedMessage 处理失败：还没到投递上限就延迟重投，到了就放弃（Term，不再投），返回是否放弃。
func settleFailedMessage(msg *nats.Msg) (dropped bool) {
	meta, err := msg.Metadata()
	if err != nil {
		_ = msg.NakWithDelay(queueRetryDelays[0])
		return false
	}
	if meta.NumDelivered >= queueMaxDeliver {
		_ = msg.Term()
		return true
	}
	_ = msg.NakWithDelay(queueRetryDelay(meta.NumDelivered))
	return false
}
