package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v1.10.0", "v1.9.3", true},
		{"v0.1.1", "dev", true},
		{"v0.1.0", "v0.1.0-rc1", true},
		{"v0.1.0", "v0.1.0-3-gabc1234", false},
		{"v0.1.0", "v0.1.0-3-gabc1234-dirty", false}, // local build after the tag
		{"garbage", "v0.1.0", false},
		{"v1", "v0.9.9", true},
	}
	for _, c := range cases {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestPickDeb(t *testing.T) {
	r := &Release{Tag: "v1.0.0", Assets: []Asset{{Name: "x_1.0.0_arm64.deb"}, {Name: "x_1.0.0_amd64.deb"}}}
	if a, err := PickDeb(r, "amd64"); err != nil || a.Name != "x_1.0.0_amd64.deb" {
		t.Errorf("amd64: %v %v", a, err)
	}
	if _, err := PickDeb(r, "riscv64"); err == nil {
		t.Error("riscv64: expected error")
	}
}

func TestLatestAndDownload(t *testing.T) {
	payload := "fake deb contents"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			json.NewEncoder(w).Encode(Release{Tag: "v9.9.9", Assets: []Asset{{ID: 7, Name: "nimbus_9.9.9_amd64.deb", Size: int64(len(payload)), URL: srv.URL + "/assets/7"}}})
		case "/assets/7":
			if r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "bad accept", 400)
				return
			}
			w.Write([]byte(payload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil || rel.Tag != "v9.9.9" {
		t.Fatalf("Latest: %v %v", rel, err)
	}
	a, _ := PickDeb(rel, "amd64")
	p, err := c.Download(context.Background(), a, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != payload {
		t.Errorf("downloaded %q", b)
	}

	// With several candidate tokens, a bad one is skipped and the good one kept.
	c2 := &Client{BaseURL: srv.URL, HTTP: srv.Client(), Sources: []TokenSource{{"GH_TOKEN", "wrong"}, {"gh login", "tok"}}}
	if rel, err := c2.Latest(context.Background()); err != nil || rel.Tag != "v9.9.9" || c2.Token != "tok" {
		t.Fatalf("fallback: %v %v token=%q", rel, err, c2.Token)
	}
	// None works: the error lists what was tried.
	c3 := &Client{BaseURL: srv.URL, HTTP: srv.Client(), Sources: []TokenSource{{"GH_TOKEN", "wrong"}}}
	if _, err := c3.Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "GH_TOKEN: not found; no token: not found") {
		t.Errorf("all-fail error = %v", err)
	}

	// Without a token a private repo looks like 404: the error should say so.
	c.Token = ""
	if _, err := c.Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "private") {
		t.Errorf("no-token error = %v", err)
	}
}
