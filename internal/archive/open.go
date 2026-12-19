package archive

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/shadmeoli/nimbus/internal/appimage"
	"github.com/shadmeoli/nimbus/internal/desktop"
)

const (
	headSize     = 64       // bytes kept from the start of possible programs
	maxDesktop   = 1 << 20  // largest .desktop file read
	maxIcon      = 4 << 20  // largest icon file kept
	maxIconTotal = 64 << 20 // icon data kept while scanning, in all
)

// entry is what a scan keeps about one archive entry, by path in the app's folder.
type entry struct {
	header
	head []byte // first bytes of possible programs
	data []byte // contents of .desktop files and possible icons
}

type scan struct {
	format    string
	entries   map[string]*entry // archive path -> entry
	order     []string
	keys      []string // normalised names the app might go by
	folderKey string   // normalised name of the first entry's top folder
	iconData  int64
}

// Open reads the app archive at p. It never runs anything inside it.
func Open(p string) (*appimage.Info, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, ErrNotArchive
	}
	format := Detect(abs)
	if format == "" {
		return nil, ErrNotArchive
	}

	base := FileBase(filepath.Base(abs))
	s := &scan{format: format, entries: map[string]*entry{}}
	s.addKey(cleanBase(base))
	err = walk(abs, format, nil, func(h *header, r io.Reader) error {
		if len(s.order) == 0 {
			// Likely the root folder; confirmed only once every entry is seen.
			first, _, _ := strings.Cut(h.Name, "/")
			s.folderKey = norm(cleanBase(strings.TrimSuffix(first, ".app")))
		}
		return s.add(h, r)
	})
	if err != nil {
		return nil, err
	}
	if len(s.order) == 0 {
		return nil, ErrNotArchive
	}

	info := &appimage.Info{Kind: appimage.KindArchive, Path: abs, Size: st.Size(), Format: format, Root: s.root()}
	if info.Root != "" {
		s.addKey(cleanBase(strings.TrimSuffix(info.Root, ".app")))
	}
	s.readDesktop(info)
	if info.Desktop != nil {
		s.addKey(info.Desktop.Get(desktop.MainSection, "Name"))
	}
	s.fillNames(info, base)
	s.addKey(info.Name)
	s.findPrograms(info)
	if len(info.Programs) == 0 {
		return nil, ErrNoProgram
	}
	// A script runs on whatever the archive's other programs are built for.
	common := s.commonArch()
	for i := range info.Programs {
		if info.Programs[i].Arch == "unknown" {
			info.Programs[i].Arch = common
		}
	}
	info.Program, info.Arch = info.Programs[0].Path, info.Programs[0].Arch
	s.readIcon(info)
	return info, nil
}

// SetProgram picks which of info.Programs starts the app.
func SetProgram(info *appimage.Info, rel string) bool {
	for _, p := range info.Programs {
		if p.Path == rel {
			info.Program, info.Arch = p.Path, p.Arch
			return true
		}
	}
	return false
}

func (s *scan) addKey(name string) {
	if k := norm(name); len(k) >= 2 {
		for _, have := range s.keys {
			if have == k {
				return
			}
		}
		s.keys = append(s.keys, k)
	}
}

func (s *scan) add(h *header, r io.Reader) error {
	e := &entry{header: *h}
	if _, seen := s.entries[h.Name]; !seen {
		s.order = append(s.order, h.Name)
	}
	s.entries[h.Name] = e // a later entry with the same name replaces it, as in tar
	if h.Type != typeFile {
		return nil
	}
	lower := strings.ToLower(h.Name)
	ext := path.Ext(lower)
	switch {
	case ext == ".desktop" && h.Size <= maxDesktop:
		e.data, _ = io.ReadAll(io.LimitReader(r, maxDesktop))
	case (ext == ".png" || ext == ".svg") && h.Size <= maxIcon && s.iconData+h.Size <= maxIconTotal && s.maybeIcon(lower):
		e.data, _ = io.ReadAll(io.LimitReader(r, maxIcon))
		s.iconData += int64(len(e.data))
	case h.Perm&0o111 != 0 || !h.PermKnown || ext == "" || ext == ".sh":
		e.head = make([]byte, headSize)
		n, _ := io.ReadFull(r, e.head)
		e.head = e.head[:n]
	}
	return nil
}

func (s *scan) maybeIcon(lower string) bool {
	if strings.Count(lower, "/") <= 3 || strings.Contains(lower, "icon") || strings.Contains(lower, "logo") || strings.Contains(lower, "pixmaps") {
		return true
	}
	k := iconKey(path.Base(lower))
	return s.matchKey(k) > 0 || (len(k) >= 3 && len(s.folderKey) >= 3 && (strings.HasPrefix(k, s.folderKey) || strings.HasPrefix(s.folderKey, k)))
}

// root is the folder every entry sits in, or "".
func (s *scan) root() string {
	first, _, _ := strings.Cut(s.order[0], "/")
	for _, name := range s.order {
		if name == first {
			if s.entries[name].Type != typeDir {
				return ""
			}
			continue
		}
		if !strings.HasPrefix(name, first+"/") {
			return ""
		}
	}
	return first
}

// rel returns the entries by their path inside the app's folder.
func (s *scan) rel(root string) map[string]*entry {
	out := make(map[string]*entry, len(s.entries))
	for name, e := range s.entries {
		if r, ok := stripRoot(name, root); ok {
			out[r] = e
		}
	}
	return out
}

// resolve follows symlinks inside the app's folder.
func resolve(files map[string]*entry, rel string) (*entry, string) {
	for range 16 {
		e := files[rel]
		if e == nil {
			return nil, ""
		}
		switch e.Type {
		case typeSymlink:
			if !insideLink(rel, e.Link) {
				return nil, ""
			}
			rel = path.Join(path.Dir(rel), e.Link)
		default:
			return e, rel
		}
	}
	return nil, ""
}

func (s *scan) readDesktop(info *appimage.Info) {
	best, bestScore := "", -1
	for _, name := range s.order {
		e := s.entries[name]
		if !strings.HasSuffix(name, ".desktop") || e.data == nil {
			continue
		}
		d := desktop.Parse(e.data)
		if d.Get(desktop.MainSection, "Name") == "" || d.Get(desktop.MainSection, "Exec") == "" {
			continue
		}
		if t := d.Get(desktop.MainSection, "Type"); t != "" && t != "Application" {
			continue
		}
		score := 10 - strings.Count(name, "/")
		if strings.Contains(name, "share/applications/") {
			score += 10
		}
		if strings.Contains(strings.ToLower(path.Base(name)), "uninstall") {
			score -= 20
		}
		if score > bestScore {
			best, bestScore = name, score
		}
	}
	if best != "" {
		info.DesktopName = path.Base(best)
		info.Desktop = desktop.Parse(s.entries[best].data)
	}
}

var linuxRe = regexp.MustCompile(`(?i)[-_.](linux|gnu|glibc|portable|bin|release|stable)$`)

// cleanBase trims architecture, platform and version words from a file or
// folder name.
func cleanBase(s string) string {
	for prev := ""; prev != s; {
		prev = s
		s = linuxRe.ReplaceAllString(appimage.TrimArch(s), "")
	}
	return s
}

func (s *scan) fillNames(info *appimage.Info, base string) {
	if d := info.Desktop; d != nil {
		info.Name = d.Get(desktop.MainSection, "Name")
		info.Comment = d.Get(desktop.MainSection, "Comment")
	}
	folder := strings.TrimSuffix(info.Root, ".app")
	if info.Name == "" {
		src := base
		if folder != "" {
			src = folder
		}
		info.Name = capitalize(appimage.NameFromFile(cleanBase(src)))
	}
	info.Version = appimage.VersionFromFile(cleanBase(base))
	if info.Version == "" && folder != "" {
		info.Version = appimage.VersionFromFile(cleanBase(folder))
	}
	id := strings.TrimSuffix(info.DesktopName, ".desktop")
	if id == "" {
		id = info.Name
	}
	info.ID = appimage.Slug(id)
}

func capitalize(s string) string {
	if s == "" || strings.ToLower(s) != s {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// helpers are programs shipped next to the app that aren't the app.
var helpers = map[string]bool{
	"chrome-sandbox": true, "chrome_crashpad_handler": true, "crashpad_handler": true,
	"crashreporter": true, "minidump-analyzer": true, "pingsender": true,
	"plugin-container": true, "glxtest": true, "vaapitest": true, "updater": true,
	"update": true, "uninstall": true, "uninstaller": true, "restarter": true,
	"fsnotifier": true, "fsnotifier64": true, "remote-dev-server": true, "inspect": true,
	"format": true, "ltedit": true, "jetbrains_client": true, "repair": true,
	"xdg-open": true, "xdg-mime": true, "xdg-settings": true, "default-browser-agent": true,
	"install": true, "installer": true, "setup": true, "postinst": true, "postrm": true,
	"preinst": true, "prerm": true, "configure": true, "build": true, "make": true,
	"env": true, "launcher-helper": true, "nacl_helper": true, "nacl_helper_bootstrap": true,
	"crash-handler": true, "crash_handler": true, "sandbox": true,
}

func isHelper(base string) bool {
	b := strings.ToLower(strings.TrimSuffix(base, ".sh"))
	return helpers[b] || strings.HasSuffix(b, "-helper") || strings.HasSuffix(b, "_helper") ||
		strings.HasSuffix(b, "-sandbox") || strings.Contains(b, ".so") || strings.HasPrefix(b, "lib") ||
		strings.HasPrefix(b, "uninstall") || strings.HasPrefix(b, "update") ||
		strings.Contains(b, "crash") || strings.HasSuffix(b, "test")
}

// programDir reports whether a program in dir could start the app.
func programDir(dir string) (bonus int, ok bool) {
	switch dir {
	case ".":
		return 8, true
	case "bin", "usr/bin", "usr/local/bin":
		return 6, true
	}
	return 0, false
}

func isELFProgram(h []byte) bool {
	if len(h) < 0x14 || !bytes.HasPrefix(h, []byte("\x7fELF")) {
		return false
	}
	var t uint16
	if h[5] == 2 {
		t = binary.BigEndian.Uint16(h[0x10:])
	} else {
		t = binary.LittleEndian.Uint16(h[0x10:])
	}
	return t == 2 || t == 3 // executable, or position-independent executable
}

func (s *scan) findPrograms(info *appimage.Info) {
	files := s.rel(info.Root)

	// A bundled .desktop file names the program outright.
	wanted := ""
	if info.Desktop != nil {
		wanted = path.Base(execProgram(info.Desktop.Get(desktop.MainSection, "Exec")))
	}

	type cand struct {
		appimage.Program
		score int
		named bool
	}
	var cs []cand
	for rel, e := range files {
		if e.Type != typeFile && e.Type != typeSymlink {
			continue
		}
		bonus, ok := programDir(path.Dir(rel))
		base := path.Base(rel)
		if !ok || isHelper(base) && s.matchKey(norm(strings.TrimSuffix(base, ".sh"))) < 100 {
			continue
		}
		target, _ := resolve(files, rel)
		if target == nil || target.Type != typeFile {
			continue
		}
		elf := isELFProgram(target.head)
		script := bytes.HasPrefix(target.head, []byte("#!"))
		if !elf && !script {
			continue
		}
		// Without an exec bit it's not meant to be run, unless the archive
		// didn't record permissions at all.
		if target.PermKnown && target.Perm&0o111 == 0 {
			continue
		}
		c := cand{Program: appimage.Program{Path: rel, Arch: "unknown"}, score: bonus}
		if elf {
			c.Arch = appimage.ELFArch(target.head)
			c.score += 10
		} else {
			c.score += 5
		}
		if strings.HasSuffix(base, ".sh") {
			c.score -= 2
		}
		switch {
		case wanted != "" && base == wanted:
			c.score += 1000
			c.named = true
		default:
			if m := s.matchKey(norm(strings.TrimSuffix(base, ".sh"))); m > 0 {
				c.score += m
				c.named = true
			}
		}
		cs = append(cs, c)
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].score != cs[j].score {
			return cs[i].score > cs[j].score
		}
		return cs[i].Path < cs[j].Path
	})
	if len(cs) > 12 {
		cs = cs[:12]
	}
	for _, c := range cs {
		info.Programs = append(info.Programs, c.Program)
	}
	info.Ambiguous = len(cs) > 1 && (!cs[0].named || cs[0].score == cs[1].score)
}

// execProgram returns the program in a desktop file's Exec value.
func execProgram(exec string) string {
	exec = strings.TrimSpace(exec)
	if strings.HasPrefix(exec, `"`) {
		if end := strings.Index(exec[1:], `"`); end >= 0 {
			return exec[1 : end+1]
		}
	}
	prog, _, _ := strings.Cut(exec, " ")
	return prog
}

// matchKey scores how well a normalised name matches the app's names.
func (s *scan) matchKey(n string) int {
	if len(n) < 2 {
		return 0
	}
	best := 0
	for _, k := range s.keys {
		switch {
		case n == k:
			return 100
		case len(n) >= 3 && len(k) >= 3 && (strings.HasPrefix(k, n) || strings.HasPrefix(n, k)):
			best = 50
		}
	}
	return best
}

// commonArch is the architecture most ELF files in the archive are built for.
func (s *scan) commonArch() string {
	count := map[string]int{}
	for _, e := range s.entries {
		if isELFProgram(e.head) {
			count[appimage.ELFArch(e.head)]++
		}
	}
	best, n := "unknown", 0
	for a, c := range count {
		if a != "unknown" && (c > n || (c == n && a < best)) {
			best, n = a, c
		}
	}
	return best
}

var sizeSuffix = regexp.MustCompile(`[-_.]?\d+(x\d+)?$`)

// iconKey normalises an icon file name: "default128.png" -> "default".
func iconKey(base string) string {
	b := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(base), ".png"), ".svg")
	if t := sizeSuffix.ReplaceAllString(b, ""); t != "" {
		b = t
	}
	return norm(b)
}

func (s *scan) readIcon(info *appimage.Info) {
	files := s.rel(info.Root)
	want := ""
	if info.Desktop != nil {
		v := info.Desktop.Get(desktop.MainSection, "Icon")
		want = strings.TrimSuffix(strings.TrimSuffix(path.Base(v), ".png"), ".svg")
	}
	prog := norm(strings.TrimSuffix(path.Base(info.Program), ".sh"))

	bestScore := 0
	for rel, e := range files {
		if e.data == nil || strings.HasSuffix(rel, ".desktop") {
			continue
		}
		ext := appimage.SniffIcon(e.data)
		if ext == "" {
			continue
		}
		size := 513 // scalable
		if ext == ".png" {
			w, h := pngSize(e.data)
			if w != h || w < 32 {
				continue
			}
			size = min(w, 512)
		}
		base := path.Base(rel)
		lower := strings.ToLower(rel)
		score := 0
		switch k := iconKey(base); {
		case want != "" && strings.TrimSuffix(strings.TrimSuffix(base, ".png"), ".svg") == want:
			score = 1000
		case k == prog || s.matchKey(k) == 100:
			score = 500
		case s.matchKey(k) > 0:
			score = 300
		}
		if strings.Contains(lower, "icon") {
			score += 100
		} else if strings.Contains(lower, "logo") {
			score += 80
		}
		if score == 0 {
			continue // an image, but nothing says it's the app's icon
		}
		score += size
		if score > bestScore {
			bestScore, info.Icon, info.IconExt = score, e.data, ext
		}
	}
}

func pngSize(b []byte) (int, int) {
	if len(b) < 24 || string(b[12:16]) != "IHDR" {
		return 0, 0
	}
	return int(binary.BigEndian.Uint32(b[16:])), int(binary.BigEndian.Uint32(b[20:]))
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var archiveExts = []string{".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.bz2", ".tbz2", ".tbz", ".tar.zst", ".tzst", ".tar", ".zip"}

// FileBase strips an archive extension such as ".tar.gz" from a file name.
func FileBase(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range archiveExts {
		if strings.HasSuffix(lower, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// HasArchiveExt reports whether a file name ends in an archive extension.
func HasArchiveExt(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range archiveExts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}
