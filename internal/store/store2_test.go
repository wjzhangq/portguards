package store

import (
	"errors"
	"testing"
	"time"
)

func TestAPITokens(t *testing.T) {
	s := openTest(t)
	s.CreateUser(ctx, "admin", true)
	exp := time.Now().Add(time.Hour).Truncate(time.Second)
	id, err := s.CreateAPIToken(ctx, "ext", "h", "admin", exp)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.APITokenByHash(ctx, "h")
	if err != nil || tok.ID != id || tok.Itcode != "admin" || !tok.ExpiresAt.Equal(exp) {
		t.Fatalf("%+v %v", tok, err)
	}
	if err := s.SetAPITokenStatus(ctx, id, TokenRevoked); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListAPITokens(ctx)
	if len(list) != 1 || list[0].Status != TokenRevoked {
		t.Fatalf("%+v", list)
	}
}

func TestClients(t *testing.T) {
	s := openTest(t)
	c := &Client{
		MAC: "00:16:3e:01:02:03", ClientIP: "10.0.0.5", MachineID: "m1", Hostname: "web-01",
		Policy: []byte(`{"default_mode":"allow"}`), Revision: 42, HasPolicy: true,
		Interfaces: []byte(`[]`), Capabilities: []byte(`{}`), ProtectedPorts: []byte(`[22]`),
	}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	if c.ID == "" || c.CreatedAt.IsZero() || c.Approval != ApprovalPending {
		t.Fatalf("id/created not set: %+v", c)
	}
	dup := *c
	if err := s.CreateClient(ctx, &dup); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate mac: %v", err)
	}
	sameIP := &Client{MAC: "00:16:3e:01:02:04", ClientIP: "10.0.0.5", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, sameIP); err != nil {
		t.Fatalf("client_ip is no longer unique: %v", err)
	}
	s.DeleteClient(ctx, sameIP.ID)
	got, err := s.ClientByMAC(ctx, "00:16:3e:01:02:03")
	if err != nil || got.ID != c.ID || string(got.Policy) != `{"default_mode":"allow"}` {
		t.Fatalf("%+v %v", got, err)
	}
	got.Hostname = "web-02"
	got.Revision = 43
	got.AppliedRevision = 43
	got.AckedSeq = 7
	got.Remark = "db"
	got.SelfService = true
	got.HasPolicy = false
	got.Approval, got.ApprovedBy, got.ApprovedAt = ApprovalApproved, "admin", time.Unix(1700000000, 0)
	if err := s.UpdateClient(ctx, got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.ClientByID(ctx, c.ID)
	if again.Hostname != "web-02" || again.Revision != 43 || again.AckedSeq != 7 || !again.SelfService || again.Remark != "db" || again.HasPolicy ||
		again.Approval != ApprovalApproved || again.ApprovedBy != "admin" || again.ApprovedAt.Unix() != 1700000000 {
		t.Fatalf("update lost: %+v", again)
	}
	if err := s.UpdateClientFields(ctx, c.ID, Fields{"has_policy": true, "revision": 50}); err != nil {
		t.Fatal(err)
	}
	if again, _ = s.ClientByID(ctx, c.ID); !again.HasPolicy || again.Revision != 50 {
		t.Fatalf("fields update: %+v", again)
	}
	again.Commands = []byte(`["proc_find"]`)
	if err := s.UpdateClient(ctx, again); err != nil {
		t.Fatal(err)
	}
	if again, _ = s.ClientByID(ctx, c.ID); string(again.Commands) != `["proc_find"]` {
		t.Fatalf("commands: %s", again.Commands)
	}
	again.Commands = nil
	if err := s.UpdateClient(ctx, again); err != nil {
		t.Fatal(err)
	}
	if again, _ = s.ClientByID(ctx, c.ID); len(again.Commands) != 0 {
		t.Fatalf("commands not cleared: %s", again.Commands)
	}
	if err := s.UpdateClientFields(ctx, c.ID, Fields{"id": "x"}); err == nil {
		t.Fatal("id must not be updatable")
	}
	list, _ := s.ListClients(ctx)
	if len(list) != 1 {
		t.Fatal(list)
	}
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClientByID(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestApplications(t *testing.T) {
	s := openTest(t)
	c := &Client{ClientIP: "10.0.0.5", Policy: []byte(`{}`)}
	s.CreateClient(ctx, c)
	now := time.Now().Truncate(time.Second)
	a := &Application{Itcode: "bob", ClientID: c.ID, Port: 8080, TargetType: "mac",
		TargetValue: "aa:bb:cc:dd:ee:01", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := s.CreateApplication(ctx, a); err != nil || a.ID == 0 {
		t.Fatal(err)
	}
	hit := now.Add(10 * time.Minute)
	if err := s.UpdateApplicationHit(ctx, a.ID, hit, hit.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	mine, _ := s.ApplicationsByUser(ctx, "bob")
	if len(mine) != 1 || !mine[0].LastHitAt.Equal(hit) {
		t.Fatalf("%+v", mine)
	}
	exp, _ := s.ExpiredApplications(ctx, now.Add(2*time.Hour))
	if len(exp) != 1 {
		t.Fatalf("expired: %+v", exp)
	}
	found, err := s.ApplicationByTarget(ctx, c.ID, 8080, "mac", "aa:bb:cc:dd:ee:01")
	if err != nil || found.ID != a.ID {
		t.Fatalf("by target: %v", err)
	}
	counts, _ := s.CountApplicationsByUser(ctx)
	if counts["bob"] != 1 {
		t.Fatal(counts)
	}
	if err := s.DeleteApplication(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
}
