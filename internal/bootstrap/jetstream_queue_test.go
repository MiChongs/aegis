package bootstrap

import (
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// 起一个带 JetStream 的内嵌 nats-server，建好和线上同样主题的流。
func startJetStream(t *testing.T) (*natsserver.Server, string) {
	t.Helper()
	ns, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
		JetStream: true, StoreDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(10 * time.Second) {
		t.Fatal("nats-server not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, js := connectJS(t, ns.ClientURL())
	defer nc.Close()
	if _, err := js.AddStream(&nats.StreamConfig{Name: "AEGIS_TEST", Subjects: []string{"user.>"}, Storage: nats.FileStorage}); err != nil {
		t.Fatal(err)
	}
	return ns, ns.ClientURL()
}

func connectJS(t *testing.T, url string) (*nats.Conn, nats.JetStreamContext) {
	t.Helper()
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	return nc, js
}

// 跑一个「进程」：订阅、等收完、Drain 退出，返回这一轮收到的消息数。
func runConsumerProcess(t *testing.T, url string, wait time.Duration) int {
	t.Helper()
	nc, js := connectJS(t, url)
	received := make(chan struct{}, 100)
	if _, err := jsQueueSubscribe(js, "AEGIS_TEST", "user.signed_in", "test-signed-in", func(msg *nats.Msg) {
		_ = msg.Ack()
		received <- struct{}{}
	}); err != nil {
		t.Fatal(err)
	}
	count := 0
	deadline := time.After(wait)
	for {
		select {
		case <-received:
			count++
		case <-deadline:
			drainNATS(t.Context(), nc)
			return count
		}
	}
}

func publish(t *testing.T, url string, n int) {
	t.Helper()
	nc, js := connectJS(t, url)
	defer nc.Close()
	for i := 0; i < n; i++ {
		if _, err := js.Publish("user.signed_in", []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
}

// 反馈 #789、#790：以前每次重启（Drain 删掉库建的消费者、重建后 DeliverAll）都把流里留存的签到事件重放一遍。
func TestQueueConsumerSurvivesDrainAndDoesNotReplay(t *testing.T) {
	_, url := startJetStream(t)

	// 第一次启动之前就有的历史消息不投（新建的消费者只投新消息）
	publish(t, url, 2)
	first := make(chan int, 1)
	go func() { first <- runConsumerProcess(t, url, 1500*time.Millisecond) }()
	time.Sleep(300 * time.Millisecond)
	publish(t, url, 3)
	if got := <-first; got != 3 {
		t.Fatalf("first run received %d, want 3", got)
	}

	// Drain 退出后消费者还在
	nc, js := connectJS(t, url)
	defer nc.Close()
	info, err := js.ConsumerInfo("AEGIS_TEST", "test-signed-in")
	if err != nil {
		t.Fatalf("consumer deleted on drain: %v", err)
	}
	if info.Config.MaxDeliver != queueMaxDeliver || info.Config.DeliverPolicy != nats.DeliverNewPolicy {
		t.Fatalf("unexpected consumer config: %+v", info.Config)
	}

	// 停机期间发的照收，已经 Ack 的不重放
	publish(t, url, 2)
	if got := runConsumerProcess(t, url, time.Second); got != 2 {
		t.Fatalf("restart received %d, want 2 (no replay of acked messages)", got)
	}
}

// 以前的版本由库建的消费者（DeliverAll、没有重投上限）原样沿用，只补上上限，不重建也不重放。
func TestQueueConsumerAdoptsLibraryCreatedConsumer(t *testing.T) {
	_, url := startJetStream(t)
	nc, js := connectJS(t, url)
	defer nc.Close()
	if _, err := js.AddConsumer("AEGIS_TEST", &nats.ConsumerConfig{
		Durable: "test-signed-in", DeliverSubject: nats.NewInbox(), DeliverGroup: "test-signed-in",
		FilterSubject: "user.signed_in", DeliverPolicy: nats.DeliverAllPolicy, AckPolicy: nats.AckExplicitPolicy,
	}); err != nil {
		t.Fatal(err)
	}
	if err := ensureQueueConsumer(js, "AEGIS_TEST", "user.signed_in", "test-signed-in"); err != nil {
		t.Fatal(err)
	}
	info, err := js.ConsumerInfo("AEGIS_TEST", "test-signed-in")
	if err != nil {
		t.Fatal(err)
	}
	if info.Config.MaxDeliver != queueMaxDeliver || info.Config.AckWait != queueAckWait {
		t.Fatalf("limits not applied: %+v", info.Config)
	}
}

func TestQueueRetryDelaysGrowAndCap(t *testing.T) {
	cases := map[uint64]time.Duration{0: time.Second, 1: time.Second, 2: 5 * time.Second, 5: 10 * time.Minute, 20: 10 * time.Minute}
	for delivered, want := range cases {
		if got := queueRetryDelay(delivered); got != want {
			t.Errorf("queueRetryDelay(%d) = %v, want %v", delivered, got, want)
		}
	}
}
