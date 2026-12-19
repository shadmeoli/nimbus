package main

import (
	"encoding/base64"
	"errors"
	"os"
	"strings"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/install"
)

// InstalledApp is one row of the window's installed apps list.
type InstalledApp struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Kind     string `json:"kind"`     // "AppImage" or "archive"
	Location string `json:"location"` // e.g. ~/Applications/Foo.AppImage
	Icon     string `json:"icon"`     // data: URL, empty if none
	Missing  bool   `json:"missing"`  // its files were removed outside Nimbus
}

// Installed lists the apps Nimbus has installed, sorted by name.
func (a *App) Installed() ([]InstalledApp, error) {
	recs, err := a.inst.List()
	if err != nil {
		return nil, err
	}
	out := make([]InstalledApp, 0, len(recs))
	for _, r := range recs {
		out = append(out, installedApp(r))
	}
	return out, nil
}

// Uninstall removes an installed app and returns the updated list.
func (a *App) Uninstall(id string) ([]InstalledApp, error) {
	a.mu.Lock()
	busy := a.installing
	a.mu.Unlock()
	if busy {
		return nil, errors.New("wait for the install to finish")
	}
	_, err := a.inst.Uninstall(id)
	list, lerr := a.Installed()
	if err != nil {
		return list, err
	}
	return list, lerr
}

// Current returns the view of the loaded app, refreshed (for example after
// it was uninstalled from the list).
func (a *App) Current() View { return a.current() }

func installedApp(r install.Record) InstalledApp {
	app := InstalledApp{ID: r.ID, Name: r.Name, Version: r.Version, Kind: appimage.KindAppImage}
	loc := r.AppImage
	if r.Dir != "" {
		app.Kind, loc = appimage.KindArchive, r.Dir
	}
	app.Location = install.TildePath(loc)
	if _, err := os.Stat(r.AppImage); err != nil {
		app.Missing = true
	}
	if r.Icon != "" {
		if st, err := os.Stat(r.Icon); err == nil && st.Size() <= 2<<20 {
			if b, err := os.ReadFile(r.Icon); err == nil {
				mime := "image/png"
				if strings.HasSuffix(r.Icon, ".svg") {
					mime = "image/svg+xml"
				}
				app.Icon = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
			}
		}
	}
	return app
}
