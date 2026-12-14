package desktop

import "testing"

func TestRewriteExec(t *testing.T) {
	cases := []struct{ exec, prog, want string }{
		{"app %U", "/home/u/Applications/App.AppImage", "/home/u/Applications/App.AppImage %U"},
		{"app", "/a/My App.AppImage", `"/a/My App.AppImage"`},
		{`"/opt/my app/run" --x %f`, "/a/b", "/a/b --x %f"},
		{"app --x", `/a/we"ird$.AppImage`, `"/a/we\\"ird\\$.AppImage" --x`},
		{"app", "/a/100%.AppImage", `"/a/100%%.AppImage"`},
	}
	for _, c := range cases {
		if got := RewriteExec(c.exec, c.prog); got != c.want {
			t.Errorf("RewriteExec(%q, %q) = %q, want %q", c.exec, c.prog, got, c.want)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	in := "# comment\n[Desktop Entry]\nName=A\n# keep me\nExec=a\n\n[Desktop Action x]\nName=X\n"
	f := Parse([]byte(in))
	f.Set(MainSection, "Icon", "/i.png")
	f.Delete(MainSection, "Exec")
	want := "# comment\n\n[Desktop Entry]\nName=A\n# keep me\nIcon=/i.png\n\n[Desktop Action x]\nName=X\n"
	if got := string(f.Bytes()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
