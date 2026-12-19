package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/testutil"
)

// elf returns the start of an ELF executable for machine (0x3E x86_64, 0xB7 aarch64).
func elf(machine byte) string {
	h := make([]byte, 64)
	copy(h, "\x7fELF\x02\x01\x01")
	h[0x10] = 3 // position-independent executable
	h[0x12] = machine
	return string(h) + "rest of the program"
}

type file struct {
	name, body, link string
	mode             int64
	typ              byte // tar type flag; 0 = regular file
}

func dir(name string) file         { return file{name: name, typ: tar.TypeDir, mode: 0o755} }
func exe(name, body string) file   { return file{name: name, body: body, mode: 0o755} }
func plain(name, body string) file { return file{name: name, body: body, mode: 0o644} }
func symlink(name, link string) file {
	return file{name: name, link: link, typ: tar.TypeSymlink, mode: 0o777}
}

func tarBytes(t *testing.T, files []file) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		h := &tar.Header{Name: f.name, Mode: f.mode, Typeflag: f.typ, Linkname: f.link}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
			h.Size = int64(len(f.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(f.body))
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// build writes the files as an archive named name; the extension picks the format.
func build(t *testing.T, name string, files []file) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	var data []byte
	switch {
	case strings.HasSuffix(name, ".zip"):
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, f := range files {
			h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
			switch f.typ {
			case tar.TypeDir:
				h.Name += "/"
				h.SetMode(os.ModeDir | 0o755)
			case tar.TypeSymlink:
				h.SetMode(os.ModeSymlink | 0o777)
			default:
				h.SetMode(os.FileMode(f.mode))
			}
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if f.typ == tar.TypeSymlink {
				w.Write([]byte(f.link))
			} else {
				w.Write([]byte(f.body))
			}
		}
		zw.Close()
		data = buf.Bytes()
	case strings.HasSuffix(name, ".tar.gz"):
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		z.Write(tarBytes(t, files))
		z.Close()
		data = buf.Bytes()
	case strings.HasSuffix(name, ".tar.xz"):
		var buf bytes.Buffer
		z, _ := xz.NewWriter(&buf)
		z.Write(tarBytes(t, files))
		z.Close()
		data = buf.Bytes()
	case strings.HasSuffix(name, ".tar.zst"):
		var buf bytes.Buffer
		z, _ := zstd.NewWriter(&buf)
		z.Write(tarBytes(t, files))
		z.Close()
		data = buf.Bytes()
	case strings.HasSuffix(name, ".tar.bz2"):
		if _, err := exec.LookPath("bzip2"); err != nil {
			t.Skip("bzip2 not available")
		}
		cmd := exec.Command("bzip2", "-c")
		cmd.Stdin = bytes.NewReader(tarBytes(t, files))
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		data = b
	case strings.HasSuffix(name, ".tar"):
		data = tarBytes(t, files)
	default:
		t.Fatalf("unknown format for %s", name)
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

// telegramLike has a root folder, the app and an updater, and no icon.
var telegramLike = []file{
	dir("Telegram"),
	exe("Telegram/Telegram", elf(0x3E)),
	exe("Telegram/Updater", elf(0x3E)),
}

func TestFormats(t *testing.T) {
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tar.bz2", ".tar.zst", ".tar", ".zip"} {
		t.Run(ext, func(t *testing.T) {
			p := build(t, "tsetup.5.9.0"+ext, telegramLike)
			if got, want := Detect(p), strings.TrimPrefix(ext, "."); got != want {
				t.Errorf("Detect = %q, want %q", got, want)
			}
			info, err := Open(p)
			if err != nil {
				t.Fatal(err)
			}
			if info.Kind != appimage.KindArchive || info.Name != "Telegram" || info.Version != "5.9.0" ||
				info.Root != "Telegram" || info.Program != "Telegram" || info.Arch != "x86_64" || info.Ambiguous {
				t.Errorf("info = %+v", info)
			}

			dest := t.TempDir()
			if err := Extract(info, dest, nil); err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(filepath.Join(dest, "Telegram"))
			if err != nil || st.Mode().Perm()&0o111 == 0 {
				t.Errorf("extracted program: %v %v", st, err)
			}
		})
	}
}

func TestNotArchives(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	os.WriteFile(notes, []byte("hello"), 0o644)
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	z.Write([]byte("just one compressed text file"))
	z.Close()
	single := filepath.Join(dir, "notes.txt.gz")
	os.WriteFile(single, gz.Bytes(), 0o644)
	for _, p := range []string{notes, single} {
		if f := Detect(p); f != "" {
			t.Errorf("Detect(%s) = %q", filepath.Base(p), f)
		}
		if _, err := Open(p); err != ErrNotArchive {
			t.Errorf("Open(%s) err = %v", filepath.Base(p), err)
		}
	}
}

func TestNoProgram(t *testing.T) {
	p := build(t, "lib-1.0.tar.gz", []file{dir("lib-1.0"), plain("lib-1.0/README", "hi"), plain("lib-1.0/main.c", "int main(){}")})
	if _, err := Open(p); err != ErrNoProgram {
		t.Errorf("err = %v, want ErrNoProgram", err)
	}
}

func TestPicksTheAppOverHelpers(t *testing.T) {
	p := build(t, "firefox-133.0.tar.bz2", []file{
		dir("firefox"),
		exe("firefox/firefox", elf(0x3E)),
		exe("firefox/firefox-bin", elf(0x3E)),
		exe("firefox/updater", elf(0x3E)),
		exe("firefox/crashreporter", elf(0x3E)),
		exe("firefox/plugin-container", elf(0x3E)),
		exe("firefox/libxul.so", elf(0x3E)),
		plain("firefox/browser/chrome/icons/default/default16.png", png(16)),
		plain("firefox/browser/chrome/icons/default/default128.png", png(128)),
		plain("firefox/browser/chrome/icons/default/default48.png", png(48)),
	})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Firefox" || info.Program != "firefox" || info.Ambiguous {
		t.Errorf("name %q program %q ambiguous %v; programs %v", info.Name, info.Program, info.Ambiguous, info.Programs)
	}
	for _, p := range info.Programs {
		if p.Path == "updater" || p.Path == "crashreporter" || p.Path == "libxul.so" || p.Path == "plugin-container" {
			t.Errorf("helper %s offered as a program", p.Path)
		}
	}
	if w, _ := pngSize(info.Icon); w != 128 {
		t.Errorf("icon width %d, want the 128px one", w)
	}
}

func TestScriptLauncherAndArch(t *testing.T) {
	p := build(t, "ideaIC-2024.3.tar.gz", []file{
		dir("idea-IC-243.1"),
		exe("idea-IC-243.1/bin/idea.sh", "#!/bin/sh\nexec java\n"),
		exe("idea-IC-243.1/bin/format.sh", "#!/bin/sh\n"),
		exe("idea-IC-243.1/bin/fsnotifier", elf(0xB7)),
		exe("idea-IC-243.1/jbr/bin/java", elf(0xB7)),
		plain("idea-IC-243.1/bin/idea.svg", testutil.SVG),
	})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Program != "bin/idea.sh" || info.Ambiguous {
		t.Errorf("program %q ambiguous %v; programs %v", info.Program, info.Ambiguous, info.Programs)
	}
	if info.Arch != "aarch64" {
		t.Errorf("arch %q, want aarch64 (from the bundled binaries)", info.Arch)
	}
	if info.IconExt != ".svg" {
		t.Errorf("icon %q", info.IconExt)
	}
}

func TestDesktopFileNamesTheProgram(t *testing.T) {
	p := build(t, "zed-linux-x86_64.tar.gz", []file{
		dir("zed.app"),
		exe("zed.app/bin/zed", elf(0x3E)),
		exe("zed.app/libexec/zed-editor", elf(0x3E)),
		plain("zed.app/share/applications/dev.zed.Zed.desktop", "[Desktop Entry]\nType=Application\nName=Zed\nComment=A code editor\nExec=zed %U\nIcon=zed\n"),
		plain("zed.app/share/icons/hicolor/512x512/apps/zed.png", png(512)),
		plain("zed.app/share/icons/hicolor/64x64/apps/zed.png", png(64)),
	})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Zed" || info.ID != "dev.zed.Zed" || info.Program != "bin/zed" || info.Comment != "A code editor" || info.Ambiguous {
		t.Errorf("info = %+v", info)
	}
	if w, _ := pngSize(info.Icon); w != 512 {
		t.Errorf("icon width %d, want 512", w)
	}
}

func TestAmbiguous(t *testing.T) {
	p := build(t, "bundle.zip", []file{
		exe("start-server", elf(0x3E)),
		exe("run-client", elf(0x3E)),
	})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Ambiguous || len(info.Programs) != 2 {
		t.Fatalf("ambiguous %v programs %v", info.Ambiguous, info.Programs)
	}
	if !SetProgram(info, "start-server") || info.Program != "start-server" {
		t.Errorf("SetProgram: %q", info.Program)
	}
	if SetProgram(info, "../../bin/sh") {
		t.Error("SetProgram accepted a path that isn't a candidate")
	}
}

func TestZipWithoutPermissions(t *testing.T) {
	// A zip made on Windows records no exec bits; ELF files still count.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Tool/tool")
	w.Write([]byte(elf(0x3E)))
	zw.Close()
	p := filepath.Join(t.TempDir(), "Tool.zip")
	os.WriteFile(p, buf.Bytes(), 0o644)

	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Program != "tool" {
		t.Fatalf("program %q", info.Program)
	}
	dest := t.TempDir()
	if err := Extract(info, dest, nil); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(dest, "tool")); st == nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("program not made executable: %v", st)
	}
}

func TestRefusesPathTraversal(t *testing.T) {
	for _, name := range []string{"../evil", "app/../../evil", "/etc/evil"} {
		for _, ext := range []string{".tar.gz", ".zip"} {
			p := build(t, "bad"+ext, []file{exe("app", elf(0x3E)), plain(name, "x")})
			if _, err := Open(p); err != ErrUnsafe {
				t.Errorf("%s in %s: err = %v, want ErrUnsafe", name, ext, err)
			}
		}
	}
}

func TestSymlinksStayInside(t *testing.T) {
	outside := t.TempDir()
	p := build(t, "App-1.0.tar.gz", []file{
		dir("App"),
		exe("App/app", elf(0x3E)),
		symlink("App/escape", outside),           // absolute: left out
		symlink("App/up", "../../.."),            // climbs out: left out
		symlink("App/bin/app", "../app"),         // inside: kept
		exe("App/escape/planted", "#!/bin/sh\n"), // would write through the left-out link
	})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Extract(info, dest, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "up")); !os.IsNotExist(err) {
		t.Errorf("escaping symlink was created: %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(dest, "escape")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("escape should be a plain folder: %v %v", fi, err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote outside the destination: %v", entries)
	}
	if target, err := os.Readlink(filepath.Join(dest, "bin/app")); err != nil || target != "../app" {
		t.Errorf("inside symlink: %q %v", target, err)
	}
}

func TestStripsSetuid(t *testing.T) {
	p := build(t, "App.tar.gz", []file{dir("App"), {name: "App/app", body: elf(0x3E), mode: 0o4777}})
	info, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Extract(info, dest, nil); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(dest, "app"))
	if st.Mode()&os.ModeSetuid != 0 || st.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v", st.Mode())
	}
}

func TestFileBase(t *testing.T) {
	for in, want := range map[string]string{
		"a-1.0.tar.gz": "a-1.0", "a.TGZ": "a", "a.tar.xz": "a", "a.zip": "a", "a.tar.zst": "a", "a.tar": "a",
	} {
		if got := FileBase(in); got != want {
			t.Errorf("FileBase(%q) = %q, want %q", in, got, want)
		}
		if !HasArchiveExt(in) {
			t.Errorf("HasArchiveExt(%q) = false", in)
		}
	}
	if HasArchiveExt("App.AppImage") {
		t.Error("HasArchiveExt(App.AppImage)")
	}
}

// png returns a PNG header claiming a size×size image; enough for sniffing.
func png(size int) string {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x00\x00\x00\x00\x00")
	b[16], b[17], b[18], b[19] = byte(size>>24), byte(size>>16), byte(size>>8), byte(size)
	copy(b[20:], b[16:20])
	return string(b) + strings.Repeat("\x00", 16)
}
