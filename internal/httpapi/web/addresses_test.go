package web

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

type addrResp struct {
	Saved []struct {
		ID          int64  `json:"id"`
		TargetValue string `json:"target_value"`
		Label       string `json:"label"`
		Accesses    []struct {
			Port       int    `json:"port"`
			ServerName string `json:"server_name"`
		} `json:"accesses"`
	} `json:"saved"`
	Unsaved []struct {
		ID          int64  `json:"id"`
		TargetValue string `json:"target_value"`
	} `json:"unsaved"`
}

func TestSelfAddressesCRUDAndApply(t *testing.T) {
	e, a, id, u := selfEnv(t, nil)
	var created struct {
		ID int64 `json:"id"`
	}
	body := map[string]any{"target_type": "ip", "target_value": "10.5.5.5", "label": "vm"}
	if code, b := u.do("POST", "/api/web/self/addresses", body, &created); code != 200 || created.ID == 0 {
		t.Fatalf("add: %d %s", code, b)
	}
	if code, _ := u.do("POST", "/api/web/self/addresses", body, nil); code != 409 {
		t.Fatalf("dup: %d", code)
	}
	bad := map[string]any{"target_type": "ip", "target_value": "10.5.5.0/24"}
	if code, _ := u.do("POST", "/api/web/self/addresses", bad, nil); code != 400 {
		t.Fatalf("cidr: %d", code)
	}
	noCSRF := *u
	noCSRF.csrf = ""
	if code, _ := noCSRF.do("POST", "/api/web/self/addresses", body, nil); code != 403 {
		t.Fatalf("csrf: %d", code)
	}
	path := "/api/web/self/addresses/" + strconv.FormatInt(created.ID, 10)
	bob := e.login("bob")
	if code, _ := bob.do("PUT", path, map[string]any{"label": "x"}, nil); code != 404 {
		t.Fatalf("foreign update: %d", code)
	}
	if code, _ := u.do("PUT", path, map[string]any{"label": "lab"}, nil); code != 200 {
		t.Fatalf("update: %d", code)
	}

	ch := make(chan int, 1)
	go func() {
		c, _ := u.do("POST", "/api/web/self/applications",
			map[string]any{"client_id": id, "port": 8080, "address_id": created.ID}, nil)
		ch <- c
	}()
	cmd := ok(t, a)
	if !strings.Contains(jsonString(cmd["args"]), `"10.5.5.5"`) {
		t.Fatalf("cmd target: %+v", cmd)
	}
	if c := <-ch; c != 200 {
		t.Fatalf("apply: %d", c)
	}
	if code, _ := bob.do("POST", "/api/web/self/applications",
		map[string]any{"client_id": id, "port": 8080, "address_id": created.ID}, nil); code != 404 {
		t.Fatalf("foreign address apply: %d", code)
	}

	var list addrResp
	u.do("GET", "/api/web/self/addresses", nil, &list)
	if len(list.Saved) != 1 || list.Saved[0].Label != "lab" || len(list.Saved[0].Accesses) != 1 ||
		list.Saved[0].Accesses[0].Port != 8080 || list.Saved[0].Accesses[0].ServerName != "host-10.0.1.5" {
		t.Fatalf("list: %+v", list)
	}
	if code, _ := u.do("DELETE", path, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	u.do("GET", "/api/web/self/addresses", nil, &list)
	if len(list.Saved) != 0 || len(list.Unsaved) != 1 || list.Unsaved[0].TargetValue != "10.5.5.5" {
		t.Fatalf("after delete: %+v", list)
	}

	// a mac_only port refuses IP addresses from the address book
	u.do("POST", "/api/web/self/addresses", body, &created)
	a.Send("ports_report", map[string]any{"ports": []any{map[string]any{"port": 8080, "mode": "deny", "mac_only": true}}})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(string(e.deps.Hub.LiveState(id).Ports), "mac_only") {
		time.Sleep(10 * time.Millisecond)
	}
	code, b := u.do("POST", "/api/web/self/applications",
		map[string]any{"client_id": id, "port": 8080, "address_id": created.ID}, nil)
	if code != 400 || !strings.Contains(b, "MAC") {
		t.Fatalf("mac_only: %d %s", code, b)
	}
}

func TestClientTokenView(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	var created struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	adm.do("POST", "/api/web/client-tokens", map[string]any{"name": "prod"}, &created)
	path := "/api/web/client-tokens/" + strconv.FormatInt(created.ID, 10) + "/token"
	var view struct {
		Token string `json:"token"`
	}
	if code, b := adm.do("GET", path, nil, &view); code != 200 || view.Token != created.Token {
		t.Fatalf("view: %d %s", code, b)
	}
	if code, _ := e.login("bob").do("GET", path, nil, nil); code != 403 {
		t.Fatalf("user view: %d", code)
	}
	_, list := adm.do("GET", "/api/web/client-tokens", nil, nil)
	if strings.Contains(list, created.Token) || !strings.Contains(list, `"viewable":true`) {
		t.Fatalf("list leaks plaintext or lacks viewable: %s", list)
	}
	oldID, _ := e.deps.Store.CreateClientToken(context.Background(), "old", "h-old", "", "admin")
	code, b := adm.do("GET", "/api/web/client-tokens/"+strconv.FormatInt(oldID, 10)+"/token", nil, nil)
	if code != 404 || !strings.Contains(b, "not_viewable") {
		t.Fatalf("old token: %d %s", code, b)
	}
	if code, _ := adm.do("GET", "/api/web/client-tokens/99999/token", nil, nil); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	_, audit := adm.do("GET", "/api/web/audit?action=client_token_view", nil, nil)
	if !strings.Contains(audit, "client_token_view") {
		t.Fatalf("audit: %s", audit)
	}
}
