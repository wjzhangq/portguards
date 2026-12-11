package web

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

func TestUpgradePackagesAndDownload(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	body := tarGz(t, map[string]string{"portguard": "bin-a", "pgctl": "bin-b"})

	code, raw := postPackage(t, adm, "1.2.3", "amd64", `evil".tar.gz`, body)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %s", code, raw)
	}
	var pkg PackageInfo
	if code, raw = postPackage(t, adm, "1.2.3", "amd64", "again.tar.gz", body); code != http.StatusConflict {
		t.Fatalf("duplicate version: %d %s", code, raw)
	}
	if code, raw = postPackage(t, adm, "1.2.4", "amd64", "same-bytes.tar.gz", body); code != http.StatusCreated {
		t.Fatalf("same bytes new version: %d %s", code, raw)
	}
	if code, raw = postPackage(t, adm, "1.2.5", "amd64", "bad.tar.gz", []byte("not a tar")); code != http.StatusBadRequest {
		t.Fatalf("bad archive: %d %s", code, raw)
	}
	var pkgs []PackageInfo
	if code, _ := adm.do("GET", "/api/web/packages", nil, &pkgs); code != 200 || len(pkgs) != 2 {
		t.Fatalf("list: %d %+v", code, pkgs)
	}
	pkg = pkgs[1]
	if pkg.Filename != "evil_.tar.gz" {
		t.Fatalf("filename %q", pkg.Filename)
	}
	dir := filepath.Join(filepath.Dir(e.deps.Cfg.Database), "upgrades")
	if _, err := os.Stat(filepath.Join(dir, pkg.SHA256)); err != nil {
		t.Fatal(err)
	}

	row := &store.Client{MAC: "aa:bb:cc:dd:ee:10", ClientIP: "10.1.0.10", Approval: store.ApprovalApproved,
		Arch: "amd64", AgentVersion: "0.1.0", Capabilities: []byte(`{"upgrade":true}`),
		Policy: []byte(`{"default_mode":"allow","ports":[]}`)}
	if err := e.deps.Store.CreateClient(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	var up UpgradeInfo
	if code, raw := adm.do("POST", "/api/web/clients/"+row.ID+"/upgrade", map[string]any{"package_id": pkg.ID}, &up); code != http.StatusCreated || up.Status != store.UpgradeQueued {
		t.Fatalf("offline upgrade: %d %s %+v", code, raw, up)
	}
	if code, raw := adm.do("POST", "/api/web/clients/"+row.ID+"/upgrade", map[string]any{"package_id": 99999}, nil); code != http.StatusNotFound || !bytes.Contains([]byte(raw), []byte("升级包不存在")) {
		t.Fatalf("missing package: %d %s", code, raw)
	}
	if code, raw := adm.do("POST", "/api/web/clients/agt_missing/upgrade", map[string]any{"package_id": pkg.ID}, nil); code != http.StatusNotFound || !bytes.Contains([]byte(raw), []byte("客户端不存在")) {
		t.Fatalf("missing client: %d %s", code, raw)
	}
	if code, _ := adm.do("POST", "/api/web/upgrades/"+up.ID+"/cancel", map[string]any{}, nil); code != http.StatusNoContent {
		t.Fatalf("cancel: %d", code)
	}

	token := downloadToken(t, e, row.ID, pkg.ID)
	if code := getDownload(t, e, token); code != http.StatusOK {
		t.Fatalf("download: %d", code)
	}
}

func TestDownloadMissDoesNotConsumeToken(t *testing.T) {
	e := newEnv(t)
	payload := []byte("upgrade-bytes")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])
	pkg := &store.UpgradePackage{Version: "9.9.9", Arch: "amd64", SHA256: sha, Size: int64(len(payload)), Filename: "p.tar.gz", UploadedBy: "admin"}
	if err := e.deps.Store.CreatePackage(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	row := &store.Client{MAC: "aa:bb:cc:dd:ee:11", ClientIP: "10.1.0.11", Approval: store.ApprovalApproved, Policy: []byte(`{}`)}
	if err := e.deps.Store.CreateClient(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	raw := downloadToken(t, e, row.ID, pkg.ID)
	if code := getDownload(t, e, raw); code != http.StatusNotFound {
		t.Fatalf("missing file: %d", code)
	}
	dir := filepath.Join(filepath.Dir(e.deps.Cfg.Database), "upgrades")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sha), payload, 0o640); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if code := getDownload(t, e, raw); code != http.StatusOK {
			t.Fatalf("download %d: %d", i, code)
		}
	}
	if code := getDownload(t, e, raw); code != http.StatusNotFound {
		t.Fatalf("exhausted: %d", code)
	}
}

func TestForceUpgradeWithoutReportedArch(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	pkg := &store.UpgradePackage{Version: "2.0.0", Arch: "amd64", SHA256: "abc123", Size: 8, Filename: "p", UploadedBy: "admin"}
	if err := e.deps.Store.CreatePackage(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	row := &store.Client{MAC: "aa:bb:cc:dd:ee:20", ClientIP: "10.1.0.20", Approval: store.ApprovalApproved, Policy: []byte(`{}`)}
	if err := e.deps.Store.CreateClient(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	var missed []BatchUpgradeResult
	if code, raw := adm.do("POST", "/api/web/upgrades/batch", map[string]any{
		"client_ids": []string{row.ID}, "version": "2.0.0",
	}, &missed); code != http.StatusOK || len(missed) != 1 || missed[0].Error == nil || *missed[0].Error != "客户端离线或未报告架构" {
		t.Fatalf("unforced: %d %s %+v", code, raw, missed)
	}
	if code, raw := adm.do("POST", "/api/web/upgrades/batch", map[string]any{
		"client_ids": []string{row.ID}, "version": "2.0.0", "force": true,
	}, nil); code != http.StatusBadRequest || !bytes.Contains([]byte(raw), []byte("amd64")) {
		t.Fatalf("force without arch: %d %s", code, raw)
	}
	if code, raw := adm.do("POST", "/api/web/upgrades/batch", map[string]any{
		"client_ids": []string{row.ID}, "version": "2.0.0", "force": true, "arch": "x86",
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("force x86 label: %d %s", code, raw)
	}
	var forced []BatchUpgradeResult
	if code, raw := adm.do("POST", "/api/web/upgrades/batch", map[string]any{
		"client_ids": []string{row.ID}, "version": "2.0.0", "force": true, "arch": "amd64",
	}, &forced); code != http.StatusOK || len(forced) != 1 || forced[0].UpgradeID == nil || forced[0].Error != nil {
		t.Fatalf("forced batch: %d %s %+v", code, raw, forced)
	}
	stored, err := e.deps.Store.UpgradeByID(t.Context(), *forced[0].UpgradeID)
	if err != nil || !stored.Forced || stored.ToVersion != "2.0.0" || stored.Status != store.UpgradeQueued {
		t.Fatalf("stored %+v %v", stored, err)
	}
	if code, _ := adm.do("POST", "/api/web/upgrades/"+stored.ID+"/cancel", map[string]any{}, nil); code != http.StatusNoContent {
		t.Fatalf("cancel: %d", code)
	}
	if code, raw := adm.do("POST", "/api/web/clients/"+row.ID+"/upgrade", map[string]any{"package_id": pkg.ID}, nil); code != http.StatusConflict || !bytes.Contains([]byte(raw), []byte("客户端不支持升级")) {
		t.Fatalf("single unforced: %d %s", code, raw)
	}
	var up UpgradeInfo
	if code, raw := adm.do("POST", "/api/web/clients/"+row.ID+"/upgrade", map[string]any{"package_id": pkg.ID, "force": true}, &up); code != http.StatusCreated || !up.Forced || up.Status != store.UpgradeQueued {
		t.Fatalf("single forced: %d %s %+v", code, raw, up)
	}
}

func downloadToken(t *testing.T, e *env, clientID string, packageID int64) string {
	t.Helper()
	up := &store.Upgrade{ClientID: clientID, PackageID: packageID, FromVersion: "0.1.0", ToVersion: "1.0.0",
		Status: store.UpgradeQueued, Operator: "admin"}
	if err := e.deps.Store.CreateUpgrade(t.Context(), up); err != nil {
		t.Fatal(err)
	}
	raw, err := e.deps.Store.CreateDownloadToken(t.Context(), up.ID, clientID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func getDownload(t *testing.T, e *env, raw string) int {
	t.Helper()
	resp, err := http.Get(e.srv.URL + "/download/upgrade/" + raw)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func postPackage(t *testing.T, c *client, version, arch, filename string, body []byte) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("version", version)
	w.WriteField("arch", arch)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(body)
	w.Close()
	req, err := http.NewRequest(http.MethodPost, c.e.srv.URL+"/api/web/packages", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		b := []byte(body)
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(b))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
