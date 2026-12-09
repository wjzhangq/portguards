package policy

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)

func base(t *testing.T) Policy { return mustParse(t, syncExample) }

func apply(t *testing.T, p Policy, req string, o Opts) (Policy, error) {
	t.Helper()
	r, err := ParseRequest([]byte(req))
	if err != nil {
		t.Fatal(err)
	}
	if o.Now.IsZero() {
		o.Now = now
	}
	return Apply(p, r, o)
}

func TestSetMode(t *testing.T) {
	p := base(t)
	// deny -> monitor clears whitelist: need force
	_, err := apply(t, p, `{"cmd":"set_mode","port":8080,"mode":"monitor"}`, Opts{})
	if !IsCode(err, CodeNeedForce) {
		t.Fatalf("want need_force, got %v", err)
	}
	q, err := apply(t, p, `{"cmd":"set_mode","port":8080,"mode":"monitor","force":true}`, Opts{})
	if err != nil || q.Port(8080).Mode != Monitor || len(q.Port(8080).Whitelist) != 0 {
		t.Fatalf("%v %+v", err, q.Port(8080))
	}
	if len(p.Port(8080).Whitelist) != 2 {
		t.Fatal("Apply must not mutate its input")
	}
	// switching to deny with empty whitelist needs force
	if _, err := apply(t, p, `{"cmd":"set_mode","port":81,"mode":"deny"}`, Opts{}); !IsCode(err, CodeNeedForce) {
		t.Fatalf("empty deny: %v", err)
	}
	// skipForce (op merge) ignores the force requirement
	q, err = apply(t, p, `{"cmd":"set_mode","port":81,"mode":"deny"}`, Opts{SkipForce: true})
	if err != nil || q.Port(81).Mode != Deny {
		t.Fatalf("skip force: %v", err)
	}
	// protected port
	_, err = apply(t, p, `{"cmd":"set_mode","port":22,"mode":"deny","force":true}`, Opts{Ctx: Ctx{Protected: []int{22}}})
	if !IsCode(err, CodeProtectedPort) {
		t.Fatalf("protected: %v", err)
	}
	// monitor -> allow drops blacklist and sampling, needs force since list non-empty
	q, err = apply(t, p, `{"cmd":"set_mode","port":9000,"mode":"allow","force":true}`, Opts{})
	if err != nil || q.Port(9000).Sampling != nil || q.Port(9000).Blacklist != nil {
		t.Fatalf("%v %+v", err, q.Port(9000))
	}
	if _, err := apply(t, p, `{"cmd":"set_mode","port":80,"mode":"bogus"}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("bogus mode: %v", err)
	}
}

func TestSetMacOnly(t *testing.T) {
	p := base(t)
	if _, err := apply(t, p, `{"cmd":"set_mac_only","port":8080,"on":true}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("ip rules present: %v", err)
	}
	if _, err := apply(t, p, `{"cmd":"set_mac_only","port":9000,"on":true}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("not deny: %v", err)
	}
	q, _ := apply(t, p, `{"cmd":"list_rm","port":8080,"kind":"whitelist","sel":{"index":1}}`, Opts{})
	q, err := apply(t, q, `{"cmd":"set_mac_only","port":8080,"on":true}`, Opts{})
	if err != nil || !q.Port(8080).MacOnly {
		t.Fatalf("%v", err)
	}
	if _, err := apply(t, q, `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"ip":"1.2.3.4"}}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("ip on mac_only: %v", err)
	}
}

func TestListAdd(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"ip":"10.0.2.0/24"},"comment":"vpn"}`, Opts{})
	if err != nil || len(q.Port(8080).Whitelist) != 3 || q.Port(8080).Whitelist[2].Comment != "vpn" {
		t.Fatalf("%v %+v", err, q.Port(8080))
	}
	_, err = apply(t, p, `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"ip":"10.0.0.9"}}`, Opts{})
	if !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("overlap: %v", err)
	}
	_, err = apply(t, p, `{"cmd":"list_add","port":8080,"kind":"blacklist","target":{"ip":"1.1.1.1"}}`, Opts{})
	if !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("kind mismatch: %v", err)
	}
	_, err = apply(t, p, `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"mac":"00:11:22:33:44:55"}}`, Opts{})
	if !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("gateway mac: %v", err)
	}
	q, err = apply(t, p, `{"cmd":"list_add","port":9000,"kind":"blacklist","target":{"ip":"203.0.113.9"},"ttl_secs":3600}`, Opts{})
	if err != nil || !q.Port(9000).Blacklist[1].ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("ttl: %v", err)
	}
	exp := now.Add(30 * time.Minute)
	q, _ = apply(t, p, `{"cmd":"list_add","port":9000,"kind":"blacklist","target":{"ip":"203.0.113.9"},"ttl_secs":3600}`, Opts{ExpiresAt: &exp})
	if !q.Port(9000).Blacklist[1].ExpiresAt.Equal(exp) {
		t.Fatal("op expires_at must override ttl")
	}
	_, err = apply(t, p, `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"ip":"9.9.9.9"},"ttl_secs":5}`, Opts{})
	if !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("ttl on whitelist: %v", err)
	}
	// unconfigured port inherits default_mode (allow) which has no lists
	if _, err := apply(t, p, `{"cmd":"list_add","port":7000,"kind":"whitelist","target":{"ip":"9.9.9.9"}}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("allow port: %v", err)
	}
}
