// Package install puts an AppImage, or the folder of an app archive, in
// ~/Applications and integrates it with the desktop: a .desktop entry in the
// app menu and an icon.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/archive"
	"github.com/shadmeoli/nimbus/internal/desktop"
)

// Prefix marks files this tool owns.
const Prefix = "nimbus-"

// Paths are the directories the installer writes to.
type Paths struct {
	Apps     string // ~/Applications
	Desktop  string // ~/.local/share/applications
	State    string // ~/.local/share/nimbus
	IconsDir string // ~/.local/share/nimbus/icons
}

// DefaultPaths follows the XDG base directory spec.
func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" || !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	state := filepath.Join(data, "nimbus")
	// Carry over records from before the app was renamed to Nimbus.
	if old := filepath.Join(data, "appimage-installer"); exists(old) && !exists(state) {
		_ = os.Rename(old, state)
	}
	return Paths{
		Apps:     filepath.Join(home, "Applications"),
		Desktop:  filepath.Join(data, "applications"),
		State:    state,
		IconsDir: filepath.Join(state, "icons"),
	}, nil
}

// Record is what was installed for one app.
type Record struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Kind        string    `json:"kind,omitempty"` // "" (AppImage) or appimage.KindArchive
	AppImage    string    `json:"appimage"`       // the file the menu entry runs
	Dir         string    `json:"dir,omitempty"`  // the app's folder, for archives
	DesktopFile string    `json:"desktopFile"`
	Icon        string    `json:"icon,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
}

// Installer installs and removes AppImages.
type Installer struct {
	P Paths
	// RefreshMenu updates the desktop database after changes. Defaults to
	// running update-desktop-database when it is available.
	RefreshMenu func(dir string)
}

// New returns an installer using the default paths.
func New() (*Installer, error) {
	p, err := DefaultPaths()
	if err != nil {
		return nil, err
	}
	return &Installer{P: p, RefreshMenu: refreshDesktopDB}, nil
}

// Progress receives install progress: a short description and 0..1.
type Progress func(step string, fraction float64)

// Install copies info's AppImage (or extracts its archive) into place and
// adds it to the app menu.
func (in *Installer) Install(info *appimage.Info, progress Progress) (*Record, error) {
	if progress == nil {
		progress = func(string, float64) {}
	}
	for _, d := range []string{in.P.Apps, in.P.Desktop, in.P.IconsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	prev, _ := in.Find(info.ID)

	rec := &Record{
		ID:          info.ID,
		Name:        info.Name,
		Version:     info.Version,
		DesktopFile: filepath.Join(in.P.Desktop, Prefix+info.ID+".desktop"),
		InstalledAt: time.Now().UTC(),
	}

	// 1. Copy the AppImage, or extract the archive.
	if info.Kind == appimage.KindArchive {
		dir, err := in.extract(info, prev, progress)
		if err != nil {
			return nil, err
		}
		rec.Kind, rec.Dir = appimage.KindArchive, dir
		rec.AppImage = filepath.Join(dir, filepath.FromSlash(info.Program))
	} else {
		progress("Copying to "+tildePath(in.P.Apps)+"…", 0)
		rec.AppImage = filepath.Join(in.P.Apps, fileName(info))
		if err := copyFile(info.Path, rec.AppImage, func(f float64) { progress("Copying to "+tildePath(in.P.Apps)+"…", f*0.75) }); err != nil {
			return nil, fmt.Errorf("copying the AppImage: %w", err)
		}
	}

	// 2. Icon.
	progress("Installing icon…", 0.8)
	if len(info.Icon) > 0 {
		rec.Icon = filepath.Join(in.P.IconsDir, info.ID+info.IconExt)
		if err := writeAtomic(rec.Icon, info.Icon, 0o644); err != nil {
			return nil, fmt.Errorf("saving the icon: %w", err)
		}
	}

	// 3. Desktop entry.
	progress("Adding to app menu…", 0.9)
	if err := writeAtomic(rec.DesktopFile, desktopEntry(info, rec), 0o644); err != nil {
		return nil, fmt.Errorf("creating the menu entry: %w", err)
	}

	// Remove leftovers from an earlier install of the same app.
	if prev != nil {
		switch {
		case prev.Dir != "":
			if prev.Dir != rec.Dir && isOwned(prev.Dir, in.P.Apps) {
				os.RemoveAll(prev.Dir)
			}
		case prev.AppImage != rec.AppImage && isOwned(prev.AppImage, in.P.Apps):
			os.Remove(prev.AppImage)
		}
		if prev.Icon != "" && prev.Icon != rec.Icon {
			os.Remove(prev.Icon)
		}
	}

	if err := in.saveRecord(rec); err != nil {
		return nil, err
	}
	if in.RefreshMenu != nil {
		in.RefreshMenu(in.P.Desktop)
	}
	progress("Done", 1)
	return rec, nil
}

// Uninstall removes an installed app's files and menu entry.
func (in *Installer) Uninstall(id string) (*Record, error) {
	recs, err := in.load()
	if err != nil {
		return nil, err
	}
	rec, ok := recs[id]
	if !ok {
		return nil, fmt.Errorf("%q is not installed", id)
	}
	var errs []error
	files := []string{rec.DesktopFile, rec.Icon}
	if rec.Dir == "" {
		files = append(files, rec.AppImage)
	}
	for _, p := range files {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if rec.Dir != "" {
		if !isOwned(rec.Dir, in.P.Apps) {
			errs = append(errs, fmt.Errorf("left %s in place: it isn't inside %s", rec.Dir, in.P.Apps))
		} else if err := os.RemoveAll(rec.Dir); err != nil {
			errs = append(errs, err)
		}
	}
	delete(recs, id)
	if err := in.save(recs); err != nil {
		errs = append(errs, err)
	}
	if in.RefreshMenu != nil {
		in.RefreshMenu(in.P.Desktop)
	}
	return &rec, errors.Join(errs...)
}

// Find returns the record for id, or nil when it is not installed.
func (in *Installer) Find(id string) (*Record, error) {
	recs, err := in.load()
	if err != nil {
		return nil, err
	}
	if r, ok := recs[id]; ok {
		return &r, nil
	}
	return nil, nil
}

// List returns all installed apps sorted by name.
func (in *Installer) List() ([]Record, error) {
	recs, err := in.load()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(recs))
	for _, r := range recs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func (in *Installer) recordsPath() string { return filepath.Join(in.P.State, "installed.json") }

func (in *Installer) load() (map[string]Record, error) {
	recs := map[string]Record{}
	b, err := os.ReadFile(in.recordsPath())
	if errors.Is(err, os.ErrNotExist) {
		return recs, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, fmt.Errorf("reading %s: %w", in.recordsPath(), err)
	}
	return recs, nil
}

func (in *Installer) save(recs map[string]Record) error {
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(in.P.State, 0o755); err != nil {
		return err
	}
	return writeAtomic(in.recordsPath(), append(b, '\n'), 0o644)
}

func (in *Installer) saveRecord(r *Record) error {
	recs, err := in.load()
	if err != nil {
		return err
	}
	recs[r.ID] = *r
	return in.save(recs)
}

// desktopEntry builds the .desktop file for the installed app.
func desktopEntry(info *appimage.Info, rec *Record) []byte {
	const main = desktop.MainSection
	var d *desktop.File
	if info.Desktop != nil {
		d = desktop.Parse(info.Desktop.Bytes()) // copy
	} else {
		d = desktop.New()
		d.Set(main, "Type", "Application")
		d.Set(main, "Name", info.Name)
		d.Set(main, "Exec", "%U")
		d.Set(main, "Terminal", "false")
		d.Set(main, "Categories", "Utility;")
	}

	for _, sec := range d.Sections() {
		if sec != main && !strings.HasPrefix(sec, "Desktop Action ") {
			continue
		}
		if exec := d.Get(sec, "Exec"); exec != "" || sec == main {
			if exec == "" {
				exec = "%U"
			}
			if strings.HasPrefix(strings.TrimSpace(exec), "%") {
				exec = "program " + exec // no program given: just arguments
			}
			d.Set(sec, "Exec", desktop.RewriteExec(exec, rec.AppImage))
		}
	}
	d.Set(main, "TryExec", rec.AppImage)
	if rec.Icon != "" {
		d.Set(main, "Icon", rec.Icon)
	}
	if d.Get(main, "Type") == "" {
		d.Set(main, "Type", "Application")
	}
	d.Delete(main, "DBusActivatable") // would point at a service the AppImage doesn't install
	d.Set(main, "X-Nimbus-ID", rec.ID)
	if info.Version != "" {
		d.Set(main, "X-AppImage-Version", info.Version)
	}
	return d.Bytes()
}

func fileName(info *appimage.Info) string { return safeName(info) + ".AppImage" }

func safeName(info *appimage.Info) string {
	name := strings.NewReplacer("/", "-", "\x00", "").Replace(strings.TrimSpace(info.Name))
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		name = info.ID
	}
	return name
}

// extract unpacks an app archive into its folder in ~/Applications and
// returns the folder. It extracts into a hidden folder first, so a failed
// install leaves an earlier one untouched.
func (in *Installer) extract(info *appimage.Info, prev *Record, progress Progress) (string, error) {
	step := "Extracting to " + tildePath(in.P.Apps) + "…"
	progress(step, 0)
	tmp, err := os.MkdirTemp(in.P.Apps, ".nimbus-extract-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp) // no-op once renamed
	if err := os.Chmod(tmp, 0o755); err != nil {
		return "", err
	}
	if err := archive.Extract(info, tmp, func(f float64) { progress(step, f*0.75) }); err != nil {
		return "", fmt.Errorf("extracting the archive: %w", err)
	}

	// Reuse the folder of an earlier install; never replace a folder Nimbus
	// didn't create.
	name := safeName(info)
	dest := filepath.Join(in.P.Apps, name)
	if prev != nil && prev.Dir != "" && filepath.Dir(prev.Dir) == in.P.Apps {
		dest = prev.Dir
	} else {
		for i := 2; exists(dest) || isLink(dest); i++ {
			dest = filepath.Join(in.P.Apps, fmt.Sprintf("%s %d", name, i))
		}
	}
	if exists(dest) {
		old, err := os.MkdirTemp(in.P.Apps, ".nimbus-old-*")
		if err != nil {
			return "", err
		}
		os.Remove(old)
		if err := os.Rename(dest, old); err != nil {
			return "", fmt.Errorf("replacing %s: %w", tildePath(dest), err)
		}
		defer os.RemoveAll(old)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func isLink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// copyFile copies src to dst atomically and makes it executable. When src
// already is dst it only fixes the permissions.
func copyFile(src, dst string, progress func(float64)) error {
	if same(src, dst) {
		progress(1)
		return os.Chmod(dst, 0o755)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".install-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	pw := &progressWriter{w: tmp, total: st.Size(), report: progress}
	if _, err := io.Copy(pw, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func same(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

type progressWriter struct {
	w      io.Writer
	n      int64
	total  int64
	last   float64
	report func(float64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.n += int64(n)
	if p.total > 0 {
		f := float64(p.n) / float64(p.total)
		if f-p.last >= 0.02 || f >= 1 {
			p.last = f
			p.report(f)
		}
	}
	return n, err
}

func writeAtomic(dst string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func isOwned(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

func refreshDesktopDB(dir string) {
	if bin, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(bin, dir).Run()
	}
}

// tildePath shortens a path under $HOME to ~/….
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && (p == home || strings.HasPrefix(p, home+string(os.PathSeparator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// TildePath is exported for the UI.
func TildePath(p string) string { return tildePath(p) }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
