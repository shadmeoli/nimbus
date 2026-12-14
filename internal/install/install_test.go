package install_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shadmeoli/appimage-installer/internal/appimage"
	"github.com/shadmeoli/appimage-installer/internal/install"
	"github.com/shadmeoli/appimage-installer/internal/testutil"
)

func newInstaller(t *testing.T) *install.Installer {
	root := t.TempDir()
	return &install.Installer{P: install.Paths{
		Apps:     filepath.Join(root, "Applications"),
		Desktop:  filepath.Join(root, "share", "applications"),
		State:    filepath.Join(root, "share", "appimage-installer"),
		IconsDir: filepath.Join(root, "share", "appimage-installer", "icons"),
	}}
}

const desktopFile = `[Desktop Entry]
Type=Application
Name=My App
Exec=myapp --flag %U
TryExec=myapp
Icon=myapp
DBusActivatable=true
Actions=new;
X-AppImage-Version=1.0.0

[Desktop Action new]
Name=New Window
Exec=myapp --new-window
`

func TestInstallAndUninstall(t *testing.T) {
	src := testutil.BuildAppImage(t, testutil.Fixture{
		FileName:    "MyApp-1.0.0-x86_64.AppImage",
		DesktopName: "my-app.desktop",
		Desktop:     desktopFile,
		Files:       map[string]string{"myapp.png": testutil.PNG},
	})
	info, err := appimage.Open(src)
	if err != nil {
		t.Fatal(err)
	}

	in := newInstaller(t)
	var steps []string
	rec, err := in.Install(info, func(s string, f float64) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}

	wantApp := filepath.Join(in.P.Apps, "My App.AppImage")
	if rec.AppImage != wantApp {
		t.Errorf("AppImage = %q, want %q", rec.AppImage, wantApp)
	}
	st, err := os.Stat(wantApp)
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("installed file: %v %v", st, err)
	}
	if _, err := os.Stat(rec.Icon); err != nil || !strings.HasSuffix(rec.Icon, "my-app.png") {
		t.Errorf("icon %q: %v", rec.Icon, err)
	}

	d, _ := os.ReadFile(rec.DesktopFile)
	got := string(d)
	for _, want := range []string{
		`Exec="` + wantApp + `" --flag %U`,
		`Exec="` + wantApp + `" --new-window`,
		"TryExec=" + wantApp,
		"Icon=" + rec.Icon,
		"X-AppImage-Installer-ID=my-app",
		"[Desktop Action new]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("desktop file missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "DBusActivatable") {
		t.Errorf("DBusActivatable should be removed:\n%s", got)
	}
	if len(steps) == 0 || steps[len(steps)-1] != "Done" {
		t.Errorf("progress steps: %v", steps)
	}

	// Installed → Find works; reinstalling from the installed copy is a no-op copy.
	if r, _ := in.Find("my-app"); r == nil || r.Version != "1.0.0" {
		t.Errorf("Find = %+v", r)
	}
	info2, err := appimage.Open(wantApp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.Install(info2, nil); err != nil {
		t.Fatalf("reinstall in place: %v", err)
	}

	// Uninstall removes everything.
	if _, err := in.Uninstall("my-app"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{rec.AppImage, rec.DesktopFile, rec.Icon} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists", p)
		}
	}
	if list, _ := in.List(); len(list) != 0 {
		t.Errorf("List = %v", list)
	}
	// Source file is untouched.
	if _, err := os.Stat(src); err != nil {
		t.Errorf("source removed: %v", err)
	}
}

func TestInstallWithoutDesktopFile(t *testing.T) {
	src := testutil.BuildAppImage(t, testutil.Fixture{FileName: "Tool-2.0-x86_64.AppImage"})
	info, err := appimage.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	in := newInstaller(t)
	rec, err := in.Install(info, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := os.ReadFile(rec.DesktopFile)
	if !strings.Contains(string(d), "Name=Tool") || !strings.Contains(string(d), "Exec="+rec.AppImage+" %U") {
		t.Errorf("generated desktop file:\n%s", d)
	}
}
