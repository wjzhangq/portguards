package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/wjzhangq/portguards/internal/relpkg"
)

// normalizePackage turns an upload into the ELF the client will run.
// A release tar.gz supplies its own version and arch. A raw ELF still
// needs those fields from the form.
func normalizePackage(up *packageUpload) error {
	gz, err := hasGzipMagic(up.tmp)
	if err != nil {
		return err
	}
	if gz {
		return fillFromArchive(up)
	}
	if err := validateUpgradeELF(up.tmp); err != nil {
		return badRequest("请上传 portguard-v版本-架构.tar.gz")
	}
	return checkPackageMeta(*up)
}

func hasGzipMagic(name string) (bool, error) {
	f, err := os.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var magic [2]byte
	n, err := f.Read(magic[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return n == 2 && magic[0] == 0x1f && magic[1] == 0x8b, nil
}

func fillFromArchive(up *packageUpload) error {
	bin, err := openArchive(up.tmp, up.filename)
	if err != nil {
		return err
	}
	if err := sameMeta(up, bin); err != nil {
		return err
	}
	if err := os.WriteFile(up.tmp, bin.ELF, 0o640); err != nil {
		return fmt.Errorf("write extracted package: %w", err)
	}
	sum := sha256.Sum256(bin.ELF)
	up.sha = hex.EncodeToString(sum[:])
	up.size = int64(len(bin.ELF))
	up.version = bin.Version
	up.arch = bin.Arch
	up.filename = bin.Filename
	return nil
}

func openArchive(tmp, name string) (relpkg.Binary, error) {
	f, err := os.Open(tmp)
	if err != nil {
		return relpkg.Binary{}, err
	}
	defer f.Close()
	bin, err := relpkg.Open(name, f)
	if err != nil {
		return relpkg.Binary{}, archiveErr(err)
	}
	return bin, nil
}

func sameMeta(up *packageUpload, bin relpkg.Binary) error {
	if up.version != "" && up.version != bin.Version {
		return badRequest("版本号与发布包不一致")
	}
	if up.arch != "" && up.arch != bin.Arch {
		return badRequest("架构与发布包不一致")
	}
	return nil
}

func archiveErr(err error) error {
	switch {
	case errors.Is(err, relpkg.ErrLarge):
		return errf(http.StatusRequestEntityTooLarge, "too_large", "解压后的文件超过 64 MiB")
	case errors.Is(err, relpkg.ErrMissing):
		return badRequest("压缩包里没有 portguard 可执行文件")
	case errors.Is(err, relpkg.ErrELF):
		return badRequest("压缩包里的 portguard 不是可执行文件")
	case errors.Is(err, relpkg.ErrName):
		return badRequest("无法识别版本号，请使用 portguard-v版本-架构.tar.gz")
	case errors.Is(err, relpkg.ErrMismatch):
		return badRequest("压缩包内容与文件名不一致")
	default:
		return badRequest("不是有效的 portguard 发布包")
	}
}
