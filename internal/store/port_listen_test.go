package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMergeListenClientTimesAndFallback(t *testing.T) {
	at := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	since := at.Add(-time.Hour)
	access := at.Add(-time.Minute)
	closed := at.Add(-10 * time.Minute)

	first := mergeListen(nil, false, []reportedPort{{
		Port: 80, Open: boolPtr(true), ListenSince: &since, LastAccess: &access,
	}}, at)
	got := listenBy(t, first, 80)
	if !got.Listening || !got.ListenSince.Equal(since) || !got.LastAccess.Equal(access) || !got.ClosedAt.IsZero() {
		t.Fatalf("client times on the first report: %+v", got)
	}

	// An already-open port with no times is a baseline, not a start.
	base := mergeListen(nil, false, []reportedPort{{Port: 22, Open: boolPtr(true)}}, at)
	if row := listenBy(t, base, 22); !row.Listening || !row.ListenSince.IsZero() {
		t.Fatalf("baseline must not invent listen_since: %+v", row)
	}

	appeared := mergeListen(base, true, []reportedPort{
		{Port: 22, Open: boolPtr(true)},
		{Port: 77, Open: boolPtr(true)},
	}, at)
	if row := listenBy(t, appeared, 22); !row.ListenSince.IsZero() {
		t.Fatalf("still-open port must keep an unknown start: %+v", row)
	}
	if row := listenBy(t, appeared, 77); !row.Listening || !row.ListenSince.Equal(at) {
		t.Fatalf("sudden open port: %+v", row)
	}

	gone := mergeListen(appeared, true, []reportedPort{{Port: 22, Open: boolPtr(true)}}, at.Add(time.Second))
	if row := listenBy(t, gone, 77); row.Listening || !row.ClosedAt.Equal(at.Add(time.Second)) {
		t.Fatalf("disappeared port: %+v", row)
	}

	explicit := mergeListen(appeared, true, []reportedPort{
		{Port: 22, Open: boolPtr(true)},
		{Port: 77, Open: boolPtr(false), ClosedAt: &closed},
	}, at)
	if row := listenBy(t, explicit, 77); row.Listening || !row.ClosedAt.Equal(closed) {
		t.Fatalf("client closed_at: %+v", row)
	}
	assertReopen(t, gone, at)
}

func assertReopen(t *testing.T, gone []PortListen, at time.Time) {
	t.Helper()
	for i := range gone {
		if gone[i].Port == 77 {
			gone[i].Dismissed = true
		}
	}
	back := mergeListen(gone, true, []reportedPort{
		{Port: 22, Open: boolPtr(true)},
		{Port: 77, Open: boolPtr(true)},
	}, at.Add(2*time.Second))
	row := listenBy(t, back, 77)
	if !row.Listening || !row.ClosedAt.IsZero() || row.Dismissed || !row.ListenSince.Equal(at.Add(2*time.Second)) {
		t.Fatalf("reopen: %+v", row)
	}
}

func TestApplyPortReportPersistsAndDismisses(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:04", ClientIP: "10.0.0.6", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_700_000_100, 0).UTC()
	since := at.Add(-time.Hour)
	raw := reportJSON(t, map[string]any{"port": 80, "open": true, "listen_since": since, "last_access": at})
	if err := s.ApplyPortReport(ctx, c.ID, raw, at); err != nil {
		t.Fatal(err)
	}
	row, err := s.PortListen(ctx, c.ID, 80)
	if err != nil || !row.Listening || !row.ListenSince.Equal(since) || !row.LastAccess.Equal(at) {
		t.Fatalf("stored: %+v %v", row, err)
	}
	later := at.Add(time.Minute)
	if err := s.ApplyPortReport(ctx, c.ID, reportJSON(t, map[string]any{"port": 80, "open": false}), later); err != nil {
		t.Fatal(err)
	}
	row, err = s.PortListen(ctx, c.ID, 80)
	if err != nil || row.Listening || !row.ClosedAt.Equal(later) || !row.LastAccess.Equal(at) {
		t.Fatalf("closed keeps last access: %+v %v", row, err)
	}
	if err := s.DismissPortListen(ctx, c.ID, 80); err != nil {
		t.Fatal(err)
	}
	row, _ = s.PortListen(ctx, c.ID, 80)
	if !row.Dismissed {
		t.Fatalf("dismiss: %+v", row)
	}
	accepted := accessEv("1.2.3.4", at)
	accepted.Port, accepted.Kind = 443, "whitelist_accept"
	rejected := accessEv("5.6.7.8", at.Add(time.Minute))
	rejected.Port, rejected.Kind = 443, "whitelist_miss"
	if err := s.AddAccessEvents(ctx, c.ID, []AccessEvent{accepted, rejected}, 0, at, 0); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestAccessByPort(ctx, c.ID)
	if err != nil || !got[443].Equal(at.Add(time.Minute)) {
		t.Fatalf("rejected attempt must count as last access: %v %v", got, err)
	}
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PortListen(ctx, c.ID, 80); err != ErrNotFound {
		t.Fatalf("delete client: %v", err)
	}
}

func listenBy(t *testing.T, rows []PortListen, port int) PortListen {
	t.Helper()
	for _, row := range rows {
		if row.Port == port {
			return row
		}
	}
	t.Fatalf("port %d missing in %+v", port, rows)
	return PortListen{}
}

func boolPtr(v bool) *bool { return &v }

func reportJSON(t *testing.T, row map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]any{"ports": []any{row}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
