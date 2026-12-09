package audit

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/wjzhangq/portguards/internal/store"
)

func TestLog(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	l := New(st)
	ctx := context.Background()
	l.Log(ctx, Entry{Actor: "admin", ClientID: "c1", Action: "list_add",
		Detail: map[string]any{"revision": 43, "port": 8080}, OK: true})
	l.Log(ctx, Entry{Actor: ClientActor("10.0.0.5"), Action: "op", OK: false})
	res, total, err := l.Query(ctx, store.AuditFilter{})
	if err != nil || total != 2 {
		t.Fatalf("%v %d", err, total)
	}
	var d map[string]any
	json.Unmarshal(res[1].Detail, &d)
	if d["revision"].(float64) != 43 || res[0].Actor != "client:10.0.0.5" {
		t.Fatalf("%+v", res)
	}
}
