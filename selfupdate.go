package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shadmeoli/nimbus/internal/update"
)

// selfUpdate installs the latest GitHub release's .deb if it is newer.
func selfUpdate() error {
	ctx := context.Background()
	c := update.NewClient()

	fmt.Println("Checking for updates…")
	rel, err := c.Latest(ctx)
	if err != nil {
		return err
	}
	if !update.Newer(rel.Tag, version) {
		fmt.Printf("You're up to date (%s).\n", version)
		return nil
	}
	fmt.Printf("Updating %s → %s\n", version, rel.Tag)

	exe, _ := os.Executable()
	exe, _ = filepath.EvalSymlinks(exe)
	if exe != "/usr/bin/nimbus" {
		return fmt.Errorf("this copy (%s) wasn't installed from the .deb; download %s from https://github.com/%s/releases or rebuild with make install", exe, rel.Tag, update.Repo)
	}

	asset, err := update.PickDeb(rel, update.GOARCH)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "nimbus-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	os.Chmod(dir, 0o755) // apt reads the file as an unprivileged user

	last := -1
	path, err := c.Download(ctx, asset, dir, func(done, total int64) {
		if total <= 0 {
			return
		}
		if pct := int(done * 100 / total); pct/10 != last/10 {
			last = pct
			fmt.Printf("\rDownloading %s… %d%%", asset.Name, pct)
		}
	})
	fmt.Println()
	if err != nil {
		return fmt.Errorf("downloading: %w", err)
	}

	fi, _ := os.Stdin.Stat()
	interactive := fi != nil && fi.Mode()&os.ModeCharDevice != 0
	if err := update.InstallDeb(path, interactive); err != nil {
		return fmt.Errorf("installing: %w", err)
	}
	fmt.Printf("Updated to %s.\n", rel.Tag)
	return nil
}
