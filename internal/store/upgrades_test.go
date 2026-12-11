package store

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/token"
)

func openTestUpgrade(t *testing.T) (*Store, context.Context) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sub", "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, context.Background()
}

func TestUpgradePackagesCRUD(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	// Create first package
	pkg1 := &UpgradePackage{
		Version:    "1.2.3",
		Arch:       "amd64",
		SHA256:     "abc123def456",
		Size:       1024,
		UploadedBy: "alice",
	}
	if err := s.CreatePackage(ctx, pkg1); err != nil {
		t.Fatal(err)
	}
	if pkg1.ID != 1 {
		t.Fatalf("expected ID=1, got %d", pkg1.ID)
	}
	if pkg1.CreatedAt.IsZero() {
		t.Fatal("CreatedAt should be set")
	}

	// Create second package with same version but different arch
	pkg2 := &UpgradePackage{
		Version:    "1.2.3",
		Arch:       "arm64",
		SHA256:     "xyz789",
		Size:       2048,
		UploadedBy: "bob",
	}
	if err := s.CreatePackage(ctx, pkg2); err != nil {
		t.Fatal(err)
	}

	// Try to create duplicate (version, arch) - should fail
	pkg3 := &UpgradePackage{
		Version:    "1.2.3",
		Arch:       "amd64",
		SHA256:     "different",
		Size:       999,
		UploadedBy: "charlie",
	}
	if err := s.CreatePackage(ctx, pkg3); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}

	// List packages
	pkgs, err := s.ListPackages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("expected 2 packages, got %d", len(pkgs))
	}
	if pkgs[0].ID != 2 || pkgs[0].Version != "1.2.3" || pkgs[0].Arch != "arm64" {
		t.Fatalf("first package wrong: %+v", pkgs[0])
	}
	if pkgs[1].ID != 1 || pkgs[1].Version != "1.2.3" || pkgs[1].Arch != "amd64" {
		t.Fatalf("second package wrong: %+v", pkgs[1])
	}

	// PackageByID
	p, err := s.PackageByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != "1.2.3" || p.Arch != "amd64" {
		t.Fatalf("package by id wrong: %+v", p)
	}

	// PackageByVersionArch
	p, err = s.PackageByVersionArch(ctx, "1.2.3", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != 2 {
		t.Fatalf("package by version/arch wrong: %+v", p)
	}

	// Package not found
	_, err = s.PackageByID(ctx, 999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpgradePackagesDelete(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	// Create package
	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	// Delete should succeed when not referenced
	if err := s.DeletePackage(ctx, pkg.ID); err != nil {
		t.Fatal(err)
	}

	// Delete non-existent should return not found
	if err := s.DeletePackage(ctx, pkg.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}

	// Create package and upgrade referencing it
	pkg2 := &UpgradePackage{
		Version:    "2.0.0",
		Arch:       "amd64",
		SHA256:     "sha456",
		Size:       600,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg2); err != nil {
		t.Fatal(err)
	}

	client := &Client{MAC: "aa:bb:cc:dd:ee:01", ClientIP: "10.0.0.1"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_xxx",
		ClientID:    client.ID,
		PackageID:   pkg2.ID,
		FromVersion: "1.0.0",
		ToVersion:   "2.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	// Delete referenced package should fail
	if err := s.DeletePackage(ctx, pkg2.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict for referenced package, got %v", err)
	}
}

func TestCreateUpgradeActiveConstraint(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	// Create client
	client := &Client{MAC: "aa:bb:cc:dd:ee:02", ClientIP: "10.0.0.2"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	// Create package
	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	// Create first upgrade (queued)
	up1 := &Upgrade{
		ID:          "upg_first",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up1); err != nil {
		t.Fatal(err)
	}

	// Create second upgrade for same client should fail
	up2 := &Upgrade{
		ID:          "upg_second",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up2); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict for active upgrade, got %v", err)
	}

	// Mark first upgrade as sent - still active, should still fail
	if err := s.MarkUpgradeSent(ctx, up1.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	up2.ID = "upg_second2"
	if err := s.CreateUpgrade(ctx, up2); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict when sent, got %v", err)
	}

	// Mark as succeeded - should allow new upgrade now
	if err := s.FinishUpgrade(ctx, up1.ID, UpgradeSucceeded, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}

	// Should succeed now
	if err := s.CreateUpgrade(ctx, up2); err != nil {
		t.Fatal(err)
	}
}

func TestActiveUpgrade(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:03", ClientIP: "10.0.0.3"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	// No active upgrade initially
	_, err := s.ActiveUpgrade(ctx, client.ID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound when no active upgrade, got %v", err)
	}

	// Create queued upgrade
	up1 := &Upgrade{
		ID:          "upg_queued",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up1); err != nil {
		t.Fatal(err)
	}

	// ActiveUpgrade should return it
	up, err := s.ActiveUpgrade(ctx, client.ID)
	if err != nil {
		t.Fatal(err)
	}
	if up.ID != "upg_queued" || up.Status != UpgradeQueued || !up.SentAt.IsZero() {
		t.Fatalf("wrong active upgrade: %+v", up)
	}

	// Mark sent - should still be active
	if err := s.MarkUpgradeSent(ctx, up1.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	up, err = s.ActiveUpgrade(ctx, client.ID)
	if err != nil || up.ID != "upg_queued" || up.Status != UpgradeSent {
		t.Fatalf("sent upgrade should still be active: %+v", up)
	}

	// Finish - no active upgrade remains
	if err := s.FinishUpgrade(ctx, up1.ID, UpgradeSucceeded, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ActiveUpgrade(ctx, client.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finished upgrade should not be active, got %v", err)
	}
}

func TestUpgradeLifecycle(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:04", ClientIP: "10.0.0.4"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "2.0.0",
		Arch:       "amd64",
		SHA256:     "sha256789",
		Size:       1024,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)

	// Create upgrade
	up := &Upgrade{
		ID:          "upg_lifecycle",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "1.0.0",
		ToVersion:   "2.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
		CreatedAt:   now,
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	// Mark sent
	sentAt := now.Add(time.Second)
	if err := s.MarkUpgradeSent(ctx, up.ID, sentAt); err != nil {
		t.Fatal(err)
	}
	upt, err := s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeSent || upt.SentAt.Unix() != sentAt.Unix() {
		t.Fatalf("sent state wrong: %+v", upt)
	}

	// Update stage
	if err := s.UpdateUpgradeStage(ctx, up.ID, "downloading"); err != nil {
		t.Fatal(err)
	}
	upt, err = s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Stage != "downloading" {
		t.Fatalf("stage not updated: %+v", upt)
	}

	// Mark restarting
	restartingAt := sentAt.Add(time.Second)
	if err := s.MarkUpgradeRestarting(ctx, up.ID, "restarting", restartingAt); err != nil {
		t.Fatal(err)
	}
	upt, err = s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeRestarting || upt.Stage != "restarting" {
		t.Fatalf("restarting state wrong: %+v", upt)
	}

	// Finish as succeeded
	finishedAt := restartingAt.Add(time.Second)
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeSucceeded, "done", "", finishedAt); err != nil {
		t.Fatal(err)
	}
	upt, err = s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeSucceeded || upt.FinishedAt.Unix() != finishedAt.Unix() || upt.Error != "" {
		t.Fatalf("finished state wrong: %+v", upt)
	}
}

func TestFinishUpgradeIdempotent(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:05", ClientIP: "10.0.0.5"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_idem",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	now := time.Now()

	// First finish - should succeed
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeSucceeded, "done", "", now); err != nil {
		t.Fatal(err)
	}

	// Second finish with same status - should return not found (already finished)
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeSucceeded, "done", "", now.Add(time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for already finished, got %v", err)
	}

	// Third finish with different status - should also return not found
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeFailed, "err", "", now.Add(time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for already finished (different status), got %v", err)
	}

	// Verify final state unchanged
	upt, err := s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeSucceeded || upt.Error != "" {
		t.Fatalf("state should be unchanged: %+v", upt)
	}
}

func TestFinishUpgradeInvalidStatus(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:06", ClientIP: "10.0.0.6"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_invalid",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	// Try to finish with queued status - should fail
	now := time.Now()
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeQueued, "", "", now); err == nil {
		t.Fatal("expected error for invalid status")
	}
}

func TestListUpgrades(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client1 := &Client{MAC: "aa:bb:cc:dd:ee:07", ClientIP: "10.0.0.7"}
	client2 := &Client{MAC: "aa:bb:cc:dd:ee:08", ClientIP: "10.0.0.8"}
	if err := s.CreateClient(ctx, client1); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateClient(ctx, client2); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)

	// Create upgrades
	for i, up := range []*Upgrade{
		{ID: "upg1", ClientID: client1.ID, PackageID: pkg.ID, FromVersion: "0.9", ToVersion: "1.0", Status: UpgradeSucceeded, Operator: "admin", CreatedAt: now},
		{ID: "upg2", ClientID: client1.ID, PackageID: pkg.ID, FromVersion: "0.9", ToVersion: "1.0", Status: UpgradeQueued, Operator: "admin", CreatedAt: now.Add(time.Second)},
		{ID: "upg3", ClientID: client2.ID, PackageID: pkg.ID, FromVersion: "0.9", ToVersion: "1.0", Status: UpgradeSent, Operator: "bob", CreatedAt: now.Add(2 * time.Second)},
	} {
		if err := s.CreateUpgrade(ctx, up); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	// List all
	all, err := s.ListUpgrades(ctx, UpgradeFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 upgrades, got %d", len(all))
	}

	// Filter by client
	client1Upgrades, err := s.ListUpgrades(ctx, UpgradeFilter{ClientID: client1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(client1Upgrades) != 2 {
		t.Fatalf("expected 2 upgrades for client1, got %d", len(client1Upgrades))
	}

	// Filter by status
	sentUpgrades, err := s.ListUpgrades(ctx, UpgradeFilter{Status: UpgradeSent})
	if err != nil {
		t.Fatal(err)
	}
	if len(sentUpgrades) != 1 || sentUpgrades[0].ID != "upg3" {
		t.Fatalf("expected 1 sent upgrade, got %d: %+v", len(sentUpgrades), sentUpgrades)
	}

	// Filter by both
	filtered, err := s.ListUpgrades(ctx, UpgradeFilter{ClientID: client1.ID, Status: UpgradeQueued})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != "upg2" {
		t.Fatalf("expected upg2, got %d: %+v", len(filtered), filtered)
	}
}

func TestDownloadTokens(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	// Create upgrade
	client := &Client{MAC: "aa:bb:cc:dd:ee:09", ClientIP: "10.0.0.9"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_token",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	expiresAt := now.Add(time.Hour)

	// Create token
	raw, err := s.CreateDownloadToken(ctx, up.ID, client.ID, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 || strings.HasPrefix(raw, "sk_") {
		t.Fatalf("token should be 32-byte base64url, got %q (%v)", raw, err)
	}
	if id, err := s.PeekDownloadToken(ctx, token.Hash(raw), now); err != nil || id != up.ID {
		t.Fatalf("peek: %s %v", id, err)
	}

	// Consume first download
	upgradeID, err := s.ConsumeDownloadToken(ctx, token.Hash(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	if upgradeID != up.ID {
		t.Fatalf("wrong upgrade ID: %s", upgradeID)
	}

	// Consume second download
	upgradeID, err = s.ConsumeDownloadToken(ctx, token.Hash(raw), now.Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if upgradeID != up.ID {
		t.Fatalf("wrong upgrade ID: %s", upgradeID)
	}

	// Consume third download
	upgradeID, err = s.ConsumeDownloadToken(ctx, token.Hash(raw), now.Add(20*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if upgradeID != up.ID {
		t.Fatalf("wrong upgrade ID: %s", upgradeID)
	}

	// Fourth download should fail (exhausted)
	upgradeID, err = s.ConsumeDownloadToken(ctx, token.Hash(raw), now.Add(30*time.Minute))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for exhausted token, got %v (upgradeID=%s)", err, upgradeID)
	}
}

func TestDownloadTokenExpiry(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:10", ClientIP: "10.0.0.10"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_expiry",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	expiresAt := now.Add(time.Hour)

	// Create token
	raw, err := s.CreateDownloadToken(ctx, up.ID, client.ID, expiresAt)
	if err != nil {
		t.Fatal(err)
	}

	// Consume before expiry - should succeed
	upgradeID, err := s.ConsumeDownloadToken(ctx, token.Hash(raw), now.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if upgradeID != up.ID {
		t.Fatalf("expected success before expiry, got %s", upgradeID)
	}

	// Consume after expiry - should fail
	upgradeID, err = s.ConsumeDownloadToken(ctx, token.Hash(raw), now.Add(2*time.Hour))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for expired token, got %v", err)
	}
}

func TestDownloadTokenInvalidHash(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:11", ClientIP: "10.0.0.11"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_invalid",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	now := time.Now()

	// Try with random hash
	upgradeID, err := s.ConsumeDownloadToken(ctx, "nonexistenthash123", now)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for invalid hash, got %v (upgradeID=%s)", err, upgradeID)
	}
}

func TestCancelUpgrade(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:12", ClientIP: "10.0.0.12"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	now := time.Now()

	// Try to cancel non-existent upgrade
	if err := s.CancelUpgrade(ctx, "upg_nosuch", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}

	// Create queued upgrade
	up := &Upgrade{
		ID:          "upg_cancel",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	// Cancel should succeed
	if err := s.CancelUpgrade(ctx, up.ID, now); err != nil {
		t.Fatal(err)
	}

	// Verify status changed
	upt, err := s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeCanceled {
		t.Fatalf("expected canceled, got %s", upt.Status)
	}

	// Cancel again should fail (not queued anymore)
	if err := s.CancelUpgrade(ctx, up.ID, now.Add(time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for non-queued, got %v", err)
	}
}

func TestExpireStaleUpgrades(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:13", ClientIP: "10.0.0.13"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	now := time.Now()

	// Create sent upgrade with old sent_at
	old := now.Add(-15 * time.Minute)
	up := &Upgrade{
		ID:          "upg_stale",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkUpgradeSent(ctx, up.ID, old); err != nil {
		t.Fatal(err)
	}

	// Expire should return the stale upgrade
	cutoff := now.Add(-10 * time.Minute)
	stale, err := s.ExpireStaleUpgrades(ctx, cutoff, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0].ID != "upg_stale" {
		t.Fatalf("expected stale upgrade, got: %+v", stale)
	}

	// Verify status changed
	upt, err := s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.Status != UpgradeUnknown || upt.Error != "no result from client" {
		t.Fatalf("wrong final state: %+v", upt)
	}

	// Expire again should return empty
	stale, err = s.ExpireStaleUpgrades(ctx, cutoff, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 0 {
		t.Fatalf("expected no stale upgrades, got: %+v", stale)
	}
}

func TestMarkUpgradeRestartingPreservesSentAt(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:14", ClientIP: "10.0.0.14"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	sentAt := now.Add(-time.Minute)

	// Create upgrade and mark sent
	up := &Upgrade{
		ID:          "upg_preserve",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkUpgradeSent(ctx, up.ID, sentAt); err != nil {
		t.Fatal(err)
	}

	// Mark restarting with later time
	restartingAt := now
	if err := s.MarkUpgradeRestarting(ctx, up.ID, "downloading", restartingAt); err != nil {
		t.Fatal(err)
	}

	// sent_at should be preserved (not overwritten)
	upt, err := s.UpgradeByID(ctx, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if upt.SentAt.Unix() != sentAt.Unix() {
		t.Fatalf("sent_at should be preserved: got %v, want %v", upt.SentAt, sentAt)
	}
	if upt.Status != UpgradeRestarting || upt.Stage != "downloading" {
		t.Fatalf("wrong state: %+v", upt)
	}
}

func TestUpgradeFilterEmptyClientID(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	// Create upgrade with empty client ID - should still work
	client := &Client{MAC: "aa:bb:cc:dd:ee:15", ClientIP: "10.0.0.15"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}

	pkg := &UpgradePackage{
		Version:    "1.0.0",
		Arch:       "amd64",
		SHA256:     "sha123",
		Size:       500,
		UploadedBy: "admin",
	}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}

	up := &Upgrade{
		ID:          "upg_filter",
		ClientID:    client.ID,
		PackageID:   pkg.ID,
		FromVersion: "0.9.0",
		ToVersion:   "1.0.0",
		Status:      UpgradeQueued,
		Operator:    "admin",
	}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}

	// List with empty filter should return it
	all, err := s.ListUpgrades(ctx, UpgradeFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("expected 1 upgrade, got %d", len(all))
	}
}

func TestNewUpgradeID(t *testing.T) {
	id1 := NewUpgradeID()
	id2 := NewUpgradeID()

	if !strings.HasPrefix(id1, "upg_") {
		t.Fatalf("ID should start with 'upg_': %s", id1)
	}
	if len(id1) != 16 {
		t.Fatalf("ID length wrong: %d", len(id1))
	}
	if id1 == id2 {
		t.Fatal("IDs should be unique")
	}
}

func TestDownloadTokenConcurrent(t *testing.T) {
	s, ctx := openTestUpgrade(t)

	client := &Client{MAC: "aa:bb:cc:dd:ee:30", ClientIP: "10.0.0.30"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}
	pkg := &UpgradePackage{Version: "1.0.0", Arch: "amd64", SHA256: "sha123", Size: 500, UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	up := &Upgrade{ID: "upg_concurrent", ClientID: client.ID, PackageID: pkg.ID,
		ToVersion: "1.0.0", Status: UpgradeQueued, Operator: "admin"}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	raw, err := s.CreateDownloadToken(ctx, up.ID, client.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	const n = 10
	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.ConsumeDownloadToken(ctx, token.Hash(raw), now); err == nil {
				ok.Add(1)
			} else if !errors.Is(err, ErrNotFound) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := ok.Load(); got != 3 {
		t.Fatalf("want exactly 3 successful downloads, got %d", got)
	}
}

func TestAcceptedUpgradeBlocksAnother(t *testing.T) {
	s, ctx := openTestUpgrade(t)
	client := &Client{MAC: "aa:bb:cc:dd:ee:91", ClientIP: "10.0.0.91"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}
	pkg := &UpgradePackage{Version: "1.0.0", Arch: "amd64", SHA256: "sha-acc", Size: 8, UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	up := &Upgrade{ID: "upg_acc", ClientID: client.ID, PackageID: pkg.ID, ToVersion: "1.0.0", Status: UpgradeAccepted, Operator: "admin"}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}
	got, err := s.ActiveUpgrade(ctx, client.ID)
	if err != nil || got.Status != UpgradeAccepted {
		t.Fatalf("active %+v %v", got, err)
	}
	other := &Upgrade{ID: "upg_acc2", ClientID: client.ID, PackageID: pkg.ID, ToVersion: "1.0.0", Status: UpgradeQueued, Operator: "admin"}
	if err := s.CreateUpgrade(ctx, other); !errors.Is(err, ErrConflict) {
		t.Fatalf("second active upgrade: %v", err)
	}
}

func TestFinishUpgradeFromUnknown(t *testing.T) {
	s, ctx := openTestUpgrade(t)
	client := &Client{MAC: "aa:bb:cc:dd:ee:92", ClientIP: "10.0.0.92"}
	if err := s.CreateClient(ctx, client); err != nil {
		t.Fatal(err)
	}
	pkg := &UpgradePackage{Version: "1.0.0", Arch: "amd64", SHA256: "sha-unk", Size: 8, UploadedBy: "admin"}
	if err := s.CreatePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	up := &Upgrade{ID: "upg_unknown", ClientID: client.ID, PackageID: pkg.ID, ToVersion: "1.0.0", Status: UpgradeUnknown, Operator: "admin"}
	if err := s.CreateUpgrade(ctx, up); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeSucceeded, "succeeded", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.UpgradeByID(ctx, up.ID)
	if err != nil || got.Status != UpgradeSucceeded {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.FinishUpgrade(ctx, up.ID, UpgradeFailed, "err", "", time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("succeeded should stay closed, got %v", err)
	}
}
