// Package testutil builds real (type 2 layout) AppImage files for tests,
// using gcc for a tiny ELF runtime and mksquashfs for the payload.
package testutil

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// PNG is a valid 1x1 PNG image.
var PNG = func() string {
	b, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	return string(b)
}()

// SVG is a minimal SVG icon.
const SVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><rect width="8" height="8"/></svg>`

// Fixture describes the AppImage contents.
type Fixture struct {
	FileName    string            // default "Test.AppImage"
	DesktopName string            // e.g. "org.example.App.desktop"; empty for none
	Desktop     string            // .desktop file contents
	Files       map[string]string // path inside the image -> contents
	Symlinks    map[string]string // path -> target
}

var (
	runtimeOnce sync.Once
	runtimeELF  []byte
	runtimeErr  string
)

func buildRuntime() {
	dir, err := os.MkdirTemp("", "aitest-runtime")
	if err != nil {
		runtimeErr = err.Error()
		return
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "main.c")
	os.WriteFile(src, []byte("int main(void){return 0;}\n"), 0o644)
	out := filepath.Join(dir, "runtime")
	if b, err := exec.Command("gcc", "-Os", "-o", out, src).CombinedOutput(); err != nil {
		runtimeErr = "gcc: " + string(b)
		return
	}
	elf, _ := os.ReadFile(out)
	// The section header table must be the last thing in the file.
	end := binary.LittleEndian.Uint64(elf[0x28:]) + uint64(binary.LittleEndian.Uint16(elf[0x3A:]))*uint64(binary.LittleEndian.Uint16(elf[0x3C:]))
	if end != uint64(len(elf)) {
		runtimeErr = "section headers are not at the end of the gcc output"
		return
	}
	copy(elf[8:], "AI\x02") // AppImage type 2 magic
	runtimeELF = elf
}

// BuildAppImage writes an AppImage for f and returns its path.
func BuildAppImage(t *testing.T, f Fixture) string {
	t.Helper()
	for _, tool := range []string{"gcc", "mksquashfs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	runtimeOnce.Do(buildRuntime)
	if runtimeELF == nil {
		t.Skip(runtimeErr)
	}

	tmp := t.TempDir()
	appdir := filepath.Join(tmp, "AppDir")
	write := func(rel, data string, mode os.FileMode) {
		p := filepath.Join(appdir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("AppRun", "#!/bin/sh\necho running\n", 0o755)
	if f.DesktopName != "" {
		write(f.DesktopName, f.Desktop, 0o644)
	}
	for p, d := range f.Files {
		write(p, d, 0o644)
	}
	for p, target := range f.Symlinks {
		if err := os.Symlink(target, filepath.Join(appdir, p)); err != nil {
			t.Fatal(err)
		}
	}

	img := filepath.Join(tmp, "payload.sqfs")
	if b, err := exec.Command("mksquashfs", appdir, img, "-root-owned", "-noappend", "-quiet", "-no-progress").CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs: %v\n%s", err, b)
	}
	payload, _ := os.ReadFile(img)

	name := f.FileName
	if name == "" {
		name = "Test.AppImage"
	}
	out := filepath.Join(tmp, name)
	if err := os.WriteFile(out, append(append([]byte{}, runtimeELF...), payload...), 0o755); err != nil {
		t.Fatal(err)
	}
	return out
}
