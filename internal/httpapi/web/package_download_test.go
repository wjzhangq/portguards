package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/wjzhangq/portguards/internal/store"
)

func TestManualPackageDownload(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	body := elfBytes()
	code, raw := postPackage(t, adm, "3.1.0", "amd64", "portguard", body)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %s", code, raw)
	}
	var pkg PackageInfo
	if err := json.Unmarshal([]byte(raw), &pkg); err != nil {
		t.Fatal(err)
	}
	path := "/api/web/packages/" + strconv.FormatInt(pkg.ID, 10) + "/download-link"
	if code, raw := e.anon().do("POST", path, map[string]any{}, nil); code != http.StatusUnauthorized {
		t.Fatalf("anon: %d %s", code, raw)
	}
	var link PackageDownloadLink
	if code, raw = adm.do("POST", path, map[string]any{}, &link); code != http.StatusCreated {
		t.Fatalf("link: %d %s", code, raw)
	}
	if !strings.HasPrefix(link.URL, e.srv.URL+"/download/package/") {
		t.Fatalf("url %s", link.URL)
	}
	if !strings.Contains(link.Command, "'"+link.URL+"'") || !strings.Contains(link.Command, pkg.SHA256+"  portguard.new") {
		t.Fatalf("command %s", link.Command)
	}
	if !strings.Contains(link.Command, "chmod +x portguard.new && ./portguard.new --version") {
		t.Fatalf("command %s", link.Command)
	}
	token := strings.TrimPrefix(link.URL, e.srv.URL+"/download/package/")
	logs, _, err := e.deps.Store.QueryAudit(t.Context(), store.AuditFilter{Action: "package_download_link", Limit: 10})
	if err != nil || len(logs) != 1 || strings.Contains(string(logs[0].Detail), token) {
		t.Fatalf("audit: %v %+v", err, logs)
	}
	for i := 0; i < 3; i++ {
		resp, err := http.Get(link.URL)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !bytes.Equal(got, body) {
			t.Fatalf("download %d: %d %q", i, resp.StatusCode, got)
		}
		if resp.Header.Get("Content-Length") != strconv.Itoa(len(body)) {
			t.Fatalf("length %s", resp.Header.Get("Content-Length"))
		}
	}
	resp, err := http.Get(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("exhausted: %d", resp.StatusCode)
	}
}

func TestManualPackageDownloadMissing(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	if code, raw := adm.do("POST", "/api/web/packages/99999/download-link", map[string]any{}, nil); code != http.StatusNotFound || !strings.Contains(raw, "升级包不存在") {
		t.Fatalf("missing package: %d %s", code, raw)
	}
	pkg := &store.UpgradePackage{
		Version: "9.0.0", Arch: "amd64", SHA256: strings.Repeat("ab", 32),
		Size: 4, Filename: "portguard", UploadedBy: "admin",
	}
	if err := e.deps.Store.CreatePackage(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	path := "/api/web/packages/" + strconv.FormatInt(pkg.ID, 10) + "/download-link"
	if code, raw := adm.do("POST", path, map[string]any{}, nil); code != http.StatusNotFound || !strings.Contains(raw, "升级包文件不存在") {
		t.Fatalf("missing file: %d %s", code, raw)
	}
}

func TestManualExecCommand(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	cmd, err := manualExecCommand("https://pg.example.com/download/package/tok", sha)
	if err != nil || !strings.Contains(cmd, "https://pg.example.com/download/package/tok") {
		t.Fatalf("%s %v", cmd, err)
	}
	if _, err := manualExecCommand("https://pg.example.com/a'b", sha); err == nil {
		t.Fatal("quote in url")
	}
	if _, err := manualExecCommand("https://pg.example.com/a", "short"); err == nil {
		t.Fatal("short sha")
	}
	if _, err := manualExecCommand("file:///tmp/portguard", sha); err == nil {
		t.Fatal("file url")
	}
}

func TestPublicOrigin(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/web/packages/1/download-link", nil)
	r.Host = "pg.example.com"
	origin, err := publicOrigin(r, true)
	if err != nil || origin != "https://pg.example.com" {
		t.Fatalf("%s %v", origin, err)
	}
	r.Host = "evil.com\nSet-Cookie"
	if _, err := publicOrigin(r, false); err == nil {
		t.Fatal("unsafe host")
	}
}
