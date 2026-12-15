package relpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"testing"
)

func TestOpenReleaseArchive(t *testing.T) {
	elf := []byte{0x7f, 'E', 'L', 'F', 2, 1, 1}
	stem := "portguard-v1.4.3-aarch64-unknown-linux-musl"
	body := gzipTar(t, []entry{
		{name: stem + "/", dir: true},
		{name: stem + "/README.md", body: []byte("readme")},
		{name: stem + "/pgctl", body: []byte("pgctl")},
		{name: stem + "/portguard", body: elf},
	})
	got, err := Open(stem+".tar.gz", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "1.4.3" || got.Arch != "arm64" || got.Filename != stem || !bytes.Equal(got.ELF, elf) {
		t.Fatalf("%+v", got)
	}

	amd := "portguard-v1.4.3-x86_64-unknown-linux-musl"
	body = gzipTar(t, []entry{{name: amd + "/portguard", body: elf}})
	got, err = Open(amd+".tgz", bytes.NewReader(body))
	if err != nil || got.Arch != "amd64" || got.Version != "1.4.3" {
		t.Fatalf("%v %+v", err, got)
	}

	got, err = Open("saved.tar.gz", bytes.NewReader(body))
	if err != nil || got.Arch != "amd64" || got.Filename != amd {
		t.Fatalf("inner name: %v %+v", err, got)
	}
}

func TestOpenRejectsBadArchives(t *testing.T) {
	elf := []byte{0x7f, 'E', 'L', 'F', 1}
	stem := "portguard-v1.4.3-aarch64-unknown-linux-musl"
	cases := []struct {
		name  string
		files []entry
		want  error
	}{
		{"plain", nil, ErrFormat},
		{stem + ".tar.gz", []entry{{name: stem + "/pgctl", body: elf}}, ErrMissing},
		{stem + ".tar.gz", []entry{{name: stem + "/portguard", body: []byte("nope")}}, ErrELF},
		{stem + ".tar.gz", []entry{{name: "../" + stem + "/portguard", body: elf}}, ErrFormat},
		{stem + ".tar.gz", []entry{{name: stem + "/portguard", body: elf, link: "pgctl"}}, ErrFormat},
		{"notes.tar.gz", []entry{{name: "readme", body: []byte("x")}}, ErrName},
		{stem + ".tar.gz", []entry{{name: "portguard-v9.9.9-aarch64-unknown-linux-musl/portguard", body: elf}}, ErrMismatch},
	}
	for _, tc := range cases {
		var raw []byte
		if tc.files != nil {
			raw = gzipTar(t, tc.files)
		} else {
			raw = []byte("not gzip")
		}
		_, err := Open(tc.name, bytes.NewReader(raw))
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: got %v want %v", tc.name, err, tc.want)
		}
	}
}

func TestOpenRejectsHugeMember(t *testing.T) {
	stem := "portguard-v1.0.0-x86_64-unknown-linux-musl"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	err := tw.WriteHeader(&tar.Header{Name: stem + "/portguard", Mode: 0o755, Size: MaxELF + 1})
	if err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	_, err = Open(stem+".tar.gz", &buf)
	if !errors.Is(err, ErrLarge) {
		t.Fatalf("got %v", err)
	}
}

type entry struct {
	name string
	body []byte
	dir  bool
	link string
}

func gzipTar(t *testing.T, files []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		hdr := &tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.body))}
		if f.dir {
			hdr.Typeflag = tar.TypeDir
			hdr.Mode = 0o755
			hdr.Size = 0
		}
		if f.link != "" {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = f.link
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if !f.dir && f.link == "" {
			if _, err := tw.Write(f.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
