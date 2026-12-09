package policy

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, s string) Policy {
	t.Helper()
	p, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateExampleOK(t *testing.T) {
	p := mustParse(t, syncExample)
	if err := Validate(p, Ctx{Protected: []int{22}}); err != nil {
		t.Fatal(err)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[string]struct {
		policy string
		ctx    Ctx
		code   string
		substr string
	}{
		"bad default":     {`{"default_mode":"block","ports":[]}`, Ctx{}, CodeInvalidArgument, "default_mode"},
		"port range":      {`{"default_mode":"allow","ports":[{"port":0}]}`, Ctx{}, CodeInvalidArgument, "port"},
		"dup port":        {`{"default_mode":"allow","ports":[{"port":80},{"port":80}]}`, Ctx{}, CodeInvalidArgument, "duplicate"},
		"both lists":      {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","whitelist":[{"ip":"1.1.1.1"}],"blacklist":[{"ip":"2.2.2.2"}]}]}`, Ctx{}, CodeInvalidArgument, "both"},
		"wl on monitor":   {`{"default_mode":"allow","ports":[{"port":80,"mode":"monitor","whitelist":[{"ip":"1.1.1.1"}]}]}`, Ctx{}, CodeInvalidArgument, "whitelist"},
		"bl on deny":      {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","blacklist":[{"ip":"1.1.1.1"}]}]}`, Ctx{}, CodeInvalidArgument, "blacklist"},
		"list on allow":   {`{"default_mode":"allow","ports":[{"port":80,"whitelist":[{"ip":"1.1.1.1"}]}]}`, Ctx{}, CodeInvalidArgument, "whitelist"},
		"default deny wl": {`{"default_mode":"monitor","ports":[{"port":80,"whitelist":[{"ip":"1.1.1.1"}]}]}`, Ctx{}, CodeInvalidArgument, "whitelist"},
		"overlap":         {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","whitelist":[{"ip":"10.0.0.0/24"},{"ip":"10.0.0.5"}]}]}`, Ctx{}, CodeInvalidArgument, "overlap"},
		"dup mac":         {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","whitelist":[{"mac":"aa:bb:cc:dd:ee:01"},{"mac":"AA:BB:CC:DD:EE:01"}]}]}`, Ctx{}, CodeInvalidArgument, "duplicate"},
		"gateway mac":     {`{"default_mode":"allow","gateway_macs":["aa:bb:cc:dd:ee:01"],"ports":[{"port":80,"mode":"deny","whitelist":[{"mac":"aa:bb:cc:dd:ee:01"}]}]}`, Ctx{}, CodeInvalidArgument, "gateway"},
		"bad gw mac":      {`{"default_mode":"allow","gateway_macs":["nope"],"ports":[]}`, Ctx{}, CodeInvalidArgument, "MAC"},
		"mac_only ip":     {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","mac_only":true,"whitelist":[{"ip":"1.1.1.1"}]}]}`, Ctx{}, CodeInvalidArgument, "mac_only"},
		"mac_only allow":  {`{"default_mode":"allow","ports":[{"port":80,"mode":"allow","mac_only":true}]}`, Ctx{}, CodeInvalidArgument, "mac_only"},
		"expires wl":      {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","whitelist":[{"ip":"1.1.1.1","expires_at":"2030-01-01T00:00:00Z"}]}]}`, Ctx{}, CodeInvalidArgument, "expires_at"},
		"sampling deny":   {`{"default_mode":"allow","ports":[{"port":80,"mode":"deny","sampling":{"enabled":true}}]}`, Ctx{}, CodeInvalidArgument, "sampling"},
		"neg rate":        {`{"default_mode":"allow","ports":[{"port":80,"mode":"monitor","sampling":{"rate":-1}}]}`, Ctx{}, CodeInvalidArgument, "rate"},
		"protected deny":  {`{"default_mode":"allow","ports":[{"port":22,"mode":"deny"}]}`, Ctx{Protected: []int{22}}, CodeProtectedPort, "22"},
	}
	for name, c := range cases {
		err := Validate(mustParse(t, c.policy), c.ctx)
		if !IsCode(err, c.code) || !strings.Contains(err.Error(), c.substr) {
			t.Errorf("%s: want %s containing %q, got %v", name, c.code, c.substr, err)
		}
	}
}

func TestValidateLimits(t *testing.T) {
	long := strings.Repeat("x", 257)
	p := mustParse(t, `{"default_mode":"allow","ports":[{"port":80,"mode":"deny","whitelist":[{"ip":"1.1.1.1","comment":"`+long+`"}]}]}`)
	if err := Validate(p, Ctx{}); !IsCode(err, CodeInvalidArgument) || !strings.Contains(err.Error(), "comment") {
		t.Fatalf("long comment: %v", err)
	}
	p = Empty()
	port := Port{Port: 80, Mode: Deny}
	for i := 0; i <= MaxRules; i++ {
		port.Whitelist = append(port.Whitelist, Rule{Target: Target{IP: fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256)}})
	}
	p.Ports = []Port{port}
	if err := Validate(p, Ctx{}); !IsCode(err, CodeInvalidArgument) || !strings.Contains(err.Error(), "10000") {
		t.Fatalf("too many rules: %v", err)
	}
}

func TestDropExpired(t *testing.T) {
	p := mustParse(t, syncExample)
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	warnings := DropExpired(&p, now)
	if len(p.Port(9000).Blacklist) != 0 || len(warnings) != 1 {
		t.Fatalf("not dropped: %+v %v", p.Port(9000), warnings)
	}
}
