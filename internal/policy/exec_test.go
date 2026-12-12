package policy

import "testing"

func portPolicy() Policy {
	p := Empty()
	p.Ports = []Port{
		{Port: 8080, Mode: Deny, MacOnly: true, Whitelist: []Rule{{Target: Target{IP: "10.0.0.0/24"}}}},
		{Port: 9000, Mode: Monitor, Sampling: &Sampling{Enabled: boolPtr(true), Rate: intPtr(50)}},
	}
	p.PublicWhitelist = []Rule{{Target: Target{IP: "10.9.0.0/16"}}}
	return p
}

func boolPtr(v bool) *bool { return &v }
func intPtr(v int) *int    { return &v }

func obsRow(port int, mode Mode, wl, bl int) ObservedPort {
	return ObservedPort{Port: port, Mode: mode, Configured: true, MacOnly: port == 8080,
		Whitelist: wl, Blacklist: bl, PublicWhitelist: intPtr(1), PublicBlacklist: intPtr(0),
		Sampling: &Sampling{Enabled: boolPtr(true), Rate: intPtr(50)}}
}

func TestExecutionPendingUntilApplied(t *testing.T) {
	p := portPolicy()
	obs := &Observation{Revision: 4, Ports: []ObservedPort{obsRow(8080, Deny, 1, 0), obsRow(9000, Monitor, 0, 0)}}
	ports, public := Execution(p, 5, 4, obs)
	if public.Status != ExecPending || len(ports) != 2 || ports[0].Status != ExecPending || ports[1].Port != 9000 {
		t.Fatalf("ports %+v public %+v", ports, public)
	}
}

func TestExecutionUnknownWithoutFreshReport(t *testing.T) {
	p := portPolicy()
	ports, public := Execution(p, 5, 5, nil)
	if public.Status != ExecUnknown || ports[0].Status != ExecUnknown || ports[0].Detail == "" {
		t.Fatalf("%+v %+v", ports, public)
	}
	stale := &Observation{Revision: 4, Ports: []ObservedPort{obsRow(8080, Deny, 1, 0)}}
	ports, public = Execution(p, 5, 5, stale)
	if ports[0].Status != ExecUnknown || public.Status != ExecUnknown {
		t.Fatalf("stale: %+v %+v", ports, public)
	}
}

func TestExecutionAppliedWhenClientMatches(t *testing.T) {
	p := portPolicy()
	obs := &Observation{Revision: 5, Ports: []ObservedPort{obsRow(8080, Deny, 1, 0), obsRow(9000, Monitor, 0, 0)}}
	ports, public := Execution(p, 5, 5, obs)
	if public.Status != ExecApplied || ports[0].Status != ExecApplied || ports[1].Status != ExecApplied {
		t.Fatalf("ports %+v public %+v", ports, public)
	}
	if ports[0].Detail != "" || public.Detail != "" {
		t.Fatalf("details: %+v %+v", ports[0], public)
	}
}

func TestExecutionDiverged(t *testing.T) {
	p := portPolicy()
	rows := []ObservedPort{obsRow(8080, Allow, 1, 0), obsRow(9000, Monitor, 0, 0)}
	rows[0].Configured = true
	ports, _ := Execution(p, 5, 5, &Observation{Revision: 5, Ports: rows})
	if ports[0].Status != ExecDiverged || ports[0].Detail != "mode is allow, server has deny" {
		t.Fatalf("mode: %+v", ports[0])
	}
	rows[0].Mode = Deny
	rows[0].Configured = false
	ports, _ = Execution(p, 5, 5, &Observation{Revision: 5, Ports: rows})
	if ports[0].Detail != "not configured on the client" {
		t.Fatalf("configured: %+v", ports[0])
	}
	rows[0].Configured = true
	rows[0].MacOnly = false
	ports, _ = Execution(p, 5, 5, &Observation{Revision: 5, Ports: rows})
	if ports[0].Detail != "mac_only is false, server has true" {
		t.Fatalf("mac: %+v", ports[0])
	}
	rows[0].MacOnly = true
	rows[0].Whitelist = 0
	ports, _ = Execution(p, 5, 5, &Observation{Revision: 5, Ports: rows})
	if ports[0].Detail != "whitelist count is 0, server has 1" {
		t.Fatalf("whitelist: %+v", ports[0])
	}
	rows = []ObservedPort{obsRow(9000, Monitor, 0, 2)}
	ports, _ = Execution(p, 5, 5, &Observation{Revision: 5, Ports: rows})
	if ports[0].Detail != "not reported by the client" || ports[1].Detail != "blacklist count is 2, server has 0" {
		t.Fatalf("%+v", ports)
	}
}

func TestExecutionSamplingAndPublicLists(t *testing.T) {
	p := portPolicy()
	row := obsRow(9000, Monitor, 0, 0)
	row.Sampling = &Sampling{Enabled: boolPtr(true), Rate: intPtr(10)}
	ports, public := Execution(p, 5, 5, &Observation{Revision: 5, Ports: []ObservedPort{obsRow(8080, Deny, 1, 0), row}})
	if ports[1].Detail != "sampling rate is 10, server has 50" {
		t.Fatalf("sampling: %+v", ports[1])
	}
	off := obsRow(9000, Monitor, 0, 0)
	off.Sampling = &Sampling{Enabled: boolPtr(false), Rate: intPtr(50)}
	ports, _ = Execution(p, 5, 5, &Observation{Revision: 5, Ports: []ObservedPort{obsRow(8080, Deny, 1, 0), off}})
	if ports[1].Detail != "sampling enabled is false, server has true" {
		t.Fatalf("enabled: %+v", ports[1])
	}
	bare := []ObservedPort{obsRow(8080, Deny, 1, 0), obsRow(9000, Monitor, 0, 0)}
	bare[0].PublicWhitelist, bare[0].PublicBlacklist = nil, nil
	bare[1].PublicWhitelist, bare[1].PublicBlacklist = nil, nil
	_, public = Execution(p, 5, 5, &Observation{Revision: 5, Ports: bare})
	if public.Status != ExecUnknown {
		t.Fatalf("omitted host lists: %+v", public)
	}
	bad := []ObservedPort{obsRow(8080, Deny, 1, 0), obsRow(9000, Monitor, 0, 0)}
	bad[0].PublicWhitelist = intPtr(0)
	bad[1].PublicWhitelist = intPtr(0)
	_, public = Execution(p, 5, 5, &Observation{Revision: 5, Ports: bad})
	if public.Status != ExecDiverged || public.Detail != "public whitelist count is 0, server has 1" {
		t.Fatalf("public: %+v", public)
	}
}
