// Package archive reads and extracts apps shipped as archives (.tar.gz,
// .tar.xz, .tar.bz2, .tar.zst, .tar and .zip) without running anything in them.
//
// Such an app is a folder: Nimbus finds the program that starts it, its name
// and its icon, then extracts the folder into ~/Applications.
package archive

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

var (
	ErrNotArchive = errors.New("this file is not an app archive")
	ErrUnsafe     = errors.New("this archive contains files that would be placed outside the app's folder, so it won't be installed")
	ErrNoProgram  = errors.New("no program to start was found in this archive; it may be source code, or not built for Linux")
)

// Detect returns the archive format of the file at p ("tar.gz", "tar.xz",
// "tar.bz2", "tar.zst", "tar" or "zip"), or "" when it is not an archive this
// package reads. Compressed files count only when they hold a tar archive.
func Detect(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.HasPrefix(head, []byte("PK\x05\x06")):
		return "zip"
	case isTar(head):
		return "tar"
	}
	format := compression(head)
	if format == "" {
		return ""
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	r, closeFn, err := decompress(format, f)
	if err != nil {
		return ""
	}
	defer closeFn()
	inner := make([]byte, 512)
	if _, err := io.ReadFull(r, inner); err != nil || !isTar(inner) {
		return ""
	}
	return format
}

func isTar(b []byte) bool {
	return len(b) >= 262 && string(b[257:262]) == "ustar"
}

func compression(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		return "tar.gz"
	case bytes.HasPrefix(head, []byte{0xfd, '7', 'z', 'X', 'Z', 0}):
		return "tar.xz"
	case len(head) >= 4 && string(head[:3]) == "BZh" && head[3] >= '1' && head[3] <= '9':
		return "tar.bz2"
	case bytes.HasPrefix(head, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return "tar.zst"
	}
	return ""
}

func decompress(format string, r io.Reader) (io.Reader, func(), error) {
	br := bufio.NewReaderSize(r, 1<<16)
	switch format {
	case "tar":
		return br, func() {}, nil
	case "tar.gz":
		z, err := gzip.NewReader(br)
		if err != nil {
			return nil, nil, err
		}
		return z, func() { z.Close() }, nil
	case "tar.xz":
		z, err := xz.NewReader(br)
		if err != nil {
			return nil, nil, err
		}
		return z, func() {}, nil
	case "tar.bz2":
		return bzip2.NewReader(br), func() {}, nil
	case "tar.zst":
		z, err := zstd.NewReader(br, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, nil, err
		}
		return z, z.Close, nil
	}
	return nil, nil, fmt.Errorf("unknown archive format %q", format)
}

// Entry types.
const (
	typeFile     = 'f'
	typeDir      = 'd'
	typeSymlink  = 'l'
	typeHardlink = 'h'
)

// header is one archive entry, the same for tar and zip.
type header struct {
	Name      string      // cleaned, relative, slash-separated
	Type      byte        // typeFile, typeDir, typeSymlink or typeHardlink
	Perm      fs.FileMode // permission bits
	PermKnown bool        // false for zip files made on systems without Unix permissions
	Size      int64
	Link      string // symlink target, or the cleaned archive path a hard link points to
}

// cleanName makes an archive path relative and slash-separated. It returns
// ErrUnsafe for absolute paths and paths that climb out with "..".
func cleanName(name string) (string, error) {
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." || name == "./" {
		return "", nil
	}
	if strings.HasPrefix(name, "/") {
		return "", ErrUnsafe
	}
	n := path.Clean(name)
	if n == "." {
		return "", nil
	}
	if n == ".." || strings.HasPrefix(n, "../") {
		return "", ErrUnsafe
	}
	return n, nil
}

// walk calls fn for every entry of the archive at p, in archive order. r
// reads a regular file's contents (and is empty for other entries). progress,
// if not nil, receives the fraction of the archive read so far.
func walk(p, format string, progress func(float64), fn func(h *header, r io.Reader) error) error {
	if format == "zip" {
		return walkZip(p, progress, fn)
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	var in io.Reader = f
	if progress != nil {
		in = &countingReader{r: f, total: st.Size(), report: progress}
	}
	r, closeFn, err := decompress(format, in)
	if err != nil {
		return fmt.Errorf("reading the archive: %w", err)
	}
	defer closeFn()
	tr := tar.NewReader(r)
	for {
		th, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading the archive: %w", err)
		}
		name, err := cleanName(th.Name)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		h := &header{Name: name, Perm: fs.FileMode(th.Mode).Perm(), PermKnown: true, Size: th.Size}
		switch th.Typeflag {
		case tar.TypeReg, tar.TypeGNUSparse:
			h.Type = typeFile
		case tar.TypeDir:
			h.Type = typeDir
		case tar.TypeSymlink:
			h.Type, h.Link = typeSymlink, th.Linkname
		case tar.TypeLink:
			link, err := cleanName(th.Linkname)
			if err != nil {
				return err
			}
			h.Type, h.Link = typeHardlink, link
		default:
			continue // devices, FIFOs and metadata entries are never extracted
		}
		var body io.Reader = tr
		if h.Type != typeFile {
			body = bytes.NewReader(nil)
		}
		if err := fn(h, body); err != nil {
			return err
		}
	}
}

func walkZip(p string, progress func(float64), fn func(h *header, r io.Reader) error) error {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return fmt.Errorf("reading the archive: %w", err)
	}
	defer zr.Close()
	var total, done int64
	for _, f := range zr.File {
		total += int64(f.CompressedSize64)
	}
	for _, f := range zr.File {
		name, err := cleanName(strings.ReplaceAll(f.Name, `\`, "/"))
		if err != nil {
			return err
		}
		done += int64(f.CompressedSize64)
		if name == "" {
			continue
		}
		mode := f.Mode()
		h := &header{
			Name:      name,
			Perm:      mode.Perm(),
			PermKnown: f.CreatorVersion>>8 == 3, // made on Unix
			Size:      int64(f.UncompressedSize64),
		}
		switch {
		case mode.IsDir() || strings.HasSuffix(f.Name, "/"):
			h.Type = typeDir
		case mode&fs.ModeSymlink != 0:
			rc, err := f.Open()
			if err != nil {
				return err
			}
			target, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			h.Type, h.Link = typeSymlink, string(target)
		case mode.IsRegular():
			h.Type = typeFile
		default:
			continue
		}
		var body io.Reader = bytes.NewReader(nil)
		var rc io.ReadCloser
		if h.Type == typeFile {
			if rc, err = f.Open(); err != nil {
				return fmt.Errorf("reading %s: %w", name, err)
			}
			body = rc
		}
		err = fn(h, body)
		if rc != nil {
			rc.Close()
		}
		if err != nil {
			return err
		}
		if progress != nil && total > 0 {
			progress(float64(done) / float64(total))
		}
	}
	return nil
}

type countingReader struct {
	r      io.Reader
	n      int64
	total  int64
	last   float64
	report func(float64)
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	if c.total > 0 {
		f := float64(c.n) / float64(c.total)
		if f-c.last >= 0.01 || f >= 1 {
			c.last = f
			c.report(min(f, 1))
		}
	}
	return n, err
}

// stripRoot turns an archive path into a path inside the app's folder.
// ok is false for the root folder itself.
func stripRoot(name, root string) (string, bool) {
	if root == "" {
		return name, true
	}
	if name == root {
		return "", false
	}
	return strings.TrimPrefix(name, root+"/"), true
}

// insideLink reports whether a symlink at rel pointing to target stays
// inside the app's folder.
func insideLink(rel, target string) bool {
	if target == "" || path.IsAbs(target) {
		return false
	}
	j := path.Join(path.Dir(rel), target)
	return j != ".." && !strings.HasPrefix(j, "../")
}
