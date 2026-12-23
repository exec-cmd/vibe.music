package player

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Track struct {
	Path, Title, Artist, Album, Genre, Dir string
	Seconds                                float64
	Stamp                                  int64
	Size                                   int64
}

type Source struct {
	ID       string
	Kind     string // "favorites", "m3u", "playlist", "dir"
	Name     string
	Sub      string
	Tracks   []string
	Duration float64
}

type State struct {
	Root, Agent, Current  string
	Theme                 string
	Transparency          int
	SurfaceTint           int
	FrameStyle            int
	BarStyle              int
	CoverMode             int
	Volume, Repeat, Stage int
	Shuffled              bool
	AutoIdentify          bool
	Position              float64
	SelectedSources       []string
	Collection            []string
	OriginalOrder         []string
	Favorites             []string
	Lists                 map[string][]string
	Cache                 map[string]Track
}

func (s *State) clearSession() {
	s.SelectedSources = nil
	s.Collection = nil
	s.OriginalOrder = nil
	s.Shuffled = false
	s.Current = ""
	s.Position = 0
}

func readState(file string) (State, error) {
	d, _ := os.UserHomeDir()
	root := filepath.Join(d, "Music")
	if b, e := exec.Command("xdg-user-dir", "MUSIC").Output(); e == nil && strings.TrimSpace(string(b)) != d && filepath.IsAbs(strings.TrimSpace(string(b))) {
		root = strings.TrimSpace(string(b))
	}
	s := State{
		Root:        root,
		Agent:       defaultAgent(),
		Theme:       "Obsidian Studio",
		SurfaceTint: 2,
		Volume:      70,
		Lists:       map[string][]string{},
		Cache:       map[string]Track{},
	}
	b, e := os.ReadFile(file)
	if errors.Is(e, fs.ErrNotExist) {
		return s, nil
	}
	if e != nil {
		return s, e
	}
	if e = json.Unmarshal(b, &s); e != nil {
		return s, e
	}
	if s.Lists == nil {
		s.Lists = map[string][]string{}
	}
	if s.Cache == nil {
		s.Cache = map[string]Track{}
	}
	if s.Theme == "" {
		s.Theme = "Obsidian Studio"
	}
	if s.Agent == "" || !slices.Contains(agents, s.Agent) {
		s.Agent = defaultAgent()
	}
	s.Transparency = max(0, min(len(transparencyNames)-1, s.Transparency))
	s.SurfaceTint = max(0, min(4, s.SurfaceTint))
	s.FrameStyle = max(0, min(len(frameStyleNames)-1, s.FrameStyle))
	s.BarStyle = max(0, min(len(barStyleNames)-1, s.BarStyle))
	s.CoverMode = max(0, min(len(coverModeNames)-1, s.CoverMode))
	s.Stage = max(0, min(len(stageNames)-1, s.Stage))
	s.Repeat = max(0, min(2, s.Repeat))
	s.Volume = max(0, min(100, s.Volume))
	s.clearSession()
	return s, nil
}

func (s State) save(file string) error {
	if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		return e
	}
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(file), "state-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), file)
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
}

func stem(p string) string { return strings.TrimSuffix(p, filepath.Ext(p)) }

func probe(p string) Track {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration:format_tags=artist,title,album,genre", "-of", "json", p).Output()
	var data struct {
		Format struct {
			Duration string
			Tags     struct{ Title, Artist, Album, Genre string }
		}
	}
	json.Unmarshal(b, &data)
	t := data.Format.Tags
	sec, _ := strconv.ParseFloat(data.Format.Duration, 64)
	return Track{Title: clean(t.Title), Artist: clean(t.Artist), Album: clean(t.Album), Genre: clean(t.Genre), Seconds: sec}
}

type catalog struct {
	tracks map[string]Track
	paths  []string
	dirs   []string
	m3us   map[string][]string
	err    error
}

func isAudioExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp3", ".flac", ".wav", ".aac", ".ogg", ".opus", ".m4a", ".alac", ".aiff", ".wma", ".webm":
		return true
	}
	return false
}

func scan(root string, cache map[string]Track) catalog {
	c := catalog{tracks: map[string]Track{}, m3us: map[string][]string{}}
	dirSeen := map[string]bool{}
	var rawM3Us []string
	c.err = filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == root {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".m3u" || ext == ".m3u8" || ext == ".pls" {
			if rel, err := filepath.Rel(root, p); err == nil {
				rawM3Us = append(rawM3Us, filepath.ToSlash(rel))
			}
			return nil
		}
		if !isAudioExt(ext) {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		t, ok := cache[rel]
		if !ok || t.Stamp != info.ModTime().UnixNano() || t.Size != info.Size() {
			t = probe(p)
			t.Path = rel
			t.Dir = dir
			t.Stamp = info.ModTime().UnixNano()
			t.Size = info.Size()
			if t.Title == "" {
				t.Title = clean(stem(d.Name()))
				if a, b, ok := strings.Cut(t.Title, " — "); ok {
					t.Title = strings.TrimSpace(b)
					if t.Artist == "" {
						t.Artist = strings.TrimSpace(a)
					}
				} else if a, b, ok := strings.Cut(t.Title, " - "); ok {
					t.Title = strings.TrimSpace(b)
					if t.Artist == "" {
						t.Artist = strings.TrimSpace(a)
					}
				}
			}
			if g, _, ok := strings.Cut(rel, "/"); ok && t.Genre == "" {
				t.Genre = g
			}
			if t.Genre == "" {
				t.Genre = "Uncategorized"
			}
		} else if t.Dir == "" {
			t.Dir = dir
		}
		c.paths = append(c.paths, rel)
		c.tracks[rel] = t
		if !dirSeen[dir] {
			dirSeen[dir] = true
			c.dirs = append(c.dirs, dir)
		}
		return nil
	})
	slices.Sort(c.paths)
	slices.Sort(c.dirs)
	for _, relM3U := range rawM3Us {
		tracks := parsePlaylistFile(root, relM3U, c.tracks)
		if len(tracks) > 0 {
			c.m3us[relM3U] = tracks
		}
	}
	return c
}

func resolvePlaylistEntry(root, baseDir, raw string, known map[string]Track) string {
	line := strings.TrimSpace(raw)
	line = strings.TrimPrefix(line, "\ufeff")
	if line == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(line), "file://") {
		if u, err := url.Parse(line); err == nil {
			line = u.Path
		} else {
			line = strings.TrimPrefix(line, "file://")
		}
	}
	if unesc, err := url.PathUnescape(line); err == nil && unesc != "" {
		line = unesc
	}
	if strings.HasPrefix(line, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			line = filepath.Join(home, line[2:])
		}
	}
	line = strings.ReplaceAll(line, "\\", "/")
	var candidates []string
	if filepath.IsAbs(line) {
		candidates = append(candidates, filepath.Clean(line))
	} else {
		candidates = append(candidates,
			filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(line))),
			filepath.Clean(filepath.Join(root, filepath.FromSlash(line))),
		)
	}
	for _, target := range candidates {
		rel, err := filepath.Rel(root, target)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		rel = filepath.ToSlash(rel)
		if _, ok := known[rel]; ok {
			return rel
		}
	}
	return ""
}

func parsePlaylistFile(root, relFile string, known map[string]Track) []string {
	f, e := os.Open(filepath.Join(root, filepath.FromSlash(relFile)))
	if e != nil {
		return nil
	}
	defer f.Close()
	baseDir := filepath.Dir(filepath.Join(root, filepath.FromSlash(relFile)))
	isPLS := strings.EqualFold(filepath.Ext(relFile), ".pls")
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "\ufeff")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if isPLS {
			k, v, ok := strings.Cut(line, "=")
			if !ok || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(k)), "file") {
				continue
			}
			line = strings.TrimSpace(v)
		}
		if rel := resolvePlaylistEntry(root, baseDir, line, known); rel != "" {
			out = add(out, rel)
		}
	}
	return out
}

func exportM3U(root, name string, tracks []string) error {
	cleanName := clean(name)
	if !valid(cleanName) {
		return errors.New("invalid playlist name")
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, p := range tracks {
		b.WriteString(filepath.ToSlash(p))
		b.WriteByte('\n')
	}
	return put(root, cleanName+".m3u", strings.NewReader(b.String()))
}

var sides = []string{".lrc", ".txt", ".jpg", ".jpeg", ".png", ".webp"}

func move(dir, from, to string) error {
	r, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer r.Close()
	from = filepath.FromSlash(from)
	to = filepath.FromSlash(to)
	if !filepath.IsLocal(to) || !filepath.IsLocal(from) {
		return fs.ErrInvalid
	}
	if e = r.MkdirAll(filepath.Dir(to), 0755); e != nil {
		return e
	}
	pairs := [][2]string{{from, to}}
	for _, ext := range sides {
		a, b := stem(from)+ext, stem(to)+ext
		if _, e = r.Lstat(a); e == nil {
			pairs = append(pairs, [2]string{a, b})
		} else if !errors.Is(e, fs.ErrNotExist) {
			return e
		}
	}
	for i, p := range pairs {
		if e = r.Link(p[0], p[1]); e != nil {
			for _, prev := range pairs[:i] {
				r.Remove(prev[1])
			}
			return fmt.Errorf("move failed: %w", e)
		}
	}
	for _, p := range pairs {
		if e = r.Remove(p[0]); e != nil {
			return e
		}
	}
	return nil
}

func add(list []string, p string) []string {
	if p != "" && !slices.Contains(list, p) {
		return append(list, p)
	}
	return list
}

func drop(list []string, p string) []string {
	return slices.DeleteFunc(list, func(v string) bool { return v == p })
}

func (s *State) replace(a, b string) {
	a, b = filepath.ToSlash(a), filepath.ToSlash(b)
	if s.Current == a {
		s.Current = b
	}
	fix := func(l []string) {
		for i, p := range l {
			if p == a {
				l[i] = b
			}
		}
	}
	fix(s.Collection)
	fix(s.OriginalOrder)
	fix(s.Favorites)
	for _, l := range s.Lists {
		fix(l)
	}
}
