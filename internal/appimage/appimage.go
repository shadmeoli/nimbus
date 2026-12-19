// Package appimage reads metadata from AppImage files without executing them.
//
// A type 2 AppImage is a small ELF "runtime" followed by a squashfs image.
// The squashfs starts right after the ELF section header table, so its offset
// can be computed from the ELF header alone.
package appimage

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/CalebQ42/squashfs"

	"github.com/shadmeoli/nimbus/internal/desktop"
)

var (
	ErrNotAppImage = errors.New("this file is not an AppImage")
	ErrType1       = errors.New("this is an old-style (type 1) AppImage, which isn't supported")
)

// Kinds of installable file.
const (
	KindAppImage = "AppImage"
	KindArchive  = "archive" // a .tar.gz, .tar.xz, .zip… holding an app's folder
)

// Program is an executable inside an app archive that could start the app.
type Program struct {
	Path string // relative to the app's folder
	Arch string
}

// Info describes an AppImage or an app archive.
type Info struct {
	Kind   string // KindAppImage or KindArchive
	Path   string // absolute path of the file
	Size   int64
	Type   int
	Arch   string
	Offset int64 // squashfs offset
	// StaticRuntime is true for the newer static runtime, which needs only the
	// fusermount tool; older runtimes also need the libfuse2 library.
	StaticRuntime bool
	ID            string
	Name          string
	Comment       string
	Version       string

	DesktopName string        // file name of the embedded .desktop file ("" if none)
	Desktop     *desktop.File // parsed embedded .desktop file (nil if none)
	Icon        []byte        // PNG or SVG data (nil if none)
	IconExt     string        // ".png" or ".svg"

	// App archives only.
	Format    string    // "tar.gz", "tar.xz", "tar.bz2", "tar.zst", "tar" or "zip"
	Root      string    // top-level folder every entry sits in ("" if none)
	Program   string    // the program that starts the app, relative to Root
	Programs  []Program // every plausible program, best guess first
	Ambiguous bool      // no clear winner among Programs: ask the user
}

// Open reads the AppImage at p.
func Open(p string) (*Info, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, ErrNotAppImage
	}

	hdr := make([]byte, 64)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return nil, ErrNotAppImage
	}
	if !bytes.Equal(hdr[:4], []byte("\x7fELF")) {
		return nil, ErrNotAppImage
	}
	typ := 0
	if hdr[8] == 'A' && hdr[9] == 'I' {
		typ = int(hdr[10])
	}
	if typ == 1 {
		return nil, ErrType1
	}

	off, arch, err := elfEnd(hdr)
	if err != nil {
		return nil, err
	}
	magic := make([]byte, 4)
	if _, err := f.ReadAt(magic, off); err != nil || string(magic) != "hsqs" {
		return nil, ErrNotAppImage
	}
	if typ == 0 {
		typ = 2 // ELF + squashfs without the magic bytes: treat as type 2
	}

	r, err := squashfs.NewReaderAtOffset(f, off)
	if err != nil {
		return nil, fmt.Errorf("reading AppImage contents: %w", err)
	}
	sq := &image{fs: r.FS}

	info := &Info{Kind: KindAppImage, Path: abs, Size: st.Size(), Type: typ, Arch: arch, Offset: off}
	info.StaticRuntime = isStatic(f)
	info.readDesktop(sq)
	info.readIcon(sq)
	info.fillDefaults()
	return info, nil
}

// elfEnd returns the end of the ELF section header table and the architecture.
func elfEnd(h []byte) (int64, string, error) {
	var bo binary.ByteOrder
	switch h[5] {
	case 1:
		bo = binary.LittleEndian
	case 2:
		bo = binary.BigEndian
	default:
		return 0, "", ErrNotAppImage
	}
	var shoff uint64
	var shentsize, shnum uint16
	switch h[4] {
	case 1: // 32-bit
		shoff = uint64(bo.Uint32(h[0x20:]))
		shentsize = bo.Uint16(h[0x2E:])
		shnum = bo.Uint16(h[0x30:])
	case 2: // 64-bit
		shoff = bo.Uint64(h[0x28:])
		shentsize = bo.Uint16(h[0x3A:])
		shnum = bo.Uint16(h[0x3C:])
	default:
		return 0, "", ErrNotAppImage
	}
	return int64(shoff) + int64(shentsize)*int64(shnum), ELFArch(h), nil
}

// ELFArch names the architecture in an ELF header (at least 20 bytes), or
// returns "unknown".
func ELFArch(h []byte) string {
	if len(h) < 0x14 || !bytes.HasPrefix(h, []byte("\x7fELF")) {
		return "unknown"
	}
	var bo binary.ByteOrder = binary.LittleEndian
	if h[5] == 2 {
		bo = binary.BigEndian
	}
	if a := map[uint16]string{3: "i386", 0x28: "armhf", 0x3E: "x86_64", 0xB7: "aarch64"}[bo.Uint16(h[0x12:])]; a != "" {
		return a
	}
	return "unknown"
}

// isStatic reports whether the runtime ELF has no dynamic loader.
func isStatic(r io.ReaderAt) bool {
	e, err := elf.NewFile(r)
	if err != nil {
		return false
	}
	for _, p := range e.Progs {
		if p.Type == elf.PT_INTERP {
			return false
		}
	}
	return true
}

// image wraps the squashfs filesystem and resolves symlinks inside it.
type image struct{ fs squashfs.FS }

func (im *image) resolve(name string) (string, bool) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	for range 16 {
		fi, err := im.fs.Stat(name)
		if err != nil {
			return "", false
		}
		sfi, ok := fi.(squashfs.FileInfo)
		if !ok || !sfi.IsSymlink() {
			return name, true
		}
		target := sfi.SymlinkPath()
		if path.IsAbs(target) {
			name = strings.TrimPrefix(path.Clean(target), "/")
		} else {
			name = strings.TrimPrefix(path.Clean("/"+path.Join(path.Dir(name), target)), "/")
		}
	}
	return "", false
}

func (im *image) read(name string, limit int64) ([]byte, bool) {
	p, ok := im.resolve(name)
	if !ok {
		return nil, false
	}
	fi, err := im.fs.Stat(p)
	if err != nil || fi.IsDir() || fi.Size() > limit {
		return nil, false
	}
	b, err := im.fs.ReadFile(p)
	return b, err == nil
}

func (info *Info) readDesktop(im *image) {
	entries, err := im.fs.ReadDir(".")
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".desktop") {
			continue
		}
		b, ok := im.read(e.Name(), 1<<20)
		if !ok {
			continue
		}
		d := desktop.Parse(b)
		if d.Get(desktop.MainSection, "Name") == "" {
			continue
		}
		info.DesktopName = e.Name()
		info.Desktop = d
		return
	}
}

func (info *Info) readIcon(im *image) {
	const limit = 8 << 20
	try := func(name string) bool {
		b, ok := im.read(name, limit)
		if !ok {
			return false
		}
		if ext := SniffIcon(b); ext != "" {
			info.Icon, info.IconExt = b, ext
			return true
		}
		return false
	}

	iconName := ""
	if info.Desktop != nil {
		iconName = info.Desktop.Get(desktop.MainSection, "Icon")
	}
	if iconName != "" {
		base := path.Base(iconName)
		for _, c := range []string{base + ".svg", base + ".png", base} {
			if try(c) {
				return
			}
		}
		// Look through the bundled hicolor theme, preferring scalable, then largest.
		for _, c := range themeIcons(im, strings.TrimSuffix(strings.TrimSuffix(base, ".png"), ".svg")) {
			if try(c) {
				return
			}
		}
	}
	try(".DirIcon")
}

var sizeDir = regexp.MustCompile(`^(\d+)x\d+$`)

func themeIcons(im *image, name string) []string {
	const root = "usr/share/icons/hicolor"
	dirs, err := im.fs.ReadDir(root)
	if err != nil {
		return nil
	}
	type cand struct {
		path string
		size int
	}
	var cs []cand
	for _, d := range dirs {
		size := 0
		if d.Name() == "scalable" {
			size = 1 << 20
		} else if m := sizeDir.FindStringSubmatch(d.Name()); m != nil {
			size, _ = strconv.Atoi(m[1])
		} else {
			continue
		}
		for _, ext := range []string{".svg", ".png"} {
			cs = append(cs, cand{path.Join(root, d.Name(), "apps", name+ext), size})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].size > cs[j].size })
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.path
	}
	return out
}

// SniffIcon returns ".png" or ".svg" for icon data, or "".
func SniffIcon(b []byte) string {
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return ".png"
	}
	head := b
	if len(head) > 2048 {
		head = head[:2048]
	}
	if bytes.Contains(head, []byte("<svg")) {
		return ".svg"
	}
	return ""
}

func (info *Info) fillDefaults() {
	if d := info.Desktop; d != nil {
		info.Name = d.Get(desktop.MainSection, "Name")
		info.Comment = d.Get(desktop.MainSection, "Comment")
		info.Version = d.Get(desktop.MainSection, "X-AppImage-Version")
	}
	base := strings.TrimSuffix(filepath.Base(info.Path), filepath.Ext(info.Path))
	if info.Name == "" {
		info.Name = NameFromFile(base)
	}
	if info.Version == "" {
		info.Version = VersionFromFile(base)
	}
	id := strings.TrimSuffix(info.DesktopName, ".desktop")
	if id == "" {
		id = info.Name
	}
	info.ID = Slug(id)
}

var versionRe = regexp.MustCompile(`(?:^|[-_ .])v?(\d+(?:\.\d+)+(?:[-+.][0-9A-Za-z.]+)?)`)

// VersionFromFile guesses a version from names like "Foo-1.2.3-x86_64".
func VersionFromFile(base string) string {
	base = trimArch(base)
	if m := versionRe.FindStringSubmatch(base); m != nil {
		return m[1]
	}
	return ""
}

// NameFromFile guesses an app name from a file name without its extension.
func NameFromFile(base string) string {
	base = trimArch(base)
	if loc := versionRe.FindStringIndex(base); loc != nil && loc[0] > 0 {
		base = base[:loc[0]]
	}
	base = strings.Trim(strings.NewReplacer("_", " ", "-", " ").Replace(base), " ")
	if base == "" {
		return "App"
	}
	return base
}

var archRe = regexp.MustCompile(`(?i)[-_.]?(x86[-_]64|x64|amd64|aarch64|arm64|armhf|i[36]86)$`)

// TrimArch removes an architecture suffix such as "-x86_64".
func TrimArch(s string) string { return trimArch(s) }

func trimArch(s string) string { return archRe.ReplaceAllString(s, "") }

var slugRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Slug turns s into a safe identifier for file names.
func Slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(s, "-"), "-.")
	if s == "" {
		return "app"
	}
	return s
}

// ensure fs.FS is satisfied (compile-time check for the wrapped type).
var _ fs.FS = squashfs.FS{}
