// Package system holds small checks and actions that touch the host system.
package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FUSEMissing reports what is missing to run an AppImage, or "" if nothing is.
// staticRuntime AppImages only need the fusermount tool; older ones also need
// the libfuse2 library.
func FUSEMissing(staticRuntime bool) string {
	if !hasAny("fusermount3", "fusermount") {
		return "FUSE"
	}
	if !staticRuntime && !hasLibFUSE2() {
		return "libfuse2"
	}
	return ""
}

func hasAny(bins ...string) bool {
	for _, b := range bins {
		if _, err := exec.LookPath(b); err == nil {
			return true
		}
	}
	return false
}

func hasLibFUSE2() bool {
	if out, err := exec.Command("ldconfig", "-p").Output(); err == nil {
		return strings.Contains(string(out), "libfuse.so.2")
	}
	for _, pat := range []string{"/usr/lib/*/libfuse.so.2", "/usr/lib*/libfuse.so.2", "/lib/*/libfuse.so.2", "/lib*/libfuse.so.2"} {
		if m, _ := filepath.Glob(pat); len(m) > 0 {
			return true
		}
	}
	return false
}

// HandlerDesktopName is the installer's own desktop file name.
const HandlerDesktopName = "nimbus.desktop"

// oldHandlerDesktopName is the entry written before the app was renamed.
const oldHandlerDesktopName = "appimage-installer.desktop"

// AppImageMIMETypes are the MIME types the installer opens.
var AppImageMIMETypes = []string{"application/vnd.appimage", "application/x-iso9660-appimage"}

// Register installs a desktop entry for Nimbus and makes it the default
// app for AppImage files. It returns the desktop file path.
func Register(desktopDir, exe string) (string, error) {
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(desktopDir, HandlerDesktopName)
	entry := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Nimbus\n" +
		"Comment=Install AppImages by dragging them into Applications\n" +
		"Exec=" + quote(exe) + " %f\n" +
		"Icon=nimbus\n" +
		"Terminal=false\n" +
		"Categories=System;Utility;\n" +
		"MimeType=" + strings.Join(AppImageMIMETypes, ";") + ";\n" +
		"StartupWMClass=nimbus\n"
	if err := os.WriteFile(p, []byte(entry), 0o644); err != nil {
		return "", err
	}
	_ = os.Remove(filepath.Join(desktopDir, oldHandlerDesktopName))
	if bin, err := exec.LookPath("xdg-mime"); err == nil {
		args := append([]string{"default", HandlerDesktopName}, AppImageMIMETypes...)
		if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
			return p, &exec.ExitError{Stderr: out}
		}
	}
	refresh(desktopDir)
	return p, nil
}

// Unregister removes the installer's desktop entry.
func Unregister(desktopDir string) error {
	err := os.Remove(filepath.Join(desktopDir, HandlerDesktopName))
	if os.IsNotExist(err) {
		err = nil
	}
	_ = os.Remove(filepath.Join(desktopDir, oldHandlerDesktopName))
	refresh(desktopDir)
	return err
}

func refresh(dir string) {
	if bin, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(bin, dir).Run()
	}
}

func quote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\$`%") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}
