package appimage_test

import (
	"os"
	"testing"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/testutil"
)

func TestOpen(t *testing.T) {
	p := testutil.BuildAppImage(t, testutil.Fixture{
		DesktopName: "org.example.Nimbus.desktop",
		Desktop:     "[Desktop Entry]\nType=Application\nName=Nimbus\nComment=Cloud notes\nExec=nimbus %U\nIcon=nimbus\nX-AppImage-Version=2.4.1\n",
		Files: map[string]string{
			"usr/share/icons/hicolor/64x64/apps/nimbus.png":    testutil.PNG,
			"usr/share/icons/hicolor/scalable/apps/nimbus.svg": testutil.SVG,
		},
		Symlinks: map[string]string{".DirIcon": "usr/share/icons/hicolor/64x64/apps/nimbus.png"},
	})

	info, err := appimage.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	check("Name", info.Name, "Nimbus")
	check("Version", info.Version, "2.4.1")
	check("Comment", info.Comment, "Cloud notes")
	check("ID", info.ID, "org.example.Nimbus")
	check("IconExt", info.IconExt, ".svg") // scalable is preferred
	check("Arch", info.Arch, "x86_64")
	if info.Type != 2 {
		t.Errorf("Type = %d", info.Type)
	}
}

func TestOpenFallbacks(t *testing.T) {
	// No .desktop file: name/version come from the file name, icon from .DirIcon symlink.
	p := testutil.BuildAppImage(t, testutil.Fixture{
		FileName: "Cool_Tool-1.9.0-x86_64.AppImage",
		Files:    map[string]string{"icon.png": testutil.PNG},
		Symlinks: map[string]string{".DirIcon": "icon.png"},
	})
	info, err := appimage.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Cool Tool" || info.Version != "1.9.0" || info.IconExt != ".png" || info.ID != "Cool-Tool" {
		t.Errorf("got name=%q version=%q icon=%q id=%q", info.Name, info.Version, info.IconExt, info.ID)
	}
}

func TestNotAppImage(t *testing.T) {
	p := t.TempDir() + "/x.AppImage"
	os.WriteFile(p, []byte("#!/bin/sh\necho hi\n"), 0o755)
	if _, err := appimage.Open(p); err != appimage.ErrNotAppImage {
		t.Fatalf("err = %v", err)
	}
}

func TestForeignArchIsBlocked(t *testing.T) {
	p := testutil.BuildAppImage(t, testutil.Fixture{FileName: "Arm-1.0-aarch64.AppImage"})
	// Mark the runtime as an aarch64 ELF (e_machine = 0xB7), as an ARM AppImage would be.
	b, _ := os.ReadFile(p)
	b[0x12], b[0x13] = 0xB7, 0x00
	os.WriteFile(p, b, 0o755)

	info, err := appimage.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Arch != "aarch64" {
		t.Fatalf("Arch = %q", info.Arch)
	}
	if blocking, _ := appimage.CheckArch(info.Arch, "x86_64"); blocking == "" {
		t.Error("aarch64 AppImage should be blocked on x86_64")
	}
}
