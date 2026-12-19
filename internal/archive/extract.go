package archive

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/shadmeoli/nimbus/internal/appimage"
)

// Extract unpacks info's archive into dir, an empty folder, dropping the
// top-level folder (info.Root). Writes go through os.Root, so no entry can
// land outside dir, even through a symlink. Symlinks that point outside dir,
// device files and setuid bits are left out. progress receives 0..1.
func Extract(info *appimage.Info, dir string, progress func(float64)) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	var links []*header // hard links, made once their targets exist
	err = walk(info.Path, info.Format, progress, func(h *header, r io.Reader) error {
		rel, ok := stripRoot(h.Name, info.Root)
		if !ok {
			return nil
		}
		if info.Root != "" && h.Type == typeHardlink {
			if h.Link, ok = stripRoot(h.Link, info.Root); !ok {
				return nil
			}
		}
		h.Name = rel
		switch h.Type {
		case typeDir:
			return root.MkdirAll(rel, 0o755)
		case typeFile:
			return writeFile(root, rel, filePerm(h), r)
		case typeSymlink:
			if !insideLink(rel, h.Link) {
				return nil
			}
			if err := prepare(root, rel); err != nil {
				return err
			}
			return root.Symlink(h.Link, rel)
		case typeHardlink:
			links = append(links, h)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, h := range links {
		if err := prepare(root, h.Name); err != nil {
			return err
		}
		if err := root.Link(h.Link, h.Name); err != nil {
			return fmt.Errorf("extracting %s: %w", h.Name, err)
		}
	}
	// Zip files made on Windows carry no exec bit; the app's program needs one.
	if info.Program != "" {
		if st, err := root.Stat(info.Program); err == nil && st.Mode().Perm()&0o100 == 0 {
			return root.Chmod(info.Program, st.Mode().Perm()|0o755)
		}
	}
	return nil
}

func filePerm(h *header) fs.FileMode {
	if !h.PermKnown {
		return 0o644
	}
	return h.Perm&0o755 | 0o644 // owner can always read and write; no setuid
}

// prepare makes rel's parent folder and removes whatever is at rel, so a
// later archive entry replaces an earlier one with the same name.
func prepare(root *os.Root, rel string) error {
	if d := path.Dir(rel); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := root.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if st, serr := root.Lstat(rel); serr == nil && st.IsDir() {
			return fmt.Errorf("extracting %s: a folder is in the way", rel)
		}
		return err
	}
	return nil
}

func writeFile(root *os.Root, rel string, perm fs.FileMode, r io.Reader) error {
	if err := prepare(root, rel); err != nil {
		return err
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("extracting %s: %w", rel, err)
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return fmt.Errorf("extracting %s: %w", rel, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Chmod(rel, perm) // not narrowed by the umask
}
