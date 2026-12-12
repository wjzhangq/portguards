package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

const packageDownloadTTL = time.Hour

var sha256Re = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// PackageDownloadLink is a short-lived URL plus the command that downloads and runs it.
type PackageDownloadLink struct {
	URL       string `json:"url"`
	Command   string `json:"command"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	Filename  string `json:"filename"`
	ExpiresAt string `json:"expires_at"`
}

// createPackageDownloadLink issues a copyable URL for one package.
// The token is not written to the audit log.
func (s *Server) createPackageDownloadLink(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	pkg, err := s.packageForLink(r)
	if err != nil {
		return err
	}
	expires := time.Now().Add(packageDownloadTTL)
	raw, err := s.Store.CreatePackageDownloadToken(r.Context(), pkg.ID, expires)
	if err != nil {
		return fmt.Errorf("create package download token: %w", err)
	}
	link, err := s.packageLink(r, pkg, raw, expires)
	if err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{
		Actor: rc.User.Itcode, Action: "package_download_link", OK: true,
		Detail: map[string]any{"package_id": pkg.ID, "version": pkg.Version, "arch": pkg.Arch},
	})
	writeJSON(w, http.StatusCreated, link)
	return nil
}

func (s *Server) packageForLink(r *http.Request) (*store.UpgradePackage, error) {
	id, err := pathInt64(r, "id")
	if err != nil {
		return nil, err
	}
	pkg, err := s.Store.PackageByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, errf(http.StatusNotFound, "not_found", "升级包不存在")
		}
		return nil, fmt.Errorf("get package: %w", err)
	}
	f, err := s.openPackageFile(pkg)
	if err != nil {
		return nil, errf(http.StatusNotFound, "not_found", "升级包文件不存在")
	}
	f.Close()
	return pkg, nil
}

func (s *Server) packageLink(r *http.Request, pkg *store.UpgradePackage, raw string, expires time.Time) (PackageDownloadLink, error) {
	origin, err := publicOrigin(r, s.RealIP != nil && s.RealIP.IsHTTPS(r))
	if err != nil {
		return PackageDownloadLink{}, err
	}
	u := origin + "/download/package/" + raw
	cmd, err := manualExecCommand(u, pkg.SHA256)
	if err != nil {
		return PackageDownloadLink{}, fmt.Errorf("manual command: %w", err)
	}
	return PackageDownloadLink{
		URL: u, Command: cmd, SHA256: pkg.SHA256, Size: pkg.Size,
		Version: pkg.Version, Arch: pkg.Arch, Filename: pkg.Filename,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
	}, nil
}

func publicOrigin(r *http.Request, https bool) (string, error) {
	if !safeHost(r.Host) {
		return "", badRequest("无法生成下载地址")
	}
	scheme := "http"
	if https {
		scheme = "https"
	}
	return scheme + "://" + r.Host, nil
}

func safeHost(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	for _, c := range host {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '-' || c == ':' || c == '[' || c == ']':
		default:
			return false
		}
	}
	return true
}

// manualExecCommand downloads the file, checks its SHA-256, and runs --version.
func manualExecCommand(rawURL, sha string) (string, error) {
	if !sha256Re.MatchString(sha) || strings.Contains(rawURL, "'") {
		return "", fmt.Errorf("refusing unsafe command")
	}
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return "", fmt.Errorf("refusing unsafe command")
	}
	return "curl -fsSL -o portguard.new '" + rawURL +
		"' && echo '" + sha + "  portguard.new' | sha256sum -c - && chmod +x portguard.new && ./portguard.new --version", nil
}

// downloadPackage serves a package by a manual download token.
// The token is consumed only after the file is known to exist, and it is never logged.
func (s *Server) downloadPackage(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	rawToken := r.PathValue("token")
	if rawToken == "" {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	now := time.Now()
	hash := token.Hash(rawToken)
	id, err := s.Store.PeekPackageDownloadToken(r.Context(), hash, now)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	f, pkg, err := s.openPackageByID(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	defer f.Close()
	if _, err := s.Store.ConsumePackageDownloadToken(r.Context(), hash, now); err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	writePackage(w, f, pkg)
	return nil
}

func (s *Server) openPackageByID(ctx context.Context, id int64) (*os.File, *store.UpgradePackage, error) {
	pkg, err := s.Store.PackageByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.openPackageFile(pkg)
	if err != nil {
		return nil, nil, err
	}
	return f, pkg, nil
}

func (s *Server) openPackageFile(pkg *store.UpgradePackage) (*os.File, error) {
	filePath, err := s.packagePath(pkg.SHA256)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(filePath)
	if err != nil || st.Size() != pkg.Size {
		return nil, os.ErrNotExist
	}
	return os.Open(filePath)
}

func writePackage(w http.ResponseWriter, f *os.File, pkg *store.UpgradePackage) {
	name := safeAttachmentName(pkg.Filename)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(pkg.Size, 10))
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(http.StatusOK)
	io.Copy(w, f)
}
