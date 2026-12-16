package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestParseHostMetricsDerivesRates(t *testing.T) {
	got, err := ParseHostMetrics(mustJSON(t, validMetricsBody()), time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got.CPUUsage != nil || got.DiskReadBps != nil || got.NetRxBps != nil || got.GPUUsage != nil {
		t.Fatalf("first sample must keep null rates: %+v", got)
	}
	if !near(deref(got.MemUsage), 0.75) || !near(deref(got.DiskUsage), 0.25) {
		t.Fatalf("usage mem=%v disk=%v", got.MemUsage, got.DiskUsage)
	}
	if got.MemTotal != 8 || got.DiskHardware != 512 || got.NetRxToday != 10 || got.NetDay != "2026-12-16" {
		t.Fatalf("%+v", got)
	}
	if len(got.Filesystems) != 1 || got.Filesystems[0].FSType != "ext4" || len(got.GPUs) != 0 {
		t.Fatalf("detail %+v", got)
	}
}

func TestParseHostMetricsGPUAndRejects(t *testing.T) {
	body := validMetricsBody()
	body["gpus"] = []any{
		gpu(0, 4, 1), gpu(1, 4, 1),
	}
	got, err := ParseHostMetrics(mustJSON(t, body), time.Unix(10, 0))
	if err != nil || got.GPUMemTotal == nil || *got.GPUMemTotal != 8 || !near(deref(got.GPUUsage), 0.25) {
		t.Fatalf("%+v %v", got, err)
	}
	body["gpus"] = []any{}
	body["memory"] = map[string]any{"total_bytes": 0, "available_bytes": 0}
	got, err = ParseHostMetrics(mustJSON(t, body), time.Unix(10, 0))
	if err != nil || got.MemUsage != nil || got.GPUUsage != nil {
		t.Fatalf("zero denom: %+v %v", got, err)
	}
	for _, mutate := range []func(map[string]any){
		func(b map[string]any) { b["memory"] = map[string]any{"total_bytes": 4, "available_bytes": 5} },
		func(b map[string]any) { b["cpu"] = map[string]any{"load1": 0, "load5": 0, "load15": 0, "usage": 1.5} },
		func(b map[string]any) {
			b["disks"].(map[string]any)["filesystems"] = []any{fs("tmpfs", "8:1")}
		},
		func(b map[string]any) {
			b["disks"].(map[string]any)["filesystems"] = []any{fs("ext4", "8:1"), fs("xfs", "8:1")}
		},
	} {
		bad := validMetricsBody()
		mutate(bad)
		if _, err := ParseHostMetrics(mustJSON(t, bad), time.Unix(10, 0)); !errors.Is(err, ErrInvalidMetrics) {
			t.Fatalf("want invalid: %v", err)
		}
	}
}

func TestParseHostMetricsArrayLimit(t *testing.T) {
	body := validMetricsBody()
	list := make([]any, maxMetricsList+1)
	for i := range list {
		list[i] = fs("ext4", fmt.Sprintf("8:%d", i))
	}
	body["disks"].(map[string]any)["filesystems"] = list
	if _, err := ParseHostMetrics(mustJSON(t, body), time.Unix(10, 0)); !errors.Is(err, ErrInvalidMetrics) {
		t.Fatal(err)
	}
}

func TestHostMetricsRoundTrip(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:10", ClientIP: "10.1.0.1", Hostname: "b", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateClientFields(ctx, c.ID, Fields{"approval": ApprovalApproved}); err != nil {
		t.Fatal(err)
	}
	first, err := ParseHostMetrics(mustJSON(t, validMetricsBody()), time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceHostMetrics(ctx, c.ID, first); err != nil {
		t.Fatal(err)
	}
	body := validMetricsBody()
	body["cpu"] = map[string]any{"load1": 1.5, "load5": 1, "load15": 0.5, "usage": 0.5}
	second, err := ParseHostMetrics(mustJSON(t, body), time.Unix(20, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceHostMetrics(ctx, c.ID, second); err != nil {
		t.Fatal(err)
	}
	got, err := s.HostMetrics(ctx, c.ID)
	if err != nil || got.Load1 != 1.5 || got.CPUUsage == nil || !near(*got.CPUUsage, 0.5) || got.BootID != "boot-1" {
		t.Fatalf("%+v %v", got, err)
	}
	if len(got.NICs) != 1 || got.NICs[0].Name != "eth0" || got.BlockDevices[0].Name != "sda" {
		t.Fatalf("detail %+v", got)
	}
}

func TestMetricsIntervalAndList(t *testing.T) {
	s := openTest(t)
	approved := &Client{MAC: "00:16:3e:01:02:11", ClientIP: "10.1.0.2", Hostname: "a", Policy: []byte(`{}`)}
	pending := &Client{MAC: "00:16:3e:01:02:12", ClientIP: "10.1.0.3", Hostname: "z", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, approved); err != nil || s.CreateClient(ctx, pending) != nil {
		t.Fatal(err)
	}
	if err := s.UpdateClientFields(ctx, approved.ID, Fields{"approval": ApprovalApproved}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMetricsInterval(ctx, approved.ID, 60); !errors.Is(err, ErrInvalidMetrics) {
		t.Fatal(err)
	}
	if err := s.SetMetricsInterval(ctx, approved.ID, 300); err != nil {
		t.Fatal(err)
	}
	snap, _ := ParseHostMetrics(mustJSON(t, validMetricsBody()), time.Unix(10, 0))
	if err := s.ReplaceHostMetrics(ctx, approved.ID, snap); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListMetrics(ctx)
	if err != nil || len(rows) != 1 || rows[0].ClientID != approved.ID || rows[0].IntervalSecs != 300 {
		t.Fatalf("%+v %v", rows, err)
	}
	if rows[0].Snapshot == nil || !near(deref(rows[0].Snapshot.MemUsage), 0.75) || rows[0].Snapshot.NetRxToday != 10 {
		t.Fatalf("list snap %+v", rows[0].Snapshot)
	}
	if _, err := s.HostMetrics(ctx, pending.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeleteClient(ctx, approved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HostMetrics(ctx, approved.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func validMetricsBody() map[string]any {
	return map[string]any{
		"collected_at": "2026-12-16T02:00:00Z",
		"boot_id":      "boot-1",
		"cpu":          map[string]any{"load1": 0.5, "load5": 0.4, "load15": 0.3, "usage": nil},
		"memory":       map[string]any{"total_bytes": 8, "available_bytes": 2},
		"swap":         map[string]any{"total_bytes": 4, "free_bytes": 4},
		"disks": map[string]any{
			"hardware_bytes": 512, "read_bps": nil, "write_bps": nil,
			"filesystems":   []any{fs("ext4", "8:1")},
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

func fs(kind, dev string) map[string]any {
	return map[string]any{"mount": "/", "fstype": kind, "dev": dev, "size_bytes": 8, "used_bytes": 2, "avail_bytes": 5}
}

func gpu(index, total, used int) map[string]any {
	return map[string]any{"index": index, "name": "NVIDIA", "mem_total_bytes": total, "mem_used_bytes": used,
		"power_watts": nil, "power_limit_watts": 100}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func deref(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}
	return *p
}
