package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestWelcomeMetricsIntervalDefault(t *testing.T) {
	e := newEnv(t)
	a := e.dial()
	a.Send("hello", hello("10.0.0.9", "m9", 41, 125))
	e.approveNext(a)
	var wel Welcome
	mustMsg(t)(a.Expect("welcome", wait)).Decode(&wel)
	if wel.MetricsIntervalSecs != 0 {
		t.Fatalf("interval %d", wel.MetricsIntervalSecs)
	}
}

func TestMetricsIntervalOfflineWelcome(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", metricsCmds)
	id := e.clientID("10.0.0.8")
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	off, err := e.hub.SetMetricsInterval(context.Background(), id, "admin", 3600)
	if err != nil || !off {
		t.Fatal(err, off)
	}
	b := e.dial()
	b.Send("hello", hello("10.0.0.8", "m-10.0.0.8", 42, 126))
	var wel Welcome
	mustMsg(t)(b.Expect("welcome", wait)).Decode(&wel)
	if wel.MetricsIntervalSecs != 3600 {
		t.Fatalf("%+v", wel)
	}
}

func TestMetricsIntervalSavedAfterAck(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", metricsCmds)
	id := e.clientID("10.0.0.8")
	ch := replyMetrics(t, a, func(cmd map[string]any) error {
		if cmd["cmd"] != "metrics_interval" || cmd["revision"] != nil {
			return fmt.Errorf("cmd %v", cmd)
		}
		args, _ := cmd["args"].(map[string]any)
		if args["secs"] != float64(300) {
			return fmt.Errorf("secs %v", args)
		}
		return nil
	}, map[string]any{"ok": true, "revision": 42})
	off, err := e.hub.SetMetricsInterval(context.Background(), id, "admin", 300)
	if err != nil || off {
		t.Fatal(err, off)
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	row, _ := e.st.ClientByID(context.Background(), id)
	if row.MetricsIntervalSecs != 300 {
		t.Fatal(row.MetricsIntervalSecs)
	}
}

func TestMetricsIntervalRejectKeepsStored(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", metricsCmds)
	id := e.clientID("10.0.0.8")
	ch := replyMetrics(t, a, func(map[string]any) error { return nil },
		map[string]any{"ok": false, "error": map[string]any{"code": "invalid_argument", "message": "no"}})
	if _, err := e.hub.SetMetricsInterval(context.Background(), id, "admin", 300); err == nil {
		t.Fatal("expected reject")
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	row, _ := e.st.ClientByID(context.Background(), id)
	if row.MetricsIntervalSecs != 0 {
		t.Fatal(row.MetricsIntervalSecs)
	}
}

func TestMetricsIntervalUnsupported(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", func(h map[string]any) { h["commands"] = []string{"list"} })
	id := e.clientID("10.0.0.8")
	_, err := e.hub.SetMetricsInterval(context.Background(), id, "admin", 300)
	if !errors.Is(err, ErrUnsupportedCommand) {
		t.Fatal(err)
	}
	row, _ := e.st.ClientByID(context.Background(), id)
	if row.MetricsIntervalSecs != 0 {
		t.Fatal(row.MetricsIntervalSecs)
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("command was sent")
	}
}

func TestMetricsReportDropsInvalid(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", metricsCmds)
	id := e.clientID("10.0.0.8")
	a.Send("metrics_report", map[string]any{"collected_at": "bad"})
	a.Send("sampling_health", map[string]any{"available": true, "nflog_group": 3, "access_rate": 5,
		"access_events_enabled": true, "overruns": 1})
	eventually(t, func() bool {
		_, ok, err := e.st.SamplingHealth(context.Background(), id)
		return err == nil && ok
	})
	if _, err := e.st.HostMetrics(context.Background(), id); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	a.Send("metrics_report", metricsBody())
	eventually(t, func() bool {
		m, err := e.st.HostMetrics(context.Background(), id)
		return err == nil && m.Load1 == 0.5 && m.MemUsage != nil
	})
}

func TestQueryMetricsStoresSnapshot(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.8", metricsCmds)
	id := e.clientID("10.0.0.8")
	body := metricsBody()
	body["type"] = "metrics"
	ch := replyMetrics(t, a, func(cmd map[string]any) error {
		if cmd["cmd"] != "metrics" || cmd["revision"] != nil {
			return fmt.Errorf("cmd %v", cmd)
		}
		return nil
	}, map[string]any{"ok": true, "result": body})
	got, err := e.hub.QueryMetrics(context.Background(), id, "admin")
	if err != nil || got.Load1 != 0.5 {
		t.Fatal(err, got.Load1)
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	stored, err := e.st.HostMetrics(context.Background(), id)
	if err != nil || stored.NetRxToday != 10 || stored.GPUUsage != nil {
		t.Fatalf("%+v %v", stored, err)
	}
}

func metricsCmds(h map[string]any) {
	h["commands"] = []string{"metrics", "metrics_interval"}
}

func replyMetrics(t *testing.T, a *hubtest.Agent, check func(map[string]any) error, body map[string]any) <-chan error {
	t.Helper()
	ch := make(chan error, 1)
	go func() {
		m, err := a.Expect("cmd", wait)
		if err != nil {
			ch <- err
			return
		}
		var cmd map[string]any
		if json.Unmarshal(m.Data, &cmd) != nil {
			ch <- errors.New("cmd json")
			return
		}
		if err := check(cmd); err != nil {
			ch <- err
			return
		}
		a.SendReply("cmd_result", "r-"+m.ID, m.ID, body)
		ch <- nil
	}()
	return ch
}

func metricsBody() map[string]any {
	return map[string]any{
		"collected_at": "2026-12-16T02:00:00Z", "boot_id": "boot-1",
		"cpu":    map[string]any{"load1": 0.5, "load5": 0.4, "load15": 0.3, "usage": nil},
		"memory": map[string]any{"total_bytes": 8, "available_bytes": 2},
		"swap":   map[string]any{"total_bytes": 4, "free_bytes": 4},
		"disks": map[string]any{
			"hardware_bytes": 512, "read_bps": nil, "write_bps": nil,
			"filesystems":   []any{map[string]any{"mount": "/", "fstype": "ext4", "dev": "8:1", "size_bytes": 8, "used_bytes": 2, "avail_bytes": 5}},
			"block_devices": []any{map[string]any{"name": "sda", "size_bytes": 512}},
		},
		"network": map[string]any{
			"rx_bytes": 100, "tx_bytes": 50, "rx_bps": nil, "tx_bps": nil,
			"rx_bytes_today": 10, "tx_bytes_today": 4, "day": "2026-12-16",
			"nics": []any{map[string]any{"name": "eth0", "rx_bytes": 100, "tx_bytes": 50, "rx_bps": nil, "tx_bps": nil}},
		},
		"gpus": []any{},
	}
}
