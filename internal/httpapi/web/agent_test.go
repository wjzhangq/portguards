package web

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/token"
)

const agentPolicy = `{"default_mode":"allow","ports":[{"port":8080,"mode":"deny","whitelist":[{"ip":"10.0.0.0/24"}]},{"port":9000,"mode":"monitor"}]}`

type rawMsg string

func (r rawMsg) MarshalJSON() ([]byte, error) { return []byte(r), nil }

// agent connects a fake client for ip, completes the snapshot handshake and
// returns it with its client id.
func (e *env) agent(ip, machine string, caps map[string]any) (*hubtest.Agent, string) {
	t := e.t
	t.Helper()
	tok := token.New()
	e.deps.Store.CreateClientToken(context.Background(), "t-"+ip, token.Hash(tok), tok, "admin")
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/ws"
	a, _, err := hubtest.Dial(context.Background(), url, tok)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	if caps == nil {
		caps = map[string]any{"sampling": true, "rule_hits": true}
	}
	a.Send("hello", map[string]any{"protocol": 1, "hostname": "host-" + ip, "client_ip": ip, "machine_id": machine,
		"boot_id": "b1", "revision": 1, "last_seq": 0, "capabilities": caps, "protected_ports": []int{22}})
	w := expect(t, a, "welcome")
	var wel struct {
		ClientID string `json:"client_id"`
	}
	json.Unmarshal(w.Data, &wel)
	a.Send("op", map[string]any{"seq": 1, "source": "snapshot", "base_revision": 1, "policy": rawMsg(agentPolicy)})
	expect(t, a, "op_ack")
	s := expect(t, a, "sync")
	var sm struct {
		Revision int64 `json:"revision"`
	}
	json.Unmarshal(s.Data, &sm)
	a.SendReply("sync_result", "r", s.ID, map[string]any{"ok": true, "revision": sm.Revision})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if l := e.deps.Hub.LiveState(wel.ClientID); l != nil && l.Ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return a, wel.ClientID
}

type tester interface {
	Helper()
	Fatal(...any)
}

func expect(t tester, a *hubtest.Agent, typ string) hubtest.Msg {
	t.Helper()
	m, err := a.Expect(typ, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// respond answers the next cmd with body and returns the cmd data.
func respond(t tester, a *hubtest.Agent, body map[string]any) map[string]any {
	t.Helper()
	m := expect(t, a, "cmd")
	var cmd map[string]any
	json.Unmarshal(m.Data, &cmd)
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, body)
	return cmd
}
