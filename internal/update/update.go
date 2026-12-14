// Package update upgrades the installer itself from its GitHub releases.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo is the GitHub repository releases are published to.
const Repo = "shadmeoli/nimbus"

// Release is the part of the GitHub release API we use.
type Release struct {
	Tag    string  `json:"tag_name"`
	Name   string  `json:"name"`
	Assets []Asset `json:"assets"`
}

// Asset is a file attached to a release.
type Asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"` // API URL; works for private repos with a token
}

// Client talks to the GitHub API.
type Client struct {
	BaseURL string // default https://api.github.com
	Token   string
	HTTP    *http.Client
}

// NewClient returns a client authenticated with GH_TOKEN, GITHUB_TOKEN or the
// token from a logged-in GitHub CLI, if any (needed while the repo is private).
func NewClient() *Client {
	return &Client{BaseURL: "https://api.github.com", Token: findToken(), HTTP: &http.Client{Timeout: 10 * time.Minute}}
}

func findToken() string {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(k)); t != "" {
			return t
		}
	}
	if gh, err := exec.LookPath("gh"); err == nil {
		if out, err := exec.Command(gh, "auth", "token", "--hostname", "github.com").Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func (c *Client) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "nimbus-updater")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound && c.Token == "":
			return nil, errors.New("no release found; the repository may be private: set GH_TOKEN or log in with `gh auth login`")
		case resp.StatusCode == http.StatusNotFound:
			return nil, errors.New("no published release found")
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, errors.New("GitHub rejected the token (401)")
		default:
			return nil, fmt.Errorf("GitHub returned %s", resp.Status)
		}
	}
	return resp, nil
}

// Latest returns the newest published release.
func (c *Client) Latest(ctx context.Context) (*Release, error) {
	resp, err := c.get(ctx, c.BaseURL+"/repos/"+Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r Release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("reading release info: %w", err)
	}
	return &r, nil
}

// Download saves an asset into dir and returns the file path.
func (c *Client) Download(ctx context.Context, a Asset, dir string, progress func(done, total int64)) (string, error) {
	resp, err := c.get(ctx, a.URL, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	dst := filepath.Join(dir, filepath.Base(a.Name))
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	pr := &progressReader{r: resp.Body, total: a.Size, report: progress}
	if _, err := io.Copy(f, pr); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if a.Size > 0 && pr.done != a.Size {
		return "", fmt.Errorf("download incomplete: got %d of %d bytes", pr.done, a.Size)
	}
	return dst, nil
}

type progressReader struct {
	r           io.Reader
	done, total int64
	report      func(done, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if p.report != nil {
		p.report(p.done, p.total)
	}
	return n, err
}

// DebArch maps Go's architecture name to Debian's.
func DebArch(goarch string) string {
	switch goarch {
	case "386":
		return "i386"
	case "arm":
		return "armhf"
	default:
		return goarch // amd64, arm64, riscv64 match
	}
}

// PickDeb returns the .deb asset for this machine.
func PickDeb(r *Release, goarch string) (Asset, error) {
	suffix := "_" + DebArch(goarch) + ".deb"
	for _, a := range r.Assets {
		if strings.HasSuffix(a.Name, suffix) {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("release %s has no .deb for %s", r.Tag, DebArch(goarch))
}

// Newer reports whether version latest is newer than current. Versions are
// compared numerically (v1.10.0 > v1.9.0). An unparseable current ("dev")
// is always older; a pre-release (v1.0.0-rc1) is older than v1.0.0; a git
// describe build (v1.0.0-3-gabc, commits after the tag) is not.
func Newer(latest, current string) bool {
	l, lok := parse(latest)
	c, cok := parse(current)
	if !lok {
		return false
	}
	if !cok {
		return true
	}
	for i := range l.nums {
		if l.nums[i] != c.nums[i] {
			return l.nums[i] > c.nums[i]
		}
	}
	return c.pre && !l.pre
}

type ver struct {
	nums [3]int
	pre  bool // has a -suffix like -rc1
}

func parse(s string) (ver, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	core, rest, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return ver{}, false
	}
	var v ver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return ver{}, false
		}
		v.nums[i] = n
	}
	// "0.1.0-3-gabc123" is git describe (commits after the tag), not a pre-release.
	v.pre = rest != "" && !isDescribe(rest)
	return v, true
}

func isDescribe(s string) bool {
	n, g, ok := strings.Cut(s, "-g")
	if !ok {
		return false
	}
	_, err := strconv.Atoi(n)
	return err == nil && g != ""
}

// InstallDeb installs a downloaded package with apt, asking for admin rights
// with sudo from a terminal or pkexec (graphical prompt) otherwise.
func InstallDeb(path string, interactive bool) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	args := []string{"apt-get", "install", "-y", "--allow-downgrades", abs}
	if os.Geteuid() == 0 {
		return run(args[0], args[1:]...)
	}
	if interactive {
		if _, err := exec.LookPath("sudo"); err == nil {
			return run("sudo", args...)
		}
	}
	if _, err := exec.LookPath("pkexec"); err == nil {
		return run("pkexec", args...)
	}
	return fmt.Errorf("can't get admin rights to install; run: sudo apt install %s", abs)
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// GOARCH is the running architecture (a variable so tests can see what's used).
var GOARCH = runtime.GOARCH
