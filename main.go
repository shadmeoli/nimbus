package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"

	"github.com/shadmeoli/appimage-installer/internal/appimage"
	"github.com/shadmeoli/appimage-installer/internal/install"
	"github.com/shadmeoli/appimage-installer/internal/system"
)

//go:embed all:frontend/dist
var assets embed.FS

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

const usage = `AppImage Installer: install AppImages by dragging them into Applications.

Usage:
  appimage-installer [FILE.AppImage]   open the installer window
  appimage-installer --install FILE    install without a window
  appimage-installer --list            list installed AppImages
  appimage-installer --uninstall ID    remove an installed AppImage
  appimage-installer --register        open .AppImage files with this installer
  appimage-installer --unregister      undo --register
  appimage-installer --version         print the version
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
		fmt.Println("appimage-installer", version)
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
		fmt.Printf("Registered %s\nAppImage files will now open with the installer.\n", p)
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
			fmt.Println("No AppImages installed.")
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
	case args[0] == "--install" && len(args) == 2:
		info, err := appimage.Open(args[1])
		if err != nil {
			fail(err)
		}
		rec, err := inst.Install(info, nil)
		if err != nil {
			fail(err)
		}
		fmt.Printf("Installed %s %s to %s\n", rec.Name, rec.Version, rec.AppImage)
		if m := system.FUSEMissing(info.StaticRuntime); m != "" {
			fmt.Printf("Note: %s is not installed, so the app may not start.\n", m)
		}
		return
	case len(args) == 1 && args[0][0] != '-':
		file = args[0]
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	preferNativeWayland()
	app := NewApp(file, inst)
	err = wails.Run(&options.App{
		Title:            "AppImage Installer",
		Width:            680,
		Height:           460,
		DisableResize:    true,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnDomReady:       func(context.Context) { hideSystemTitleBar() },
		Bind:             []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		Linux: &linux.Options{
			WindowIsTranslucent: true,
			WebviewGpuPolicy:    linux.WebviewGpuPolicyOnDemand,
			ProgramName:         "appimage-installer",
		},
	})
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appimage-installer:", err)
	os.Exit(1)
}
