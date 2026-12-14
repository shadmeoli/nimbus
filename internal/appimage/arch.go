package appimage

import (
	"fmt"
	"runtime"
)

// HostArch is this computer's architecture, named like Info.Arch.
func HostArch() string { return archFromGo(runtime.GOARCH) }

func archFromGo(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "i386"
	case "arm":
		return "armhf"
	}
	return goarch
}

func archLabel(a string) string {
	switch a {
	case "x86_64":
		return "64-bit Intel/AMD (x86_64)"
	case "aarch64":
		return "64-bit ARM (aarch64)"
	case "i386":
		return "32-bit Intel/AMD (i386)"
	case "armhf":
		return "32-bit ARM (armhf)"
	}
	return a
}

// CheckArch compares an AppImage's architecture with the host's. blocking is
// non-empty when the AppImage can't run here; note is non-empty when it can
// but needs something extra (32-bit apps on 64-bit systems).
func CheckArch(app, host string) (blocking, note string) {
	if app == "" || app == "unknown" || app == host {
		return "", ""
	}
	if (host == "x86_64" && app == "i386") || (host == "aarch64" && app == "armhf") {
		return "", "This is a 32-bit app, so it needs 32-bit system libraries to run."
	}
	return fmt.Sprintf("This AppImage is built for %s computers, but this one is %s. Download the %s version instead.",
		archLabel(app), archLabel(host), host), ""
}
