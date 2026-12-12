package policy

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHostListsSurviveModeChange(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_add","scope":"host","kind":"whitelist","target":{"ip":"10.9.0.0/16"},"comment":"corp"}`, Opts{})
	if err != nil || len(q.PublicWhitelist) != 1 || q.PublicWhitelist[0].Comment != "corp" {
		t.Fatalf("%v %+v", err, q.PublicWhitelist)
	}
	q, err = apply(t, q, `{"cmd":"list_add","scope":"host","kind":"blacklist","target":{"ip":"203.0.113.50"},"ttl_secs":3600}`, Opts{})
	if err != nil || len(q.PublicBlacklist) != 1 || !q.PublicBlacklist[0].ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("%v %+v", err, q.PublicBlacklist)
	}
	q, err = apply(t, q, `{"cmd":"set_mode","port":8080,"mode":"monitor","force":true}`, Opts{})
	if err != nil || len(q.Port(8080).Whitelist) != 0 || len(q.PublicWhitelist) != 1 || len(q.PublicBlacklist) != 1 {
		t.Fatalf("mode change dropped host lists: %v", err)
	}
}

func TestHostListRejects(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_add","scope":"host","kind":"whitelist","target":{"ip":"10.9.0.0/16"}}`, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	bad := []string{
		`{"cmd":"list_add","scope":"host","kind":"whitelist","target":{"ip":"10.9.0.8"}}`,
		`{"cmd":"list_add","scope":"host","kind":"blacklist","target":{"mac":"00:11:22:33:44:55"}}`,
		`{"cmd":"list_add","scope":"host","kind":"whitelist","target":{"ip":"9.9.9.9"},"ttl_secs":5}`,
		`{"cmd":"set_mode","scope":"host","port":8080,"mode":"allow","force":true}`,
		`{"cmd":"list_add","scope":"zone","kind":"whitelist","target":{"ip":"9.9.9.9"}}`,
		`{"cmd":"list_rm","scope":"host","kind":"other","sel":{"index":1}}`,
	}
	for _, req := range bad {
		if _, err := apply(t, q, req, Opts{}); !IsCode(err, CodeInvalidArgument) {
			t.Errorf("%s: %v", req, err)
		}
	}
}

func TestHostListRemove(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_add","scope":"host","kind":"blacklist","target":{"ip":"203.0.113.50"}}`, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	q, err = apply(t, q, `{"cmd":"list_add","scope":"host","kind":"blacklist","target":{"mac":"aa:bb:cc:dd:ee:10"}}`, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	q, err = apply(t, q, `{"cmd":"list_rm","scope":"host","kind":"blacklist","sel":{"value":{"ip":"203.0.113.50"}}}`, Opts{})
	if err != nil || len(q.PublicBlacklist) != 1 || q.PublicBlacklist[0].MAC != "aa:bb:cc:dd:ee:10" {
		t.Fatalf("%v %+v", err, q.PublicBlacklist)
	}
	if _, err := apply(t, q, `{"cmd":"list_rm","scope":"host","kind":"blacklist","sel":{"index":3}}`, Opts{}); !IsCode(err, CodeNotFound) {
		t.Fatalf("missing: %v", err)
	}
	q, err = apply(t, q, `{"cmd":"list_rm","scope":"host","kind":"blacklist","sel":{"index":1}}`, Opts{})
	if err != nil || q.PublicBlacklist != nil {
		t.Fatalf("empty: %v %+v", err, q.PublicBlacklist)
	}
}

func TestHostArgsOmitPort(t *testing.T) {
	r, err := ParseCmd([]byte(`{"cmd":"list_add","args":{"scope":"host","kind":"whitelist","target":{"ip":"10.9.0.0/16"},"keep_established":false,"force":false}}`))
	if err != nil || !r.Args.Host() || r.Args.Port != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	b, _ := json.Marshal(r.ArgsMap())
	want := `{"force":false,"keep_established":false,"kind":"whitelist","scope":"host","target":{"ip":"10.9.0.0/16"}}`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
}

func TestDropExpiredPublicBlacklist(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_add","scope":"host","kind":"blacklist","target":{"ip":"203.0.113.50"},"ttl_secs":3600}`, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	keep := now.Add(2 * time.Hour)
	q.PublicBlacklist = append(q.PublicBlacklist, Rule{Target: Target{IP: "198.51.100.9"}, ExpiresAt: &keep})
	warnings := DropExpired(&q, now.Add(90*time.Minute))
	if len(q.PublicBlacklist) != 1 || q.PublicBlacklist[0].IP != "198.51.100.9" || len(warnings) != 1 {
		t.Fatalf("%+v %v", q.PublicBlacklist, warnings)
	}
	if !strings.Contains(warnings[0], "public blacklist") {
		t.Fatalf("warning: %v", warnings)
	}
}

func TestValidatePublicLists(t *testing.T) {
	p := base(t)
	p.PublicWhitelist = []Rule{{Target: Target{IP: "9.9.9.9"}}}
	p.PublicBlacklist = []Rule{{Target: Target{IP: "9.9.9.9"}}}
	if err := Validate(p, Ctx{}); err != nil {
		t.Fatalf("both lists may name the same target: %v", err)
	}
	exp := now
	p.PublicWhitelist[0].ExpiresAt = &exp
	if err := Validate(p, Ctx{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("expires on whitelist: %v", err)
	}
	p = base(t)
	p.PublicWhitelist = make([]Rule, MaxRules+1)
	if err := Validate(p, Ctx{}); !IsCode(err, CodeInvalidArgument) || !strings.Contains(err.Error(), "public whitelist") {
		t.Fatalf("cap: %v", err)
	}
}
