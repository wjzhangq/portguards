// Package relpkg reads a portguard GitHub release archive.
// The client runs a single ELF, so the tar.gz is unpacked here and only
// the portguard executable is kept.
package relpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
)

const (
	// MaxELF is the largest portguard executable the server will store.
	MaxELF = 64 << 20
	// maxMembers rejects archives that are not a release tarball.
	maxMembers = 16
	// maxTotal caps uncompressed bytes read from one archive.
	maxTotal = 3 * MaxELF
)

var (
	// ErrName means neither the filename nor the archive layout names a release.
	ErrName = errors.New("unrecognized release archive name")
	// ErrFormat means the gzip or tar payload is not a release archive.
	ErrFormat = errors.New("bad release archive")
	// ErrMissing means the expected portguard member is absent.
	ErrMissing = errors.New("portguard binary missing")
	// ErrELF means the portguard member is not an ELF file.
	ErrELF = errors.New("portguard is not an elf")
	// ErrLarge means a member or the archive exceeds the size cap.
	ErrLarge = errors.New("release archive too large")
	// ErrMismatch means the filename and the archived binary name disagree.
	ErrMismatch = errors.New("archive does not match filename")
)

var (
	elfMagic  = []byte{0x7f, 'E', 'L', 'F'}
	versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)
)

// Binary is the portguard executable taken out of a release archive.
type Binary struct {
	Version  string
	Arch     string
	Filename string
	ELF      []byte
}

type hit struct {
	stem    string
	version string
	arch    string
	data    []byte
}

// Open reads a .tar.gz or .tgz release archive.
// Filename portguard-v<version>-<target>.tar.gz selects that member.
// Any other filename is accepted when the archive contains exactly one such member.
func Open(filename string, r io.Reader) (Binary, error) {
	stem, named := archiveStem(filename)
	hits, err := scan(r)
	if err != nil {
		return Binary{}, err
	}
	if named {
		return matchStem(stem, hits)
	}
	return onlyHit(hits)
}

func archiveStem(filename string) (string, bool) {
	base := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	stem := strings.TrimSuffix(base, ".tar.gz")
	if stem == base {
		stem = strings.TrimSuffix(base, ".tgz")
	}
	if stem == base || stem == "" {
		return "", false
	}
	if ver, arch := splitStem(stem); ver == "" || arch == "" {
		return "", false
	}
	return stem, true
}

func splitStem(stem string) (version, arch string) {
	rest, ok := strings.CutPrefix(stem, "portguard-v")
	if !ok {
		return "", ""
	}
	switch {
	case strings.HasSuffix(rest, "-x86_64-unknown-linux-musl"):
		arch = "amd64"
		version = strings.TrimSuffix(rest, "-x86_64-unknown-linux-musl")
	case strings.HasSuffix(rest, "-aarch64-unknown-linux-musl"):
		arch = "arm64"
		version = strings.TrimSuffix(rest, "-aarch64-unknown-linux-musl")
	default:
		return "", ""
	}
	if version == "" || len(version) > 64 || !versionRe.MatchString(version) {
		return "", ""
	}
	return version, arch
}

func matchStem(stem string, hits []hit) (Binary, error) {
	var found *hit
	for i := range hits {
		if hits[i].stem != stem {
			continue
		}
		if found != nil {
			return Binary{}, ErrFormat
		}
		found = &hits[i]
	}
	if found == nil {
		if len(hits) > 0 {
			return Binary{}, ErrMismatch
		}
		return Binary{}, ErrMissing
	}
	if len(hits) != 1 {
		return Binary{}, ErrMismatch
	}
	return found.bin(), nil
}

func onlyHit(hits []hit) (Binary, error) {
	if len(hits) == 0 {
		return Binary{}, ErrName
	}
	if len(hits) != 1 {
		return Binary{}, ErrFormat
	}
	return hits[0].bin(), nil
}

func (h hit) bin() Binary {
	return Binary{Version: h.version, Arch: h.arch, Filename: h.stem, ELF: h.data}
}

func scan(r io.Reader) ([]hit, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, ErrFormat
	}
	defer zr.Close()
	return readTar(tar.NewReader(zr))
}

func readTar(tr *tar.Reader) ([]hit, error) {
	var hits []hit
	var total int64
	members := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return hits, nil
		}
		if err != nil {
			return nil, ErrFormat
		}
		members++
		if members > maxMembers {
			return nil, ErrFormat
		}
		h, ok, err := takeMember(tr, hdr, &total)
		if err != nil {
			return nil, err
		}
		if ok {
			hits = append(hits, h)
		}
	}
}

func takeMember(tr *tar.Reader, hdr *tar.Header, total *int64) (hit, bool, error) {
	if hdr.Size < 0 || hdr.Size > MaxELF {
		return hit{}, false, ErrLarge
	}
	*total += hdr.Size
	if *total > maxTotal {
		return hit{}, false, ErrLarge
	}
	name, ok := cleanMember(hdr.Name)
	if !ok {
		return hit{}, false, ErrFormat
	}
	stem, version, arch, want := portguardStem(name)
	if !want {
		return hit{}, false, discard(tr, hdr.Size)
	}
	if !regularFile(hdr) {
		return hit{}, false, ErrFormat
	}
	body, err := readExact(tr, hdr.Size)
	if err != nil {
		return hit{}, false, err
	}
	if !bytes.HasPrefix(body, elfMagic) {
		return hit{}, false, ErrELF
	}
	return hit{stem: stem, version: version, arch: arch, data: body}, true, nil
}

func portguardStem(name string) (stem, version, arch string, ok bool) {
	stem, ok = strings.CutSuffix(name, "/portguard")
	if !ok || stem == "" || strings.Contains(stem, "/") {
		return "", "", "", false
	}
	version, arch = splitStem(stem)
	if version == "" {
		return "", "", "", false
	}
	return stem, version, arch, true
}

func cleanMember(name string) (string, bool) {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.Contains(name, "\x00") {
		return "", false
	}
	c := path.Clean(name)
	if c == "." || strings.HasPrefix(c, "/") || c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	return c, true
}

func regularFile(hdr *tar.Header) bool {
	return hdr.Typeflag == tar.TypeReg || hdr.Typeflag == tar.TypeRegA
}

func readExact(r io.Reader, n int64) ([]byte, error) {
	buf, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil {
		return nil, ErrFormat
	}
	if int64(len(buf)) != n {
		return nil, ErrFormat
	}
	return buf, nil
}

func discard(r io.Reader, n int64) error {
	_, err := io.Copy(io.Discard, io.LimitReader(r, n))
	if err != nil {
		return ErrFormat
	}
	return nil
}
