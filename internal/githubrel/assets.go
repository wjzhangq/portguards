// Package githubrel selects portguard binaries from a GitHub release.
// The client runs the downloaded file as the portguard executable, so the
// outer tar.gz published beside it is not an upgrade package.
package githubrel

import (
	"errors"
	"net/url"
	"regexp"
	"sort"
)

const (
	// Repo is the client repository that publishes release binaries.
	Repo = "wjzhangq/portguard"
	// MaxBinary is the largest accepted portguard executable.
	MaxBinary = 64 << 20
)

var (
	// ErrNoBinary means the release has no portguard executable.
	ErrNoBinary = errors.New("no portguard binary")
	// ErrBadRelease means the release payload cannot be used.
	ErrBadRelease = errors.New("bad release")
	versionRe     = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)
)

// Release is the subset of a GitHub release API object we read.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

// Asset is one published file.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Binary is a portguard executable for one client arch.
type Binary struct {
	Arch    string
	Version string
	Name    string
	URL     string
	Size    int64
}

// Select returns the amd64 and arm64 portguard executables in a release.
// x86_64 maps to amd64 and aarch64 maps to arm64. Checksums, pgctl, and
// tar.gz assets are ignored. Version is the tag without a leading v.
func Select(rel Release) ([]Binary, error) {
	version, err := versionOf(rel.TagName)
	if err != nil {
		return nil, err
	}
	out, err := pick(rel, version)
	if err != nil || len(out) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, ErrNoBinary
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Arch < out[j].Arch })
	return out, nil
}

func versionOf(tag string) (string, error) {
	if len(tag) < 2 || len(tag) > 65 || tag[0] != 'v' || !versionRe.MatchString(tag[1:]) {
		return "", ErrBadRelease
	}
	return tag[1:], nil
}

func pick(rel Release, version string) ([]Binary, error) {
	var out []Binary
	seen := map[string]bool{}
	for _, a := range rel.Assets {
		arch, ok := archOf(rel.TagName, a.Name)
		if !ok {
			continue
		}
		if seen[arch] || a.Size < 0 || a.Size > MaxBinary || !httpURL(a.URL) {
			return nil, ErrBadRelease
		}
		seen[arch] = true
		out = append(out, Binary{Arch: arch, Version: version, Name: a.Name, URL: a.URL, Size: a.Size})
	}
	return out, nil
}

func archOf(tag, name string) (string, bool) {
	switch name {
	case "portguard-" + tag + "-x86_64-unknown-linux-musl":
		return "amd64", true
	case "portguard-" + tag + "-aarch64-unknown-linux-musl":
		return "arm64", true
	default:
		return "", false
	}
}

func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http"
}
