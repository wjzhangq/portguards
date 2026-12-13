package hub

import (
	"context"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
)

func replyProcFind(t *testing.T, a *hubtest.Agent, names []string) {
	t.Helper()
	m := mustMsg(t)(a.Expect("cmd", wait))
	var cmd struct {
		Cmd  string `json:"cmd"`
		Args struct {
			Names []string `json:"names"`
		} `json:"args"`
	}
	if err := m.Decode(&cmd); err != nil || cmd.Cmd != "proc_find" {
		t.Fatalf("proc_find cmd: %s %v", m.Data, err)
	}
	if len(cmd.Args.Names) != len(names) {
		t.Fatalf("names: %v", cmd.Args.Names)
	}
	for i, name := range names {
		if cmd.Args.Names[i] != name {
			t.Fatalf("names: %v", cmd.Args.Names)
		}
	}
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, map[string]any{
		"ok": true,
		"result": map[string]any{"type": "proc_find", "results": []any{
			map[string]any{"name": "R7 Agent", "truncated": false, "procs": []any{
				map[string]any{"pid": 20, "ppid": 1, "name": "R7 Agent", "cmdline": "R7 Agent --run",
					"container": nil, "start_time": "2026-12-01T03:30:00Z"},
				map[string]any{"pid": 10, "ppid": 1, "name": "R7 Agent", "cmdline": "R7 Agent",
					"container": nil, "start_time": "2026-12-01T03:00:00Z"},
			}},
			map[string]any{"name": "Sentinel One", "truncated": false, "procs": []any{}},
		}},
	})
}

func TestFindProcsAll(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.ReplyTimeout = 300 * time.Millisecond })
	fixed := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	e.hub.now = func() time.Time { return fixed }
	withFind := func(h map[string]any) { h["commands"] = []string{"proc_find", "list", "upgrade"} }
	running := e.joinWith("10.0.0.1", withFind)
	plain := e.joinWith("10.0.0.2", nil)
	offline := e.joinWith("10.0.0.3", withFind)
	offline.Close()
	eventually(t, func() bool { return !e.hub.Online(e.clientID("10.0.0.3")) })
	slow := e.joinWith("10.0.0.4", withFind)
	pending := e.dial()
	pending.Send("hello", hello("10.0.0.9", "pending", 0, 0))
	mustMsg(t)(pending.Expect("pending", wait))

	done := make(chan struct{})
	go func() {
		defer close(done)
		replyProcFind(t, running, []string{"R7 Agent", "Sentinel One"})
	}()
	report, err := e.hub.FindProcsAll(context.Background(), "bob", []string{"R7 Agent", "R7 Agent", "Sentinel One"})
	<-done
	if err != nil {
		t.Fatal(err)
	}
	assertProcFind(t, report)
	if _, err := plain.Recv(100 * time.Millisecond); err == nil {
		t.Fatal("baseline client was queried")
	}
	if m, err := slow.Recv(time.Second); err != nil || m.Type != "cmd" {
		t.Fatalf("timeout client should have been queried: %v", err)
	}
}

func assertProcFind(t *testing.T, report ProcFindReport) {
	t.Helper()
	if len(report.Names) != 2 || report.Names[0] != "R7 Agent" || report.Names[1] != "Sentinel One" {
		t.Fatalf("names: %v", report.Names)
	}
	if len(report.Machines) != 4 {
		t.Fatalf("machines: %+v", report.Machines)
	}
	byIP := map[string]ProcMachine{}
	for _, m := range report.Machines {
		byIP[m.ClientIP] = m
	}
	assertRunning(t, byIP["10.0.0.1"])
	if byIP["10.0.0.2"].Status != procStatusUnsupported || !byIP["10.0.0.2"].Online {
		t.Fatalf("baseline: %+v", byIP["10.0.0.2"])
	}
	if byIP["10.0.0.3"].Status != procStatusOffline || byIP["10.0.0.3"].Online {
		t.Fatalf("offline: %+v", byIP["10.0.0.3"])
	}
	if byIP["10.0.0.4"].Status != procStatusError || byIP["10.0.0.4"].Error != "timeout" {
		t.Fatalf("timeout: %+v", byIP["10.0.0.4"])
	}
	if _, ok := byIP["10.0.0.9"]; ok {
		t.Fatal("pending client was queried")
	}
}

func assertRunning(t *testing.T, got ProcMachine) {
	t.Helper()
	if got.Status != procStatusOK || len(got.Results) != 2 {
		t.Fatalf("running: %+v", got)
	}
	agent := got.Results[0]
	if agent.Name != "R7 Agent" || agent.Installed != installedYes || !agent.Running || agent.UptimeSecs == nil || *agent.UptimeSecs != 3600 {
		t.Fatalf("R7 Agent: %+v", agent)
	}
	if len(agent.Procs) != 2 || agent.Procs[1].PID != 10 {
		t.Fatalf("procs: %+v", agent.Procs)
	}
	miss := got.Results[1]
	if miss.Installed != installedUnknown || miss.Running || miss.UptimeSecs != nil || len(miss.Procs) != 0 {
		t.Fatalf("missing: %+v", miss)
	}
}
