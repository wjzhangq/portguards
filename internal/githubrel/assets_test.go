package githubrel

import "testing"

func TestSelectReleaseBinaries(t *testing.T) {
	rel := Release{
		TagName: "v1.1.1",
		Assets: []Asset{
			{Name: "pgctl-v1.1.1-x86_64-unknown-linux-musl", URL: "https://github.com/wjzhangq/portguard/releases/download/v1.1.1/pgctl", Size: 10},
			{Name: "portguard-v1.1.1-x86_64-unknown-linux-musl.tar.gz", URL: "https://github.com/wjzhangq/portguard/releases/download/v1.1.1/a.tar.gz", Size: 10},
			{Name: "portguard-v1.1.1-x86_64-unknown-linux-musl.sha256", URL: "https://github.com/wjzhangq/portguard/releases/download/v1.1.1/a.sha256", Size: 10},
			{Name: "portguard-v1.1.1-aarch64-unknown-linux-musl", URL: "https://github.com/wjzhangq/portguard/releases/download/v1.1.1/arm", Size: 20},
			{Name: "portguard-v1.1.1-x86_64-unknown-linux-musl", URL: "https://github.com/wjzhangq/portguard/releases/download/v1.1.1/amd", Size: 30},
		},
	}
	got, err := Select(rel)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Arch != "amd64" || got[0].Version != "1.1.1" || got[0].Name != "portguard-v1.1.1-x86_64-unknown-linux-musl" {
		t.Fatalf("amd64: %+v", got)
	}
	if got[1].Arch != "arm64" || got[1].Version != "1.1.1" || got[1].Size != 20 {
		t.Fatalf("arm64: %+v", got[1])
	}
}

func TestSelectRejectsEmptyAndUnsafe(t *testing.T) {
	if _, err := Select(Release{TagName: "v1.0.0"}); err != ErrNoBinary {
		t.Fatalf("empty: %v", err)
	}
	if _, err := Select(Release{TagName: "1.0.0"}); err != ErrBadRelease {
		t.Fatalf("tag: %v", err)
	}
	rel := Release{TagName: "v1.0.0", Assets: []Asset{{
		Name: "portguard-v1.0.0-x86_64-unknown-linux-musl",
		URL:  "https://user:pass@github.com/wjzhangq/portguard/x",
		Size: 1,
	}}}
	if _, err := Select(rel); err != ErrBadRelease {
		t.Fatalf("userinfo: %v", err)
	}
	rel.Assets[0].URL = "https://github.com/wjzhangq/portguard/x"
	rel.Assets[0].Size = MaxBinary + 1
	if _, err := Select(rel); err != ErrBadRelease {
		t.Fatalf("size: %v", err)
	}
}
