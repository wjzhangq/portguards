package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, h http.Handler, method, path string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestSPA(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
		"favicon.svg":     {Data: []byte("<svg/>")},
	}
	h := New(fsys)

	res, body := get(t, h, "GET", "/")
	if res.StatusCode != 200 || body != "<html>app</html>" || !strings.Contains(res.Header.Get("Cache-Control"), "no-cache") {
		t.Fatalf("root: %d %q %v", res.StatusCode, body, res.Header)
	}
	res, body = get(t, h, "GET", "/assets/app-1.js")
	if res.StatusCode != 200 || body != "console.log(1)" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %q %v", res.StatusCode, body, res.Header)
	}
	if res, _ := get(t, h, "GET", "/favicon.svg"); res.StatusCode != 200 {
		t.Fatalf("favicon: %d", res.StatusCode)
	}
	// client-side routes fall back to index.html
	if res, body := get(t, h, "GET", "/admin/clients/agt_1"); res.StatusCode != 200 || body != "<html>app</html>" {
		t.Fatalf("fallback: %d %q", res.StatusCode, body)
	}
	// missing assets are real 404s, not the app shell
	if res, _ := get(t, h, "GET", "/assets/missing.js"); res.StatusCode != 404 {
		t.Fatalf("missing asset: %d", res.StatusCode)
	}
	if res, _ := get(t, h, "POST", "/"); res.StatusCode != 405 {
		t.Fatalf("post: %d", res.StatusCode)
	}
	if res, _ := get(t, h, "GET", "/../etc/passwd"); res.StatusCode != 200 && res.StatusCode != 404 {
		t.Fatalf("traversal: %d", res.StatusCode)
	}
}

func TestPlaceholderWhenNotBuilt(t *testing.T) {
	h := New(fstest.MapFS{".keep": {Data: nil}})
	res, body := get(t, h, "GET", "/")
	if res.StatusCode != 200 || !strings.Contains(body, "make web") {
		t.Fatalf("placeholder: %d %q", res.StatusCode, body)
	}
	if res, _ := get(t, h, "GET", "/.keep"); res.StatusCode != 404 {
		t.Fatalf(".keep exposed: %d", res.StatusCode)
	}
}

func TestEmbeddedHandler(t *testing.T) {
	if res, _ := get(t, Handler(), "GET", "/"); res.StatusCode != 200 {
		t.Fatalf("embedded: %d", res.StatusCode)
	}
}
