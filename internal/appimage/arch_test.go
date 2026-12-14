package appimage

import (
	"strings"
	"testing"
)

func TestCheckArch(t *testing.T) {
	cases := []struct {
		app, host      string
		block, hasNote bool
	}{
		{"x86_64", "x86_64", false, false},
		{"unknown", "x86_64", false, false},
		{"aarch64", "x86_64", true, false},
		{"x86_64", "aarch64", true, false},
		{"i386", "x86_64", false, true},
		{"armhf", "aarch64", false, true},
	}
	for _, c := range cases {
		b, n := CheckArch(c.app, c.host)
		if (b != "") != c.block || (n != "") != c.hasNote {
			t.Errorf("CheckArch(%q, %q) = %q, %q", c.app, c.host, b, n)
		}
	}
	if b, _ := CheckArch("aarch64", "x86_64"); !strings.Contains(b, "aarch64") || !strings.Contains(b, "x86_64") {
		t.Errorf("message should name both: %q", b)
	}
	if archFromGo("amd64") != "x86_64" || archFromGo("arm64") != "aarch64" {
		t.Error("archFromGo mapping")
	}
}
