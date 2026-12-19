package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/archive"
)

var errUnsupported = errors.New("this file isn't an AppImage or an app archive (.tar.gz, .tar.xz, .tar.bz2, .tar.zst, .tar or .zip)")

// openFile reads an AppImage or an app archive.
func openFile(p string) (*appimage.Info, error) {
	if archive.Detect(p) != "" {
		return archive.Open(p)
	}
	info, err := appimage.Open(p)
	if errors.Is(err, appimage.ErrNotAppImage) {
		return nil, errUnsupported
	}
	return info, err
}

// plainError reports whether err's text can be shown on its own, without
// "Couldn't read FILE:" in front.
func plainError(err error) bool {
	for _, e := range []error{errUnsupported, appimage.ErrType1, archive.ErrUnsafe, archive.ErrNoProgram, archive.ErrNotArchive} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// programArch reads the architecture of an installed program.
func programArch(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := make([]byte, 64)
	n, _ := f.Read(h)
	if n < 4 || string(h[:4]) != "\x7fELF" {
		return "", fmt.Errorf("not an ELF file")
	}
	return appimage.ELFArch(h[:n]), nil
}
