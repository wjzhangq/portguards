package web

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

const (
	maxUpgradePackageSize = 64 << 20 // 64 MiB
	multipartOverhead     = 1 << 20  // room for form fields and boundaries
	maxBatchClients       = 500
)

// PackageInfo represents an upgrade package for API responses.
type PackageInfo struct {
	ID         int64  `json:"id"`
	Version    string `json:"version"`
	Arch       string `json:"arch"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
	Filename   string `json:"filename"`
	UploadedBy string `json:"uploaded_by"`
	CreatedAt  string `json:"created_at"`
}

// UpgradeInfo represents an upgrade for API responses.
type UpgradeInfo struct {
	ID          string  `json:"id"`
	ClientID    string  `json:"client_id"`
	PackageID   int64   `json:"package_id"`
	FromVersion string  `json:"from_version"`
	ToVersion   string  `json:"to_version"`
	Status      string  `json:"status"`
	Stage       string  `json:"stage"`
	Error       string  `json:"error"`
	Operator    string  `json:"operator"`
	Forced      bool    `json:"forced"`
	CreatedAt   string  `json:"created_at"`
	SentAt      *string `json:"sent_at,omitempty"`
	FinishedAt  *string `json:"finished_at,omitempty"`
}

// BatchUpgradeResult is the outcome of a batch upgrade for one client.
type BatchUpgradeResult struct {
	ClientID  string  `json:"client_id"`
	UpgradeID *string `json:"upgrade_id,omitempty"`
	Error     *string `json:"error,omitempty"`
}

func toPackageInfo(p *store.UpgradePackage) PackageInfo {
	return PackageInfo{ID: p.ID, Version: p.Version, Arch: p.Arch, SHA256: p.SHA256, Size: p.Size,
		Filename: p.Filename, UploadedBy: p.UploadedBy, CreatedAt: p.CreatedAt.Format(time.RFC3339)}
}

func optTime(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

func toUpgradeInfo(u *store.Upgrade) UpgradeInfo {
	return UpgradeInfo{ID: u.ID, ClientID: u.ClientID, PackageID: u.PackageID, FromVersion: u.FromVersion,
		ToVersion: u.ToVersion, Status: u.Status, Stage: u.Stage, Error: u.Error, Operator: u.Operator,
		Forced: u.Forced, CreatedAt: u.CreatedAt.Format(time.RFC3339), SentAt: optTime(u.SentAt),
		FinishedAt: optTime(u.FinishedAt)}
}

// packageDir is the directory holding package files, next to the database.
func (s *Server) packageDir() (string, error) {
	dir := filepath.Join(filepath.Dir(s.Cfg.Database), "upgrades")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create package dir: %w", err)
	}
	return dir, nil
}

// packagePath returns the file path of a package, rejecting a malformed sha.
func (s *Server) packagePath(sha string) (string, error) {
	if len(sha) != sha256.Size*2 {
		return "", fmt.Errorf("invalid sha256 %q", sha)
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return "", fmt.Errorf("invalid sha256 %q: %w", sha, err)
	}
	dir, err := s.packageDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, sha), nil
}

// listPackages returns all upgrade packages.
func (s *Server) listPackages(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	pkgs, err := s.Store.ListPackages(r.Context())
	if err != nil {
		return fmt.Errorf("list packages: %w", err)
	}
	result := make([]PackageInfo, 0, len(pkgs))
	for i := range pkgs {
		result = append(result, toPackageInfo(&pkgs[i]))
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

type packageUpload struct {
	version  string
	arch     string
	filename string
	sha      string
	size     int64
	tmp      string
}

// uploadPackage handles multipart file upload for upgrade packages.
func (s *Server) uploadPackage(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	up, err := s.readPackageUpload(w, r)
	if err != nil {
		return err
	}
	defer os.Remove(up.tmp)
	if err := validateUpgradeArchive(up.tmp); err != nil {
		return badRequest("升级包必须是包含 portguard 和 pgctl 的 tar.gz")
	}
	dst, err := s.packagePath(up.sha)
	if err != nil {
		return err
	}
	if err := os.Rename(up.tmp, dst); err != nil {
		return fmt.Errorf("rename package: %w", err)
	}
	pkg := &store.UpgradePackage{
		Version: up.version, Arch: up.arch, SHA256: up.sha, Size: up.size,
		Filename: safeAttachmentName(up.filename), UploadedBy: rc.User.Itcode,
	}
	if err := s.Store.CreatePackage(r.Context(), pkg); err != nil {
		s.removeUnreferenced(r.Context(), up.sha, dst)
		if errors.Is(err, store.ErrConflict) {
			return errf(http.StatusConflict, "duplicate", "升级包已存在")
		}
		return fmt.Errorf("create package: %w", err)
	}
	writeJSON(w, http.StatusCreated, toPackageInfo(pkg))
	return nil
}

func (s *Server) removeUnreferenced(ctx context.Context, sha, path string) {
	inUse, err := s.Store.PackageSHAInUse(ctx, sha)
	if err == nil && !inUse {
		os.Remove(path)
	}
}

func (s *Server) readPackageUpload(w http.ResponseWriter, r *http.Request) (packageUpload, error) {
	dir, err := s.packageDir()
	if err != nil {
		return packageUpload{}, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpgradePackageSize+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return packageUpload{}, badRequest("需要 multipart/form-data")
	}
	up, tmp, err := readPackageParts(mr, dir)
	if err != nil {
		if tmp != "" {
			os.Remove(tmp)
		}
		return packageUpload{}, err
	}
	if err := checkPackageMeta(up); err != nil {
		os.Remove(tmp)
		return packageUpload{}, err
	}
	up.tmp = tmp
	return up, nil
}

func readPackageParts(mr *multipart.Reader, dir string) (packageUpload, string, error) {
	tmp, err := os.CreateTemp(dir, ".tmp_*")
	if err != nil {
		return packageUpload{}, "", fmt.Errorf("create temp: %w", err)
	}
	defer tmp.Close()
	var up packageUpload
	hash := sha256.New()
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return packageUpload{}, tmp.Name(), fmt.Errorf("read part: %w", err)
		}
		if err := readPackagePart(part, &up, io.MultiWriter(tmp, hash)); err != nil {
			part.Close()
			return packageUpload{}, tmp.Name(), err
		}
		part.Close()
	}
	up.sha = hex.EncodeToString(hash.Sum(nil))
	return up, tmp.Name(), nil
}

func readPackagePart(part *multipart.Part, up *packageUpload, dst io.Writer) error {
	if part.FileName() == "" {
		value, err := io.ReadAll(io.LimitReader(part, 256))
		if err != nil {
			return fmt.Errorf("read field: %w", err)
		}
		switch part.FormName() {
		case "version":
			up.version = strings.TrimSpace(string(value))
		case "arch":
			up.arch = strings.TrimSpace(string(value))
		}
		return nil
	}
	up.filename = part.FileName()
	n, err := io.Copy(dst, io.LimitReader(part, maxUpgradePackageSize+1))
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}
	if n > maxUpgradePackageSize {
		return errf(http.StatusRequestEntityTooLarge, "too_large", "文件超过 64 MiB")
	}
	up.size = n
	return nil
}

func checkPackageMeta(up packageUpload) error {
	switch {
	case up.version == "":
		return badRequest("缺少 version")
	case up.arch == "":
		return badRequest("缺少 arch")
	case up.arch != "amd64" && up.arch != "arm64":
		return badRequest("arch 必须是 amd64 或 arm64")
	case up.filename == "" || up.size == 0:
		return badRequest("缺少升级包文件")
	default:
		return nil
	}
}

func validateUpgradeArchive(name string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean("/"+hdr.Name), "/")
		if strings.Contains(name, "/") {
			continue
		}
		if (name == "portguard" || name == "pgctl") && (hdr.Typeflag == tar.TypeReg || hdr.Typeflag == tar.TypeRegA) {
			found[name] = true
		}
	}
	if !found["portguard"] || !found["pgctl"] {
		return errors.New("missing binaries")
	}
	return nil
}

func safeAttachmentName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == '"' || r == ';' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "upgrade.tar.gz"
	}
	return name
}

// deletePackage removes an upgrade package.
func (s *Server) deletePackage(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathInt64(r, "id")
	if err != nil {
		return err
	}

	pkg, err := s.Store.PackageByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errf(http.StatusNotFound, "not_found", "升级包不存在")
		}
		return fmt.Errorf("get package: %w", err)
	}

	if err := s.Store.DeletePackage(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return errf(http.StatusConflict, "in_use", "升级包已被升级记录引用")
		}
		return fmt.Errorf("delete package: %w", err)
	}

	// Remove file if no other package references this sha
	inUse, err := s.Store.PackageSHAInUse(r.Context(), pkg.SHA256)
	if err != nil {
		return fmt.Errorf("check sha: %w", err)
	}
	if !inUse {
		if path, err := s.packagePath(pkg.SHA256); err == nil {
			os.Remove(path)
		}
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

// upgradeClient initiates an upgrade for a specific client.
func (s *Server) upgradeClient(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	clientID := r.PathValue("id")
	if clientID == "" {
		return badRequest("客户端 ID 缺失")
	}

	var req struct {
		PackageID int64 `json:"package_id"`
		Force     bool  `json:"force"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}

	up, err := s.startClientUpgrade(r.Context(), clientID, req.PackageID, rc.User.Itcode, req.Force)
	if err != nil {
		return upgradeAPIError(err)
	}

	writeJSON(w, http.StatusCreated, toUpgradeInfo(up))
	return nil
}

type batchUpgradeRequest struct {
	ClientIDs []string `json:"client_ids"`
	Version   string   `json:"version"`
	Arch      string   `json:"arch"`
	Force     bool     `json:"force"`
}

// batchUpgrade initiates upgrades for multiple clients.
// Force uses the administrator-chosen arch for every client.
func (s *Server) batchUpgrade(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var req batchUpgradeRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if len(req.ClientIDs) > maxBatchClients {
		return badRequest("客户端数量超过 500")
	}
	if req.Force && req.Arch != "amd64" && req.Arch != "arm64" {
		return badRequest("arch 必须是 amd64 或 arm64")
	}
	writeJSON(w, http.StatusOK, s.runBatch(r.Context(), req, rc.User.Itcode))
	return nil
}

func (s *Server) runBatch(ctx context.Context, req batchUpgradeRequest, operator string) []BatchUpgradeResult {
	out := make([]BatchUpgradeResult, 0, len(req.ClientIDs))
	var cached *store.UpgradePackage
	for _, cid := range req.ClientIDs {
		out = append(out, s.upgradeClientBatch(ctx, cid, req, operator, &cached))
	}
	return out
}

func (s *Server) upgradeClientBatch(ctx context.Context, cid string, req batchUpgradeRequest, operator string, cached **store.UpgradePackage) BatchUpgradeResult {
	pkg, errMsg := s.packageForBatch(ctx, cid, req, cached)
	if errMsg != "" {
		return BatchUpgradeResult{ClientID: cid, Error: &errMsg}
	}
	up, err := s.startClientUpgrade(ctx, cid, pkg.ID, operator, req.Force)
	if err != nil {
		msg := upgradeErrText(err)
		return BatchUpgradeResult{ClientID: cid, Error: &msg}
	}
	uid := up.ID
	return BatchUpgradeResult{ClientID: cid, UpgradeID: &uid}
}

func (s *Server) packageForBatch(ctx context.Context, cid string, req batchUpgradeRequest, cached **store.UpgradePackage) (*store.UpgradePackage, string) {
	arch := req.Arch
	if !req.Force {
		arch = s.Hub.ClientArch(cid)
		if arch == "" {
			return nil, "客户端离线或未报告架构"
		}
	}
	if *cached != nil && (*cached).Version == req.Version && (*cached).Arch == arch {
		return *cached, ""
	}
	pkg, err := s.Store.PackageByVersionArch(ctx, req.Version, arch)
	if err != nil {
		return nil, "找不到匹配的升级包"
	}
	*cached = pkg
	return pkg, ""
}

func (s *Server) startClientUpgrade(ctx context.Context, clientID string, packageID int64, operator string, force bool) (*store.Upgrade, error) {
	if force {
		return s.Hub.ForceUpgrade(ctx, clientID, packageID, operator)
	}
	return s.Hub.Upgrade(ctx, clientID, packageID, operator)
}

// listUpgrades returns upgrades filtered by client_id and status.
func (s *Server) listUpgrades(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	clientID := r.URL.Query().Get("client_id")
	status := r.URL.Query().Get("status")

	filter := store.UpgradeFilter{}
	if clientID != "" {
		filter.ClientID = clientID
	}
	if status != "" {
		filter.Status = status
	}

	upgrades, err := s.Store.ListUpgrades(r.Context(), filter)
	if err != nil {
		return fmt.Errorf("list upgrades: %w", err)
	}

	result := make([]UpgradeInfo, 0, len(upgrades))
	for i := range upgrades {
		result = append(result, toUpgradeInfo(&upgrades[i]))
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

// cancelUpgrade cancels a queued upgrade.
func (s *Server) cancelUpgrade(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	upgradeID := r.PathValue("id")
	if upgradeID == "" {
		return badRequest("升级 ID 缺失")
	}

	if err := s.Hub.CancelUpgrade(r.Context(), upgradeID, rc.User.Itcode); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return errf(http.StatusNotFound, "not_found", "升级记录不存在")
		case errors.Is(err, hub.ErrNotCancelable):
			return errf(http.StatusConflict, "not_cancelable", "升级无法取消")
		default:
			return fmt.Errorf("cancel: %w", err)
		}
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

func upgradeAPIError(err error) error {
	if msg := upgradeErrText(err); msg != "升级失败" {
		return errf(upgradeHTTPStatus(err), upgradeErrCode(err), msg)
	}
	return fmt.Errorf("upgrade: %w", err)
}

func upgradeHTTPStatus(err error) int {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, hub.ErrPackageNotFound):
		return http.StatusNotFound
	case errors.Is(err, hub.ErrArchMismatch), errors.Is(err, hub.ErrSameVersion):
		return http.StatusBadRequest
	default:
		return http.StatusConflict
	}
}

func upgradeErrCode(err error) string {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, hub.ErrPackageNotFound):
		return "not_found"
	case errors.Is(err, hub.ErrUpgradeUnsupported):
		return "unsupported"
	case errors.Is(err, hub.ErrArchMismatch):
		return "arch_mismatch"
	case errors.Is(err, hub.ErrSameVersion):
		return "same_version"
	case errors.Is(err, hub.ErrClientNotApproved):
		return "not_approved"
	default:
		return "already_upgrading"
	}
}

func upgradeErrText(err error) string {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "客户端不存在"
	case errors.Is(err, hub.ErrPackageNotFound):
		return "升级包不存在"
	case errors.Is(err, hub.ErrUpgradeUnsupported):
		return "客户端不支持升级"
	case errors.Is(err, hub.ErrArchMismatch):
		return "架构不匹配"
	case errors.Is(err, hub.ErrSameVersion):
		return "已是目标版本"
	case errors.Is(err, hub.ErrClientNotApproved):
		return "客户端未批准"
	case errors.Is(err, store.ErrConflict):
		return "客户端已在升级中"
	default:
		return "升级失败"
	}
}

// downloadUpgrade serves an upgrade package by token. The token is consumed
// only after the file is known to exist, and it is never written to the log.
func (s *Server) downloadUpgrade(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	rawToken := r.PathValue("token")
	if rawToken == "" {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	now := time.Now()
	hash := token.Hash(rawToken)
	upgradeID, err := s.Store.PeekDownloadToken(r.Context(), hash, now)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	f, pkg, err := s.openUpgradeFile(r.Context(), upgradeID)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	defer f.Close()
	if _, err := s.Store.ConsumeDownloadToken(r.Context(), hash, now); err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	name := safeAttachmentName(pkg.Filename)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", pkg.Size))
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(http.StatusOK)
	io.Copy(w, f)
	return nil
}

func (s *Server) openUpgradeFile(ctx context.Context, upgradeID string) (*os.File, *store.UpgradePackage, error) {
	up, err := s.Store.UpgradeByID(ctx, upgradeID)
	if err != nil {
		return nil, nil, err
	}
	pkg, err := s.Store.PackageByID(ctx, up.PackageID)
	if err != nil {
		return nil, nil, err
	}
	filePath, err := s.packagePath(pkg.SHA256)
	if err != nil {
		return nil, nil, err
	}
	st, err := os.Stat(filePath)
	if err != nil || st.Size() != pkg.Size {
		return nil, nil, os.ErrNotExist
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, nil, err
	}
	return f, pkg, nil
}
