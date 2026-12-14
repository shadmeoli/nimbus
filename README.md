# AppImage Installer

A Mac-style drag-to-install window for AppImages on Linux. Open an `.AppImage`,
drag its icon into **Applications**, and it's copied to `~/Applications` and
added to your app menu with its icon.

Built with Go + [Wails v2](https://wails.io) and a Vite + Tailwind CSS v4 frontend.

## Build

```sh
# one-time: GTK3 + WebKitGTK 4.1 headers (Ubuntu/Debian)
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev

make build      # -> build/appimage-installer
make install    # -> ~/.local/bin, and becomes the default app for .AppImage files
make test       # Go tests (need gcc + mksquashfs to build test AppImages)
make dev        # browser preview of the UI with sample data
```

## Install from a release

Download the `.deb` from the [Releases](https://github.com/shadmeoli/AppImage-installer/releases) page, then:

```sh
sudo apt install ./appimage-installer_*_amd64.deb
appimage-installer --register   # optional: open .AppImage files with it by default
```

Releases are built by GitHub Actions when a `v*` tag is pushed
(`git tag v0.1.0 && git push origin v0.1.0`). `make deb` builds the same package locally.

## Use

```sh
appimage-installer Some-App.AppImage   # open the installer window
appimage-installer                     # empty window: drop a file on it or choose one
appimage-installer --install FILE      # install without a window
appimage-installer --list              # list installed AppImages
appimage-installer --uninstall ID      # remove one (ID from --list)
appimage-installer --register          # open .AppImage files with the installer
appimage-installer --unregister
```

## What an install does

| What | Where |
|---|---|
| The AppImage (made executable) | `~/Applications/<Name>.AppImage` |
| Menu entry (`Exec`, `TryExec`, `Icon` rewritten to the installed paths) | `~/.local/share/applications/appimage-installer-<id>.desktop` |
| Icon | `~/.local/share/appimage-installer/icons/<id>.png\|svg` |
| Install records | `~/.local/share/appimage-installer/installed.json` |

The AppImage is never executed to read its name and icon: the squashfs image
inside it is located from the ELF header and read directly.

## Layout

```
main.go, app.go        Wails app + CLI; methods the window calls
internal/appimage      reads AppImage metadata (ELF offset + squashfs)
internal/install       copy, menu entry, icon, records, uninstall
internal/desktop       .desktop file parsing/editing, Exec quoting
internal/system        FUSE check, handler registration, launching
frontend/              window UI (index.html, src/main.js, src/style.css)
```
