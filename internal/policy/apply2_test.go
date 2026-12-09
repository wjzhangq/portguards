package policy

import (
	"encoding/json"
	"testing"
)

func TestListRm(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"list_rm","port":8080,"kind":"whitelist","sel":{"value":{"mac":"AA:BB:CC:DD:EE:01"}}}`, Opts{})
	if err != nil || len(q.Port(8080).Whitelist) != 1 {
		t.Fatalf("by value: %v", err)
	}
	q, err = apply(t, p, `{"cmd":"list_rm","port":8080,"kind":"whitelist","sel":{"index":2}}`, Opts{})
	if err != nil || q.Port(8080).Whitelist[0].IP != "10.0.0.0/24" || len(q.Port(8080).Whitelist) != 1 {
		t.Fatalf("by index: %v", err)
	}
	for _, req := range []string{
		`{"cmd":"list_rm","port":8080,"kind":"whitelist","sel":{"index":3}}`,
		`{"cmd":"list_rm","port":8080,"kind":"whitelist","sel":{"value":{"ip":"1.1.1.1"}}}`,
		`{"cmd":"list_rm","port":7777,"kind":"whitelist","sel":{"index":1}}`,
	} {
		if _, err := apply(t, p, req, Opts{}); !IsCode(err, CodeNotFound) {
			t.Errorf("%s: %v", req, err)
		}
	}
}

func TestSampling(t *testing.T) {
	p := base(t)
	q, err := apply(t, p, `{"cmd":"sample_disable","port":9000}`, Opts{})
	if err != nil || *q.Port(9000).Sampling.Enabled {
		t.Fatalf("%v", err)
	}
	q, err = apply(t, q, `{"cmd":"sample_rate","port":9000,"rate":0}`, Opts{})
	if err != nil || *q.Port(9000).Sampling.Rate != 0 {
		t.Fatalf("%v", err)
	}
	if _, err := apply(t, p, `{"cmd":"sample_enable","port":8080}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("deny port: %v", err)
	}
	if _, err := apply(t, p, `{"cmd":"sample_rate","port":9000,"rate":-5}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("negative: %v", err)
	}
	if _, err := apply(t, p, `{"cmd":"sample_clear"}`, Opts{}); !IsCode(err, CodeInvalidArgument) {
		t.Fatalf("sample_clear is not a policy change: %v", err)
	}
	if _, err := apply(t, p, `{"cmd":"reload"}`, Opts{}); !IsCode(err, CodeUnknownCommand) {
		t.Fatalf("reload: %v", err)
	}
}

func TestRequestShapes(t *testing.T) {
	// op.request is flat; cmd.data carries cmd + args.
	flat, err := ParseRequest([]byte(`{"cmd":"list_add","port":9000,"kind":"blacklist","target":{"ip":"203.0.113.9"},"comment":"scan","ttl_secs":3600,"keep_established":false,"force":false}`))
	if err != nil || flat.Cmd != "list_add" || flat.Args.Port != 9000 || *flat.Args.TTLSecs != 3600 {
		t.Fatalf("%+v %v", flat, err)
	}
	nested, err := ParseCmd([]byte(`{"cmd":"list_add","revision":43,"args":{"port":8080,"kind":"whitelist","target":{"ip":"10.0.2.0/24"}}}`))
	if err != nil || nested.Args.Target.IP != "10.0.2.0/24" {
		t.Fatalf("%+v %v", nested, err)
	}
	args, _ := json.Marshal(nested.ArgsMap())
	want := `{"force":false,"keep_established":false,"kind":"whitelist","port":8080,"target":{"ip":"10.0.2.0/24"}}`
	if string(args) != want {
		t.Fatalf("args:\n got %s\nwant %s", args, want)
	}
	s, _ := json.Marshal(Request{Cmd: "samples", Args: Args{Limit: 500}}.ArgsMap())
	if string(s) != `{"limit":500}` {
		t.Fatalf("samples args: %s", s)
	}
	if !IsMutating("set_mode") || IsMutating("samples") || IsMutating("sample_clear") {
		t.Fatal("IsMutating")
	}
}

func TestCovers(t *testing.T) {
	p := base(t)
	r, ok := Covers(p.Port(8080).Whitelist, "10.0.0.77")
	if !ok || r.IP != "10.0.0.0/24" {
		t.Fatalf("%+v %v", r, ok)
	}
	if _, ok := Covers(p.Port(8080).Whitelist, "10.0.1.1"); ok {
		t.Fatal("should not cover")
	}
	if !HasMAC(p.Port(8080).Whitelist, "AA:bb:cc:dd:ee:01") {
		t.Fatal("HasMAC")
	}
}
