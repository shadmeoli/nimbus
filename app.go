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
	"github.com/shadmeoli/nimbus/internal/install"
	"github.com/shadmeoli/nimbus/internal/system"
)

// View is everything the window needs to render.
type View struct {
	Ready   bool   `json:"ready"` // an AppImage is loaded
	Error   string `json:"error"` // why it couldn't be loaded
	Name    string `json:"name"`
	Version string `json:"version"`
	Comment string `json:"comment"`
	Size    string `json:"size"`
	Arch    string `json:"arch"`
	Icon    string `json:"icon"` // data: URL, empty if the AppImage has none
	File    string `json:"file"` // file name of the AppImage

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
	// Accept AppImages dropped onto the window from a file manager.
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		for _, p := range paths {
			if strings.HasSuffix(strings.ToLower(p), ".appimage") || len(paths) == 1 {
				runtime.EventsEmit(ctx, "view", a.open(p))
				return
			}
		}
	})
}

// Load returns the view for the AppImage given on the command line.
func (a *App) Load() View {
	a.mu.Lock()
	p := a.path
	a.mu.Unlock()
	if p == "" {
		return View{AppsDir: install.TildePath(a.inst.P.Apps)}
	}
	return a.open(p)
}

// ChooseFile shows a file picker and loads the chosen AppImage.
func (a *App) ChooseFile() View {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose an AppImage",
		Filters: []runtime.FileFilter{
			{DisplayName: "AppImages (*.AppImage)", Pattern: "*.AppImage;*.appimage"},
			{DisplayName: "All files", Pattern: "*"},
		},
	})
	if err != nil || p == "" {
		return a.current()
	}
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

	info, err := appimage.Open(p)
	if err != nil {
		msg := err.Error()
		if !errors.Is(err, appimage.ErrNotAppImage) && !errors.Is(err, appimage.ErrType1) {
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
		Ready:       true,
		Name:        info.Name,
		Version:     info.Version,
		Comment:     info.Comment,
		Size:        humanSize(info.Size),
		Arch:        info.Arch,
		File:        filepath.Base(info.Path),
		AppsDir:     install.TildePath(a.inst.P.Apps),
		FUSEMissing: system.FUSEMissing(info.StaticRuntime),
	}
	_, v.ArchNote = appimage.CheckArch(info.Arch, appimage.HostArch())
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

// Install installs the loaded AppImage, emitting "progress" events.
func (a *App) Install() error {
	a.mu.Lock()
	info := a.info
	if info == nil {
		a.mu.Unlock()
		return errors.New("no AppImage is loaded")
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
		return launchFormatError(rec.AppImage)
	}
	return err
}

// launchFormatError explains an "exec format error" in plain words.
func launchFormatError(path string) error {
	info, err := appimage.Open(path)
	if err != nil {
		return fmt.Errorf("the installed file %s is damaged or incomplete; install the AppImage again", filepath.Base(path))
	}
	if blocking, _ := appimage.CheckArch(info.Arch, appimage.HostArch()); blocking != "" {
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
