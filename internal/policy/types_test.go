package policy

import (
	"encoding/json"
	"errors"
	"testing"
)

// Example policy from protocol.md section 5.1.
const syncExample = `{
  "default_mode": "allow",
  "gateway_macs": ["00:11:22:33:44:55"],
  "sample": { "max_sources_per_port": 1000, "max_age": "7d", "rate": 100 },
  "ports": [
    { "port": 8080, "mode": "deny", "mac_only": false,
      "whitelist": [ { "ip": "10.0.0.0/24", "comment": "office" }, { "mac": "aa:bb:cc:dd:ee:01" } ] },
    { "port": 9000, "mode": "monitor",
      "blacklist": [ { "ip": "203.0.113.7", "comment": "scanner", "expires_at": "2026-12-10T00:00:00Z" } ],
      "sampling": { "enabled": true, "rate": 50 } }
  ]
}`

func TestPolicyJSONRoundTrip(t *testing.T) {
	var p Policy
	if err := json.Unmarshal([]byte(syncExample), &p); err != nil {
		t.Fatal(err)
	}
	if p.DefaultMode != Allow || len(p.Ports) != 2 || p.Sample.MaxSourcesPerPort != 1000 || *p.Sample.Rate != 100 {
		t.Fatalf("decode: %+v", p)
	}
	pp := p.Port(9000)
	if pp == nil || pp.Blacklist[0].ExpiresAt == nil || *pp.Sampling.Rate != 50 {
		t.Fatalf("port 9000: %+v", pp)
	}
	out, _ := json.Marshal(p)
	var a, b any
	json.Unmarshal([]byte(syncExample), &a)
	json.Unmarshal(out, &b)
	// mac_only:false is omitted on output, which the protocol treats as the default.
	a.(map[string]any)["ports"].([]any)[0].(map[string]any)["mac_only"] = nil
	delete(a.(map[string]any)["ports"].([]any)[0].(map[string]any), "mac_only")
	if !jsonEqual(a, b) {
		t.Fatalf("round trip mismatch:\n%s", out)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestEmptyPolicyMarshalsPortsArray(t *testing.T) {
	out, _ := json.Marshal(Empty())
	if string(out) != `{"default_mode":"allow","ports":[]}` {
		t.Fatalf("got %s", out)
	}
}

func TestParseTarget(t *testing.T) {
	ok := map[string]Target{
		`{"ip":"10.0.0.5"}`:           {IP: "10.0.0.5"},
		`{"ip":"10.0.0.0/24"}`:        {IP: "10.0.0.0/24"},
		`{"mac":"AA:BB:CC:DD:EE:01"}`: {MAC: "aa:bb:cc:dd:ee:01"},
		`{"mac":"aa-bb-cc-dd-ee-01"}`: {MAC: "aa:bb:cc:dd:ee:01"},
	}
	for in, want := range ok {
		var tg Target
		json.Unmarshal([]byte(in), &tg)
		got, err := tg.Normalize()
		if err != nil || got != want {
			t.Errorf("%s: got %+v err %v", in, got, err)
		}
	}
	bad := []Target{{}, {IP: "10.0.0.5", MAC: "aa:bb:cc:dd:ee:01"}, {IP: "300.1.1.1"},
		{IP: "10.0.0.1/24"}, {IP: "::1"}, {IP: "10.0.0.0/33"}, {MAC: "aa:bb:cc"}, {MAC: "zz:bb:cc:dd:ee:01"}}
	for _, tg := range bad {
		if _, err := tg.Normalize(); !IsCode(err, CodeInvalidArgument) {
			t.Errorf("%+v: want invalid_argument, got %v", tg, err)
		}
	}
}

func TestErrorCode(t *testing.T) {
	err := Errf(CodeNeedForce, "port %d whitelist is empty", 8080)
	var pe *Error
	if !errors.As(err, &pe) || pe.Code != "need_force" || pe.Message != "port 8080 whitelist is empty" {
		t.Fatalf("%#v", err)
	}
	if !IsCode(err, CodeNeedForce) || IsCode(errors.New("x"), CodeNeedForce) {
		t.Fatal("IsCode")
	}
}
