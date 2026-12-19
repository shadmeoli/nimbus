package install_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/archive"
	"github.com/shadmeoli/nimbus/internal/install"
	"github.com/shadmeoli/nimbus/internal/testutil"
)

func newInstaller(t *testing.T) *install.Installer {
	root := t.TempDir()
	return &install.Installer{P: install.Paths{
		Apps:     filepath.Join(root, "Applications"),
		Desktop:  filepath.Join(root, "share", "applications"),
		State:    filepath.Join(root, "share", "nimbus"),
		IconsDir: filepath.Join(root, "share", "nimbus", "icons"),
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
		"X-Nimbus-ID=my-app",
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

// buildTarGz writes a .tar.gz holding files (path -> contents; executable
// when the path ends in "*").
func buildTarGz(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	tw := tar.NewWriter(z)
	for p, body := range files {
		mode := int64(0o644)
		if strings.HasSuffix(p, "*") {
			p, mode = strings.TrimSuffix(p, "*"), 0o755
		}
		tw.WriteHeader(&tar.Header{Name: p, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	z.Close()
	out := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

func elfHeader() string {
	h := make([]byte, 64)
	copy(h, "\x7fELF\x02\x01\x01")
	h[0x10], h[0x12] = 3, 0x3E
	return string(h)
}

func TestInstallArchive(t *testing.T) {
	in := newInstaller(t)
	// A folder of the same name that Nimbus didn't create must survive.
	foreign := filepath.Join(in.P.Apps, "Discord")
	os.MkdirAll(foreign, 0o755)
	os.WriteFile(filepath.Join(foreign, "keep.txt"), []byte("mine"), 0o644)

	src := buildTarGz(t, "discord-0.0.76.tar.gz", map[string]string{
		"Discord/Discord*":        elfHeader(),
		"Discord/chrome-sandbox*": elfHeader(),
		"Discord/discord.png":     testutil.PNG,
		"Discord/resources/a.txt": "data",
	})
	info, err := archive.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Discord" || info.Version != "0.0.76" || info.Program != "Discord" {
		t.Fatalf("info: %+v", info)
	}
	var steps []string
	rec, err := in.Install(info, func(s string, f float64) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(in.P.Apps, "Discord 2")
	if rec.Dir != wantDir || rec.AppImage != filepath.Join(wantDir, "Discord") || rec.Kind != appimage.KindArchive {
		t.Errorf("record: %+v", rec)
	}
	if b, _ := os.ReadFile(filepath.Join(foreign, "keep.txt")); string(b) != "mine" {
		t.Error("an existing folder was overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(wantDir, "resources/a.txt")); string(b) != "data" {
		t.Error("archive contents not extracted")
	}
	d, _ := os.ReadFile(rec.DesktopFile)
	if !strings.Contains(string(d), `Exec="`+rec.AppImage+`" %U`) || !strings.Contains(string(d), "Name=Discord") {
		t.Errorf("desktop file:\n%s", d)
	}
	if !strings.HasPrefix(steps[0], "Extracting") {
		t.Errorf("steps: %v", steps)
	}

	// Reinstalling a newer version reuses the folder and drops old files.
	src2 := buildTarGz(t, "discord-0.0.77.tar.gz", map[string]string{"Discord/Discord*": elfHeader()})
	info2, err := archive.Open(src2)
	if err != nil {
		t.Fatal(err)
	}
	rec2, err := in.Install(info2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec2.Dir != wantDir || rec2.Version != "0.0.77" {
		t.Errorf("reinstall record: %+v", rec2)
	}
	if _, err := os.Stat(filepath.Join(wantDir, "resources")); !os.IsNotExist(err) {
		t.Error("files from the old version were left behind")
	}
	if entries, _ := os.ReadDir(in.P.Apps); len(entries) != 2 {
		t.Errorf("leftover folders in Applications: %v", entries)
	}

	// Uninstall removes the folder, and only that.
	if _, err := in.Uninstall(rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wantDir); !os.IsNotExist(err) {
		t.Error("app folder still exists")
	}
	if _, err := os.Stat(filepath.Join(foreign, "keep.txt")); err != nil {
		t.Error("uninstall touched another folder")
	}
}

func TestArchiveReplacesAppImage(t *testing.T) {
	in := newInstaller(t)
	ai := testutil.BuildAppImage(t, testutil.Fixture{FileName: "Tool-1.0-x86_64.AppImage"})
	info, err := appimage.Open(ai)
	if err != nil {
		t.Fatal(err)
	}
	old, err := in.Install(info, nil)
	if err != nil {
		t.Fatal(err)
	}
	src := buildTarGz(t, "Tool-2.0.tar.gz", map[string]string{"Tool/tool*": elfHeader()})
	ainfo, err := archive.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if ainfo.ID != info.ID {
		t.Fatalf("ids differ: %s %s", ainfo.ID, info.ID)
	}
	if _, err := in.Install(ainfo, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old.AppImage); !os.IsNotExist(err) {
		t.Error("the old AppImage was left behind")
	}
}
