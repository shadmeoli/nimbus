# Nimbus

Nimbus is a Mac-style drag-to-install window for AppImages on Linux. Open an `.AppImage`,
drag its icon into **Applications**, and it's copied to `~/Applications` and
added to your app menu with its icon.

Built with Go + [Wails v2](https://wails.io) and a Vite + Tailwind CSS v4 frontend.

## Build

```sh
# one-time: GTK3 + WebKitGTK 4.1 headers (Ubuntu/Debian)
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev

make build      # -> build/nimbus
make install    # -> ~/.local/bin, and becomes the default app for .AppImage files
make test       # Go tests (need gcc + mksquashfs to build test AppImages)
make dev        # browser preview of the UI with sample data
```

## Install

One command (Debian/Ubuntu; also updates an existing install):

```sh
curl -fsSL https://raw.githubusercontent.com/shadmeoli/nimbus/master/install.sh | sh
```

Or download the `.deb` from the [Releases](https://github.com/shadmeoli/nimbus/releases) page, then:

```sh
sudo apt install ./nimbus_*_amd64.deb
nimbus --register   # optional: open .AppImage files with it by default
```

Releases are built by GitHub Actions when a `v*` tag is pushed
(`git tag v0.1.0 && git push origin v0.1.0`). `make deb` builds the same package locally.

## Use

```sh
nimbus Some-App.AppImage   # open the installer window
nimbus                     # empty window: drop a file on it or choose one
nimbus --install FILE      # install without a window
nimbus --list              # list installed AppImages
nimbus --uninstall ID      # remove one (ID from --list)
nimbus --register          # open .AppImage files with the installer
nimbus --unregister
nimbus --update            # install the latest release (.deb installs only)
```

`--update` uses `GH_TOKEN`/`GITHUB_TOKEN` or the GitHub CLI login when
available, and works without a token now that the repository is public.

## What an install does

| What | Where |
|---|---|
| The AppImage (made executable) | `~/Applications/<Name>.AppImage` |
| Menu entry (`Exec`, `TryExec`, `Icon` rewritten to the installed paths) | `~/.local/share/applications/nimbus-<id>.desktop` |
| Icon | `~/.local/share/nimbus/icons/<id>.png\|svg` |
| Install records | `~/.local/share/nimbus/installed.json` |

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
