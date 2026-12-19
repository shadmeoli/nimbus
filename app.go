package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/archive"
	"github.com/shadmeoli/nimbus/internal/install"
	"github.com/shadmeoli/nimbus/internal/system"
)

// View is everything the window needs to render.
type View struct {
	Ready   bool   `json:"ready"` // an app is loaded
	Kind    string `json:"kind"`  // "AppImage" or "archive"
	Error   string `json:"error"` // why it couldn't be loaded
	Name    string `json:"name"`
	Version string `json:"version"`
	Comment string `json:"comment"`
	Size    string `json:"size"`
	Arch    string `json:"arch"`
	Icon    string `json:"icon"` // data: URL, empty if the AppImage has none
	File    string `json:"file"` // file name of the AppImage or archive

	// Archives: the program that starts the app, and the other candidates.
	// Ambiguous means Nimbus couldn't tell which one it is.
	Program   string   `json:"program"`
	Programs  []string `json:"programs"`
	Ambiguous bool     `json:"ambiguous"`

	AppsDir          string `json:"appsDir"` // e.g. ~/Applications
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installedVersion"`
	IsInstalledCopy  bool   `json:"isInstalledCopy"` // the opened file is the installed one
	FUSEMissing      string `json:"fuseMissing"`     // "", "FUSE" or "libfuse2"
	ArchNote         string `json:"archNote"`        // e.g. 32-bit app on a 64-bit system
}

// Progress is sent to the window as the "progress" event.
type Progress struct {
	Step     string  `json:"step"`
	Fraction float64 `json:"fraction"`
}

// App is bound to the frontend.
type App struct {
	ctx  context.Context
	inst *install.Installer

	mu         sync.Mutex
	path       string
	info       *appimage.Info
	rec        *install.Record
	installing bool
}

func NewApp(path string, inst *install.Installer) *App {
	return &App{path: path, inst: inst}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// Accept apps dropped onto the window from a file manager.
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		for _, p := range paths {
			if strings.HasSuffix(strings.ToLower(p), ".appimage") || archive.HasArchiveExt(p) || len(paths) == 1 {
				runtime.EventsEmit(ctx, "loading", filepath.Base(p))
				runtime.EventsEmit(ctx, "view", a.open(p))
				return
			}
		}
	})
}

// Load returns the view for the file given on the command line.
func (a *App) Load() View {
	a.mu.Lock()
	p := a.path
	a.mu.Unlock()
	if p == "" {
		return View{AppsDir: install.TildePath(a.inst.P.Apps)}
	}
	return a.open(p)
}

// ChooseFile shows a file picker and loads the chosen app.
func (a *App) ChooseFile() View {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose an app",
		Filters: []runtime.FileFilter{
			{DisplayName: "Apps (AppImage, .tar.gz, .tar.xz, .zip…)", Pattern: "*.AppImage;*.appimage;*.tar.gz;*.tgz;*.tar.xz;*.txz;*.tar.bz2;*.tbz2;*.tbz;*.tar.zst;*.tzst;*.tar;*.zip"},
			{DisplayName: "AppImages (*.AppImage)", Pattern: "*.AppImage;*.appimage"},
			{DisplayName: "Archives (*.tar.gz, *.tar.xz, *.zip…)", Pattern: "*.tar.gz;*.tgz;*.tar.xz;*.txz;*.tar.bz2;*.tbz2;*.tbz;*.tar.zst;*.tzst;*.tar;*.zip"},
			{DisplayName: "All files", Pattern: "*"},
		},
	})
	if err != nil || p == "" {
		return a.current()
	}
	runtime.EventsEmit(a.ctx, "loading", filepath.Base(p))
	return a.open(p)
}

func (a *App) current() View {
	a.mu.Lock()
	info := a.info
	a.mu.Unlock()
	if info == nil {
		return View{AppsDir: install.TildePath(a.inst.P.Apps)}
	}
	return a.view(info)
}

func (a *App) open(p string) View {
	a.mu.Lock()
	if a.installing {
		a.mu.Unlock()
		return a.current()
	}
	a.mu.Unlock()

	info, err := openFile(p)
	if err != nil {
		msg := err.Error()
		if !plainError(err) {
			msg = "Couldn't read " + filepath.Base(p) + ": " + msg
		}
		return View{Error: msg, File: filepath.Base(p), AppsDir: install.TildePath(a.inst.P.Apps)}
	}
	if blocking, _ := appimage.CheckArch(info.Arch, appimage.HostArch()); blocking != "" {
		return View{Error: blocking, File: filepath.Base(p), AppsDir: install.TildePath(a.inst.P.Apps)}
	}
	a.mu.Lock()
	a.path, a.info, a.rec = p, info, nil
	a.mu.Unlock()
	if a.ctx != nil {
		runtime.WindowSetTitle(a.ctx, "Install "+info.Name)
	}
	return a.view(info)
}

func (a *App) view(info *appimage.Info) View {
	v := View{
		Ready:     true,
		Kind:      info.Kind,
		Name:      info.Name,
		Version:   info.Version,
		Comment:   info.Comment,
		Size:      humanSize(info.Size),
		Arch:      info.Arch,
		File:      filepath.Base(info.Path),
		AppsDir:   install.TildePath(a.inst.P.Apps),
		Program:   info.Program,
		Ambiguous: info.Ambiguous,
	}
	if info.Kind == appimage.KindAppImage {
		v.FUSEMissing = system.FUSEMissing(info.StaticRuntime)
	}
	for _, p := range info.Programs {
		v.Programs = append(v.Programs, p.Path)
	}
	blocking, note := appimage.CheckArch(info.Arch, appimage.HostArch())
	v.ArchNote = note
	if blocking != "" {
		v.ArchNote = blocking // a program picked from an archive can't run here
	}
	if len(info.Icon) > 0 {
		mime := "image/png"
		if info.IconExt == ".svg" {
			mime = "image/svg+xml"
		}
		v.Icon = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(info.Icon)
	}
	if rec, _ := a.inst.Find(info.ID); rec != nil {
		v.Installed = true
		v.InstalledVersion = rec.Version
		v.IsInstalledCopy = sameFile(rec.AppImage, info.Path)
	}
	return v
}

// SetProgram picks which program in the loaded archive starts the app.
func (a *App) SetProgram(rel string) View {
	a.mu.Lock()
	if a.info != nil && !a.installing {
		archive.SetProgram(a.info, rel)
	}
	a.mu.Unlock()
	return a.current()
}

// Install installs the loaded app, emitting "progress" events.
func (a *App) Install() error {
	a.mu.Lock()
	info := a.info
	if info == nil {
		a.mu.Unlock()
		return errors.New("no app is loaded")
	}
	if blocking, _ := appimage.CheckArch(info.Arch, appimage.HostArch()); blocking != "" {
		a.mu.Unlock()
		return errors.New(blocking)
	}
	if a.installing {
		a.mu.Unlock()
		return errors.New("already installing")
	}
	a.installing = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.installing = false
		a.mu.Unlock()
	}()

	rec, err := a.inst.Install(info, func(step string, f float64) {
		runtime.EventsEmit(a.ctx, "progress", Progress{Step: step, Fraction: f})
	})
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.rec = rec
	a.mu.Unlock()
	return nil
}

// Launch starts the installed app.
func (a *App) Launch() error {
	a.mu.Lock()
	rec, info := a.rec, a.info
	a.mu.Unlock()
	if rec == nil && info != nil {
		rec, _ = a.inst.Find(info.ID)
	}
	if rec == nil {
		return errors.New("the app isn't installed yet")
	}
	err := system.Launch(rec.AppImage)
	if errors.Is(err, syscall.ENOEXEC) {
		return launchFormatError(rec)
	}
	return err
}

// launchFormatError explains an "exec format error" in plain words.
func launchFormatError(rec *install.Record) error {
	path := rec.AppImage
	arch := ""
	if rec.Dir != "" {
		a, err := programArch(path)
		if err != nil {
			return fmt.Errorf("%s can't be run directly; reinstall the app and pick another program to start it", filepath.Base(path))
		}
		arch = a
	} else {
		info, err := appimage.Open(path)
		if err != nil {
			return fmt.Errorf("the installed file %s is damaged or incomplete; install the AppImage again", filepath.Base(path))
		}
		arch = info.Arch
	}
	if blocking, _ := appimage.CheckArch(arch, appimage.HostArch()); blocking != "" {
		return errors.New(blocking)
	}
	return fmt.Errorf("this computer can't run %s (exec format error); the file may be damaged, so try downloading it again", filepath.Base(path))
}

// Quit closes the installer.
func (a *App) Quit() { runtime.Quit(a.ctx) }

func humanSize(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v >= 100 {
		return fmt.Sprintf("%.0f %cB", v, "KMGT"[exp])
	}
	return fmt.Sprintf("%.1f %cB", v, "KMGT"[exp])
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}
