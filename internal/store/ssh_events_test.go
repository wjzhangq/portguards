package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestSSHEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:03", ClientIP: "10.0.0.5", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	evs := []SSHEvent{
		{Seq: 1, At: base, Result: "success", User: "deploy", SrcIP: "10.0.0.20", SrcPort: 5000, Method: "publickey",
			KeyFingerprint: "SHA256:x", SSHDPid: 10, ReceivedAt: base},
		{Seq: 2, At: base.Add(time.Minute), Result: "failure", User: "admin", SrcIP: "203.0.113.7", SrcPort: 4000,
			Method: "password", Reason: "invalid_user", SSHDPid: 11, ReceivedAt: base},
	}
	if err := s.AddSSHEvents(ctx, c.ID, evs, 2, 3); err != nil {
		t.Fatal(err)
	}
	// retransmission is ignored and never lowers the acked seq
	if err := s.AddSSHEvents(ctx, c.ID, evs[:1], 1, 0); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ClientByID(ctx, c.ID)
	if got.SSHAckedSeq != 2 || got.SSHDropped != 3 {
		t.Fatalf("client counters: %+v", got)
	}
	all, total, err := s.QuerySSHEvents(ctx, c.ID, SSHFilter{})
	if err != nil || total != 2 || len(all) != 2 || all[0].Seq != 2 || all[1].KeyFingerprint != "SHA256:x" {
		t.Fatalf("query all: %+v %d %v", all, total, err)
	}
	fail, total, _ := s.QuerySSHEvents(ctx, c.ID, SSHFilter{Result: "failure", SrcIP: "203.0.113.7"})
	if total != 1 || fail[0].Reason != "invalid_user" {
		t.Fatalf("filter: %+v", fail)
	}
	if _, total, _ := s.QuerySSHEvents(ctx, c.ID, SSHFilter{From: base.Add(30 * time.Second), User: "deploy"}); total != 0 {
		t.Fatalf("time+user filter: %d", total)
	}
	if page, total, _ := s.QuerySSHEvents(ctx, c.ID, SSHFilter{Limit: 1, Offset: 1}); total != 2 || len(page) != 1 || page[0].Seq != 1 {
		t.Fatalf("page: %+v", page)
	}
	if n, _ := s.PurgeSSHEvents(ctx, base.Add(time.Second)); n != 2 {
		t.Fatalf("purge: %d", n)
	}
	if err := s.AddSSHEvents(ctx, "agt_missing", nil, 1, 0); err != ErrNotFound {
		t.Fatalf("missing client: %v", err)
	}
}

func TestDeleteClientRemovesSSHEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:03", Policy: []byte(`{}`)}
	s.CreateClient(ctx, c)
	s.AddSSHEvents(ctx, c.ID, []SSHEvent{{Seq: 1, At: time.Now(), Result: "success", ReceivedAt: time.Now()}}, 1, 0)
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := s.QuerySSHEvents(ctx, c.ID, SSHFilter{}); total != 0 {
		t.Fatalf("events left: %d", total)
	}
}

// TestMigrateLegacyClients upgrades a version-3 database: existing clients
// become approved without a MAC and their applications survive the rebuild.
func TestMigrateLegacyClients(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`)
	for i, name := range []string{"001_init.sql", "002_client_has_policy.sql", "003_address_book.sql"} {
		body, _ := migrations.ReadFile("migrations/" + name)
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatal(name, err)
		}
		db.Exec(`INSERT INTO schema_migrations VALUES (?, 0)`, i+1)
	}
	if _, err := db.Exec(`INSERT INTO clients (id, client_ip, policy, token_id, created_at) VALUES ('agt_old', '10.0.0.5', '{}', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO applications (itcode, client_id, port, target_type, target_value, created_at, expires_at)
		VALUES ('bob', 'agt_old', 8080, 'ip', '10.0.0.9', 1, 2)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.LegacyClientByIP(ctx, "10.0.0.5")
	if err != nil || c.ID != "agt_old" || c.Approval != ApprovalApproved || c.MAC != "" {
		t.Fatalf("legacy client: %+v %v", c, err)
	}
	if apps, _ := s.ApplicationsByUser(ctx, "bob"); len(apps) != 1 {
		t.Fatalf("applications lost: %+v", apps)
	}
	var fk int
	s.DB.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatal("foreign keys must be enabled after migration")
	}
}
