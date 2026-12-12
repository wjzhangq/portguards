package hub

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBucket(t *testing.T) {
	t0 := time.Unix(1000, 0)
	b := newBucket(10, 3, t0)
	for i := 0; i < 3; i++ {
		if !b.take(t0) {
			t.Fatalf("take %d within burst failed", i)
		}
	}
	if b.take(t0) {
		t.Fatal("take beyond burst must fail")
	}
	if !b.take(t0.Add(100 * time.Millisecond)) {
		t.Fatal("one token should refill after 100ms at 10/s")
	}
	if b.take(t0.Add(100 * time.Millisecond)) {
		t.Fatal("only one token refilled")
	}
	// refill is capped at burst
	later := t0.Add(time.Hour)
	for i := 0; i < 3; i++ {
		if !b.take(later) {
			t.Fatalf("take %d after long idle failed", i)
		}
	}
	if b.take(later) {
		t.Fatal("refill must be capped at burst")
	}
}

func TestRateLimitExceeded(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.MsgRate, o.MsgBurst = 10, 5 })
	a := e.join("10.0.0.5", "m1")
	for i := 0; i < 50; i++ {
		a.Send("event", map[string]any{"idx": i})
	}
	code, err := a.Closed(wait)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1008 {
		t.Fatalf("close code %d, want 1008 (%v)", code, a.ReadErr())
	}
}

func TestQueueBytesLimit(t *testing.T) {
	e := newEnv(t, func(o *Options) {
		o.MaxQueueBytes = 64 << 10
		o.MsgRate, o.MsgBurst = 1e6, 1e6
	})
	a := e.join("10.0.0.5", "m1")
	a.Send("op", pgctlOp(127, 42, addWL))
	mustMsg(t)(a.Expect("op_ack", wait))
	// base_revision behind: the worker syncs inline and waits for the reply
	a.Send("op", pgctlOp(128, 42, `{"cmd":"set_mode","port":9000,"mode":"allow","force":false,"keep_established":false}`))
	mustMsg(t)(a.Expect("op_ack", wait))
	mustMsg(t)(a.Expect("sync", wait))
	pad := strings.Repeat("x", 10<<10)
	for i := 0; i < 20; i++ {
		a.Send("ports_report", map[string]any{"ports": []any{}, "pad": pad})
	}
	code, err := a.Closed(wait)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1013 {
		t.Fatalf("close code %d, want 1013", code)
	}
}

func TestLockCleanupAndCancel(t *testing.T) {
	e := newEnv(t)
	h := e.hub
	unlock, err := h.lock(context.Background(), "client-1")
	if err != nil || h.lockCount() != 1 {
		t.Fatalf("lock: err=%v count=%d", err, h.lockCount())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := h.lock(ctx, "client-1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked lock: %v, want DeadlineExceeded", err)
	}
	unlock()
	unlock() // idempotent
	if n := h.lockCount(); n != 0 {
		t.Fatalf("lock entries leaked: %d", n)
	}
}
