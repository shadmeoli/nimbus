package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/archive"
	"github.com/shadmeoli/nimbus/internal/install"
	"github.com/shadmeoli/nimbus/internal/system"
)

//go:embed all:frontend/dist
var assets embed.FS

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

const usage = `Nimbus: install apps by dragging them into Applications.
FILE is an AppImage or an app archive (.tar.gz, .tar.xz, .tar.bz2, .tar.zst,
.tar or .zip).

Usage:
  nimbus [FILE]            open the installer window
  nimbus --install FILE [--program PATH]
                           install without a window; PATH picks the program
                           that starts an archived app, relative to its folder
  nimbus --list            list installed apps
  nimbus --uninstall ID    remove an installed app
  nimbus --register        open .AppImage files with Nimbus
  nimbus --unregister      undo --register
  nimbus --update          update Nimbus to the latest release
  nimbus --version         print the version
`

func main() {
	inst, err := install.New()
	if err != nil {
		fail(err)
	}

	file := ""
	args := os.Args[1:]
	switch {
	case len(args) == 0:
	case args[0] == "-h" || args[0] == "--help":
		fmt.Print(usage)
		return
	case args[0] == "-v" || args[0] == "--version":
		fmt.Println("nimbus", version)
		return
	case args[0] == "--update":
		if err := selfUpdate(); err != nil {
			fail(err)
		}
		return
	case args[0] == "--register":
		exe, err := os.Executable()
		if err != nil {
			fail(err)
		}
		exe, _ = filepath.EvalSymlinks(exe)
		p, err := system.Register(inst.P.Desktop, exe)
		if err != nil {
			fail(fmt.Errorf("registering: %w", err))
		}
		fmt.Printf("Registered %s\nAppImage files will now open with Nimbus.\n", p)
		return
	case args[0] == "--unregister":
		if err := system.Unregister(inst.P.Desktop); err != nil {
			fail(err)
		}
		fmt.Println("Unregistered.")
		return
	case args[0] == "--list":
		recs, err := inst.List()
		if err != nil {
			fail(err)
		}
		if len(recs) == 0 {
			fmt.Println("No apps installed.")
		}
		for _, r := range recs {
			fmt.Printf("%-32s %-24s %-10s %s\n", r.ID, r.Name, r.Version, r.AppImage)
		}
		return
	case args[0] == "--uninstall" && len(args) == 2:
		rec, err := inst.Uninstall(args[1])
		if rec != nil {
			fmt.Printf("Removed %s\n", rec.Name)
		}
		if err != nil {
			fail(err)
		}
		return
	case args[0] == "--install" && (len(args) == 2 || len(args) == 4 && args[2] == "--program"):
		info, err := openFile(args[1])
		if err != nil {
			fail(err)
		}
		if len(args) == 4 {
			if info.Kind != appimage.KindArchive {
				fail(errors.New("--program only applies to app archives"))
			}
			if !archive.SetProgram(info, args[3]) {
				fail(fmt.Errorf("%s isn't one of the programs found:\n  %s", args[3], programList(info)))
			}
		} else if info.Ambiguous {
			fail(fmt.Errorf("couldn't tell which program starts %s; choose one with --program:\n  %s", info.Name, programList(info)))
		}
		if blocking, _ := appimage.CheckArch(info.Arch, appimage.HostArch()); blocking != "" {
			fail(errors.New(blocking))
		}
		rec, err := inst.Install(info, nil)
		if err != nil {
			fail(err)
		}
		where := rec.AppImage
		if rec.Dir != "" {
			where = rec.Dir
		}
		fmt.Printf("Installed %s %s to %s\n", rec.Name, rec.Version, where)
		if info.Kind == appimage.KindAppImage {
			if m := system.FUSEMissing(info.StaticRuntime); m != "" {
				fmt.Printf("Note: %s is not installed, so the app may not start.\n", m)
			}
		}
		return
	case len(args) == 1 && args[0][0] != '-':
		file = args[0]
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	app := NewApp(file, inst)
	err = wails.Run(&options.App{
		Title:            "Nimbus",
		Width:            680,
		Height:           412,
		DisableResize:    true,
		BackgroundColour: &options.RGBA{R: 246, G: 242, B: 236, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		Linux: &linux.Options{
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
			ProgramName:      "nimbus",
		},
	})
	if err != nil {
		fail(err)
	}
}

func programList(info *appimage.Info) string {
	paths := make([]string, len(info.Programs))
	for i, p := range info.Programs {
		paths[i] = p.Path
	}
	return strings.Join(paths, "\n  ")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nimbus:", err)
	os.Exit(1)
}
