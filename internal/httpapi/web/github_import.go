package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/githubrel"
	"github.com/wjzhangq/portguards/internal/store"
)

const releaseFetchTimeout = 3 * time.Minute

var elfMagic = []byte{0x7f, 'E', 'L', 'F'}

type githubImportItem struct {
	Arch    string       `json:"arch"`
	Package *PackageInfo `json:"package,omitempty"`
	Error   string       `json:"error,omitempty"`
}

type githubImportResponse struct {
	Tag     string             `json:"tag"`
	Version string             `json:"version"`
	Results []githubImportItem `json:"results"`
}

// importGitHubRelease stores the latest client binaries from GitHub releases.
func (s *Server) importGitHubRelease(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	rel, err := s.fetchLatestRelease(r.Context())
	if err != nil {
		return err
	}
	bins, err := githubrel.Select(rel)
	if errors.Is(err, githubrel.ErrNoBinary) {
		return errf(http.StatusNotFound, "not_found", "Release 中没有 portguard 二进制")
	}
	if err != nil {
		return badRequest("Release 内容无法识别")
	}
	out := make([]githubImportItem, 0, len(bins))
	for _, b := range bins {
		out = append(out, s.importOneRelease(r.Context(), b, rc.User.Itcode))
	}
	writeJSON(w, http.StatusOK, githubImportResponse{Tag: rel.TagName, Version: bins[0].Version, Results: out})
	return nil
}

func (s *Server) importOneRelease(ctx context.Context, b githubrel.Binary, by string) githubImportItem {
	item := githubImportItem{Arch: b.Arch}
	info, err := s.fetchReleaseBinary(ctx, b, by)
	if err != nil {
		item.Error = importErrText(err)
		return item
	}
	item.Package = &info
	return item
}

func importErrText(err error) string {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.Message
	}
	return "导入失败"
}

func (s *Server) fetchLatestRelease(ctx context.Context) (githubrel.Release, error) {
	base, host, httpsOnly, err := releaseAPI(s.GitHubAPI)
	if err != nil {
		return githubrel.Release{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, releaseFetchTimeout)
	defer cancel()
	u := base + "/repos/" + githubrel.Repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return githubrel.Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "portguard-server")
	resp, err := releaseHTTPClient(host, httpsOnly).Do(req)
	if err != nil {
		return githubrel.Release{}, errf(http.StatusBadGateway, "github", "无法获取 GitHub Release")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return githubrel.Release{}, errf(http.StatusBadGateway, "github", "无法获取 GitHub Release")
	}
	var rel githubrel.Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return githubrel.Release{}, badRequest("Release 内容无法识别")
	}
	return rel, nil
}

func (s *Server) fetchReleaseBinary(ctx context.Context, b githubrel.Binary, by string) (PackageInfo, error) {
	_, host, httpsOnly, err := releaseAPI(s.GitHubAPI)
	if err != nil {
		return PackageInfo{}, err
	}
	u, err := url.Parse(b.URL)
	if err != nil || !releaseURLAllowed(u, host, httpsOnly) {
		return PackageInfo{}, badRequest("下载地址被拒绝")
	}
	body, n, err := downloadRelease(ctx, u, host, httpsOnly)
	if err != nil {
		return PackageInfo{}, err
	}
	return s.saveDownloaded(ctx, b, by, body, n)
}

func downloadRelease(ctx context.Context, u *url.URL, host string, httpsOnly bool) ([]byte, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, releaseFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "portguard-server")
	resp, err := releaseHTTPClient(host, httpsOnly).Do(req)
	if err != nil {
		return nil, 0, errf(http.StatusBadGateway, "github", "无法下载升级包")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, errf(http.StatusBadGateway, "github", "无法下载升级包")
	}
	if resp.ContentLength > githubrel.MaxBinary {
		return nil, 0, errf(http.StatusRequestEntityTooLarge, "too_large", "文件超过 64 MiB")
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, githubrel.MaxBinary+1))
	if err != nil {
		return nil, 0, errf(http.StatusBadGateway, "github", "无法下载升级包")
	}
	if int64(len(buf)) > githubrel.MaxBinary {
		return nil, 0, errf(http.StatusRequestEntityTooLarge, "too_large", "文件超过 64 MiB")
	}
	return buf, int64(len(buf)), nil
}

func (s *Server) saveDownloaded(ctx context.Context, b githubrel.Binary, by string, body []byte, n int64) (PackageInfo, error) {
	if n == 0 || !bytes.HasPrefix(body, elfMagic) {
		return PackageInfo{}, badRequest("不是 portguard 可执行文件")
	}
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	dst, err := s.packagePath(sha)
	if err != nil {
		return PackageInfo{}, err
	}
	if err := os.WriteFile(dst, body, 0o640); err != nil {
		return PackageInfo{}, fmt.Errorf("write package: %w", err)
	}
	pkg := &store.UpgradePackage{
		Version: b.Version, Arch: b.Arch, SHA256: sha, Size: n,
		Filename: safeAttachmentName(b.Name), UploadedBy: by,
	}
	if err := s.Store.CreatePackage(ctx, pkg); err != nil {
		s.removeUnreferenced(ctx, sha, dst)
		if errors.Is(err, store.ErrConflict) {
			return PackageInfo{}, errf(http.StatusConflict, "duplicate", "升级包已存在")
		}
		return PackageInfo{}, fmt.Errorf("create package: %w", err)
	}
	info := toPackageInfo(pkg)
	return info, nil
}

func releaseAPI(override string) (base, host string, httpsOnly bool, err error) {
	raw := "https://api.github.com"
	if override != "" {
		raw = override
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", false, fmt.Errorf("github api base")
	}
	if override == "" && u.Scheme != "https" {
		return "", "", false, fmt.Errorf("github api base")
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return strings.TrimRight(u.String(), "/"), u.Host, u.Scheme == "https", nil
}

func releaseURLAllowed(u *url.URL, apiHost string, httpsOnly bool) bool {
	if u == nil || u.User != nil || u.Host == "" {
		return false
	}
	if httpsOnly && u.Scheme != "https" {
		return false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	switch u.Hostname() {
	case "github.com", "api.github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return true
	}
	return !httpsOnly && u.Host == apiHost
}

func releaseHTTPClient(apiHost string, httpsOnly bool) *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || !releaseURLAllowed(req.URL, apiHost, httpsOnly) {
				return errors.New("redirect refused")
			}
			return nil
		},
	}
}
