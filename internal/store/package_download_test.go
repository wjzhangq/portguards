package store

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/token"
)

func TestPackageDownloadToken(t *testing.T) {
	s, ctx := openTestUpgrade(t)
	pkg := &UpgradePackage{Version: "1.4.0", Arch: "amd64", SHA256: "abc", Size: 8, Filename: "portguard", UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	raw, err := s.CreatePackageDownloadToken(ctx, pkg.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 || strings.HasPrefix(raw, "sk_") {
		t.Fatalf("token should be 32-byte base64url, got %q (%v)", raw, err)
	}
	hash := token.Hash(raw)
	if id, err := s.PeekPackageDownloadToken(ctx, hash, now); err != nil || id != pkg.ID {
		t.Fatalf("peek: %d %v", id, err)
	}
	for i := 0; i < maxUpgradeDownloads; i++ {
		id, err := s.ConsumePackageDownloadToken(ctx, hash, now.Add(time.Duration(i)*time.Minute))
		if err != nil || id != pkg.ID {
			t.Fatalf("consume %d: %d %v", i, id, err)
		}
	}
	if _, err := s.ConsumePackageDownloadToken(ctx, hash, now.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("exhausted: %v", err)
	}
}

func TestPackageDownloadTokenExpiry(t *testing.T) {
	s, ctx := openTestUpgrade(t)
	pkg := &UpgradePackage{Version: "1.4.1", Arch: "arm64", SHA256: "def", Size: 8, Filename: "portguard", UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	raw, err := s.CreatePackageDownloadToken(ctx, pkg.ID, now.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PeekPackageDownloadToken(ctx, token.Hash(raw), now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired peek: %v", err)
	}
}

func TestPackageDownloadTokenDeletedWithPackage(t *testing.T) {
	s, ctx := openTestUpgrade(t)
	pkg := &UpgradePackage{Version: "1.4.2", Arch: "amd64", SHA256: "ghi", Size: 8, Filename: "portguard", UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	raw, err := s.CreatePackageDownloadToken(ctx, pkg.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePackage(ctx, pkg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PeekPackageDownloadToken(ctx, token.Hash(raw), now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token after delete: %v", err)
	}
}
