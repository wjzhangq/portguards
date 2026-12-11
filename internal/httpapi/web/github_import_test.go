package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportGitHubRelease(t *testing.T) {
	elfA := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("-amd64")...)
	elfB := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("-arm64")...)
	gh := releaseServer(t, elfA, elfB)
	e := newEnv(t)
	e.deps.GitHubAPI = gh.URL
	adm := e.login("admin")

	var res githubImportResponse
	if code, raw := adm.do("POST", "/api/web/packages/github", map[string]any{}, &res); code != http.StatusOK {
		t.Fatalf("import: %d %s", code, raw)
	}
	if res.Tag != "v1.2.3" || res.Version != "1.2.3" || len(res.Results) != 2 {
		t.Fatalf("response: %+v", res)
	}
	if res.Results[0].Arch != "amd64" || res.Results[0].Error != "" || res.Results[0].Package == nil || res.Results[0].Package.Version != "1.2.3" {
		t.Fatalf("amd64: %+v", res.Results[0])
	}
	if res.Results[1].Arch != "arm64" || res.Results[1].Package == nil || !strings.HasPrefix(res.Results[1].Package.Filename, "portguard-v1.2.3-aarch64") {
		t.Fatalf("arm64: %+v", res.Results[1])
	}

	if code, raw := adm.do("POST", "/api/web/packages/github", map[string]any{}, &res); code != http.StatusOK {
		t.Fatalf("again: %d %s", code, raw)
	}
	for _, item := range res.Results {
		if item.Error != "升级包已存在" {
			t.Fatalf("duplicate %s: %+v", item.Arch, item)
		}
	}
}

func TestImportGitHubReleaseRejectsBadAssets(t *testing.T) {
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/wjzhangq/portguard/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.9.9","assets":[
				{"name":"portguard-v9.9.9-x86_64-unknown-linux-musl","browser_download_url":"http://127.0.0.1:1/secret","size":4},
				{"name":"portguard-v9.9.9-aarch64-unknown-linux-musl","browser_download_url":"%s/arm","size":%d}
			]}`, gh.URL, len([]byte("not-elf")))
		case "/arm":
			w.Write([]byte("not-elf"))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	t.Cleanup(gh.Close)
	e := newEnv(t)
	e.deps.GitHubAPI = gh.URL
	adm := e.login("admin")
	var res githubImportResponse
	if code, raw := adm.do("POST", "/api/web/packages/github", map[string]any{}, &res); code != http.StatusOK {
		t.Fatalf("import: %d %s", code, raw)
	}
	if len(res.Results) != 2 || res.Results[0].Error != "下载地址被拒绝" || res.Results[1].Error != "不是 portguard 可执行文件" {
		t.Fatalf("results: %+v", res.Results)
	}
	var pkgs []PackageInfo
	if code, _ := adm.do("GET", "/api/web/packages", nil, &pkgs); code != 200 || len(pkgs) != 0 {
		t.Fatalf("stored: %d %+v", code, pkgs)
	}
}

func releaseServer(t *testing.T, elfA, elfB []byte) *httptest.Server {
	t.Helper()
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "portguard-server" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/repos/wjzhangq/portguard/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v1.2.3","assets":[
				{"name":"portguard-v1.2.3-x86_64-unknown-linux-musl","browser_download_url":"%s/amd","size":%d},
				{"name":"portguard-v1.2.3-aarch64-unknown-linux-musl","browser_download_url":"%s/arm","size":%d},
				{"name":"portguard-v1.2.3-x86_64-unknown-linux-musl.tar.gz","browser_download_url":"%s/tar","size":1}
			]}`, gh.URL, len(elfA), gh.URL, len(elfB), gh.URL)
		case "/amd":
			w.Write(elfA)
		case "/arm":
			w.Write(elfB)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)
	return gh
}
