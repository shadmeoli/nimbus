# Nimbus

Nimbus is a Mac-style drag-to-install window for Linux apps. Open an `.AppImage`
or an app archive (`.tar.gz`, `.tar.xz`, `.tar.bz2`, `.tar.zst`, `.tar`, `.zip`),
drag its icon into **Applications**, and it's put in `~/Applications` and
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
nimbus app-1.0.tar.gz      # same for an app archive
nimbus                     # empty window: drop a file on it or choose one
                           # (the Installed button lists installed apps, with Uninstall)
nimbus --install FILE      # install without a window
nimbus --install FILE --program bin/app   # pick the program that starts an archived app
nimbus --list              # list installed apps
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
| An archive's app folder (its top-level folder dropped) | `~/Applications/<Name>/` |
| Menu entry (`Exec`, `TryExec`, `Icon` rewritten to the installed paths) | `~/.local/share/applications/nimbus-<id>.desktop` |
| Icon | `~/.local/share/nimbus/icons/<id>.png\|svg` |
| Install records | `~/.local/share/nimbus/installed.json` |

The AppImage is never executed to read its name and icon: the squashfs image
inside it is located from the ELF header and read directly.

## App archives

Archives have no standard layout, so Nimbus reads the archive (without running
anything in it) and works out:

- **the program that starts the app**: the one a bundled `.desktop` file names;
  otherwise an executable at the top level or in `bin/` whose name matches the
  app (`firefox/firefox`, `bin/idea.sh`), skipping helpers such as updaters,
  crash reporters and sandboxes. When it can't tell, the window shows a
  "Starts with" menu, and `--install` asks for `--program`.
- **the name, version and icon**: from a bundled `.desktop` file, the
  archive's folder or file name, and the largest matching `.svg`/`.png`.
- **the architecture**: from the program, or the binaries next to a launcher script.

Extraction can't write outside the app's folder: archives with absolute or
`../` paths are refused, symlinks pointing outside the folder and device files
are left out, and setuid bits are dropped. A folder in `~/Applications` that
Nimbus didn't create is never replaced (the app goes in `<Name> 2` instead).
Uninstalling deletes the app's folder.

Nimbus doesn't make itself the default app for archives, so as not to take
over opening every `.zip`; drop one on the window, choose it, or use "Open With".

## Layout

```
main.go, app.go        Wails app + CLI; methods the window calls
internal/appimage      reads AppImage metadata (ELF offset + squashfs)
internal/archive       reads and safely extracts app archives (tar.*, zip)
internal/install       copy/extract, menu entry, icon, records, uninstall
internal/desktop       .desktop file parsing/editing, Exec quoting
internal/system        FUSE check, handler registration, launching
frontend/              window UI (index.html, src/main.js, src/style.css)
```
