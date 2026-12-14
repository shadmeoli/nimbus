# Build without the Wails CLI: plain `go build` with the tags Wails expects.
# Needs Go, Node/npm, and the GTK3 + WebKitGTK 4.1 development packages:
#   Ubuntu/Debian: sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
#   Fedora:        sudo dnf install gtk3-devel webkit2gtk4.1-devel
#   Arch:          sudo pacman -S gtk3 webkit2gtk-4.1

BIN    := build/appimage-installer
TAGS   := desktop,production,webkit2_41
PREFIX  ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all frontend build deb dev test install uninstall clean

all: build

frontend:
	cd frontend && npm install --no-audit --no-fund && npm run build

build: frontend
	go build -tags $(TAGS) -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o $(BIN) .

# Debian package in dist/ (needs dpkg-deb).
deb: build
	packaging/build-deb.sh $(BIN) $(VERSION) dist

# Browser preview of the UI with sample data (no Go needed).
dev:
	cd frontend && npm run dev

test:
	go test ./internal/...

# Installs to ~/.local/bin and makes it the default app for .AppImage files.
install: build
	install -Dm755 $(BIN) $(PREFIX)/bin/appimage-installer
	$(PREFIX)/bin/appimage-installer --register

uninstall:
	-$(PREFIX)/bin/appimage-installer --unregister
	rm -f $(PREFIX)/bin/appimage-installer

clean:
	rm -rf build dist frontend/dist
