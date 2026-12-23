package player

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

type event struct {
	Event, Name, Reason string
	Data                any
}

type stream struct {
	*os.File
	events chan event
	done   chan struct{}
	exited chan struct{}
	cmd    *exec.Cmd
}

func play(p string, sec float64, vol int) (*stream, error) {
	fd, e := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	child := os.NewFile(uintptr(fd[1]), "mpv")
	defer child.Close()
	s := &stream{File: os.NewFile(uintptr(fd[0]), "ipc"), events: make(chan event, 32), done: make(chan struct{}), exited: make(chan struct{})}
	c := exec.Command("mpv",
		"--no-config",
		"--vo=null",
		"--no-video",
		"--no-terminal",
		"--audio-display=no",
		"--input-ipc-client=fd://3",
		fmt.Sprintf("--volume=%d", vol),
		fmt.Sprintf("--start=%.3f", sec),
		"--no-osc",
		"--no-ytdl",
		"--no-load-stats-overlay",
		"--sub-auto=no",
		"--sid=no",
		"--",
		p,
	)
	c.ExtraFiles = []*os.File{child}
	if e = c.Start(); e != nil {
		s.Close()
		return nil, e
	}
	s.cmd = c
	go func() {
		defer close(s.events)
		sc := bufio.NewScanner(s)
		for sc.Scan() {
			var msg event
			if json.Unmarshal(sc.Bytes(), &msg) == nil && (msg.Event == "end-file" || msg.Name == "time-pos" || msg.Name == "duration") {
				select {
				case s.events <- msg:
				case <-s.done:
					return
				}
			}
		}
	}()
	go func() {
		c.Wait()
		close(s.exited)
	}()
	s.send("observe_property", 1, "time-pos")
	s.send("observe_property", 2, "duration")
	return s, nil
}

func (s *stream) send(args ...any) {
	if s != nil {
		json.NewEncoder(s).Encode(map[string]any{"command": args})
	}
}

func (s *stream) stop() {
	if s == nil {
		return
	}
	close(s.done)
	s.send("quit")
	syscall.Shutdown(int(s.Fd()), syscall.SHUT_RDWR)
	s.Close()
	select {
	case <-s.exited:
		return
	case <-time.After(150 * time.Millisecond):
	}
	if s.cmd != nil && s.cmd.Process != nil {
		s.cmd.Process.Kill()
		<-s.exited
	}
}

type tick struct{}

type samples struct {
	source *stream
	start  float64
	pcm    []byte
}

func analyze(ctx context.Context, s *stream, path string, pos float64) tea.Cmd {
	return func() tea.Msg {
		b, _ := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", fmt.Sprintf("%.3f", pos), "-i", path, "-t", "12", "-vn", "-ac", "1", "-ar", "8000", "-f", "u8", "-").Output()
		return samples{s, pos, b}
	}
}

func (a samples) bands(pos float64) [32]float64 {
	var v [32]float64
	start := int((pos - a.start) * 8000)
	if start < 0 || start+256 > len(a.pcm) {
		return v
	}
	for i := range v {
		f := 2 * math.Cos(2*math.Pi*float64(1+i+i*i/11)/256)
		var u, w float64
		for _, b := range a.pcm[start : start+256] {
			u, w = float64(b)-128+f*u-w, u
		}
		v[i] = min(1, math.Sqrt(max(0, u*u+w*w-f*u*w))/1300)
	}
	return v
}

type lyric struct {
	At   float64
	Text string
}

type art struct {
	Path        string
	RGB         []byte
	PNG         []byte
	W, H        int
	Accent      RGB
	Accent2     RGB
	HasColor    bool
	Lines       []lyric
	LyricSource string
	CoverSource string
}

var stamp = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
var metaTag = regexp.MustCompile(`^\[[a-zA-Z]{2,}:[^\]]*\]$`)

func lyrics(text string) []lyric {
	var lines []lyric
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || metaTag.MatchString(line) {
			continue
		}
		tags := stamp.FindAllStringSubmatch(line, -1)
		words := clean(stamp.ReplaceAllString(line, ""))
		if words == "" {
			continue
		}
		if len(tags) == 0 {
			lines = append(lines, lyric{-1, words})
		}
		for _, tag := range tags {
			m, _ := strconv.Atoi(tag[1])
			s, _ := strconv.ParseFloat(tag[2], 64)
			lines = append(lines, lyric{float64(m*60) + s, words})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
	return lines
}

func normTokens(s string) []string {
	s = strings.ToLower(s)
	var out []string
	var cur strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func fuzzyScore(a, b string) float64 {
	ta, tb := normTokens(a), normTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	set := map[string]bool{}
	for _, w := range ta {
		set[w] = true
	}
	hits := 0
	for _, w := range tb {
		if set[w] {
			hits++
		}
	}
	return float64(hits) / float64(max(len(ta), len(tb)))
}

func findLyrics(fullPath string, t Track) ([]lyric, string) {
	return findLyricsCtx(context.Background(), fullPath, t)
}

func findLyricsCtx(ctx context.Context, fullPath string, t Track) ([]lyric, string) {
	if ctx.Err() != nil {
		return nil, ""
	}
	// 1. Exact stem match (.lrc then .txt)
	for _, ext := range []string{".lrc", ".txt"} {
		if b, e := os.ReadFile(stem(fullPath) + ext); e == nil {
			if l := lyrics(string(b)); len(l) > 0 {
				if ext == ".lrc" {
					return l, "Synced (.lrc)"
				}
				return l, "Plain (.txt)"
			}
		}
	}
	// 2. kew-style fuzzy match in the same directory
	dir := filepath.Dir(fullPath)
	entries, err := os.ReadDir(dir)
	if err == nil {
		baseStem := stem(filepath.Base(fullPath))
		var bestFile string
		bestScore := 0.64
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(ent.Name()))
			if ext != ".lrc" && ext != ".txt" {
				continue
			}
			candStem := stem(ent.Name())
			sc := max(fuzzyScore(baseStem, candStem), fuzzyScore(t.Title, candStem))
			if t.Artist != "" {
				sc = max(sc, fuzzyScore(t.Artist+" "+t.Title, candStem))
			}
			if ext == ".lrc" {
				sc += 0.05
			}
			if sc > bestScore {
				bestScore = sc
				bestFile = filepath.Join(dir, ent.Name())
			}
		}
		if bestFile != "" {
			if b, e := os.ReadFile(bestFile); e == nil {
				if l := lyrics(string(b)); len(l) > 0 {
					return l, "Fuzzy (" + filepath.Base(bestFile) + ")"
				}
			}
		}
	}
	// 3. Embedded audio metadata tags via ffprobe
	if ctx.Err() != nil {
		return nil, ""
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(pctx, "ffprobe", "-v", "error", "-show_entries", "format_tags:stream_tags", "-of", "json", fullPath).Output()
	if len(b) > 0 {
		var meta struct {
			Format  struct{ Tags map[string]string }
			Streams []struct{ Tags map[string]string }
		}
		if json.Unmarshal(b, &meta) == nil {
			check := func(tags map[string]string) string {
				for k, v := range tags {
					kl := strings.ToLower(k)
					if (strings.Contains(kl, "lyric") || kl == "uslt" || kl == "sylt") && strings.TrimSpace(v) != "" {
						return v
					}
				}
				return ""
			}
			raw := check(meta.Format.Tags)
			if raw == "" {
				for _, st := range meta.Streams {
					if raw = check(st.Tags); raw != "" {
						break
					}
				}
			}
			if raw != "" {
				if l := lyrics(raw); len(l) > 0 {
					return l, "Embedded tag"
				}
			}
		}
	}
	return nil, ""
}

const coverSize = 64

func loadArt(ctx context.Context, root, path string, t Track) tea.Cmd {
	if path == "" {
		return nil
	}
	return func() tea.Msg {
		a := art{Path: path, W: coverSize, H: coverSize}
		if ctx.Err() != nil {
			return a
		}
		p := filepath.Join(root, filepath.FromSlash(path))
		a.Lines, a.LyricSource = findLyricsCtx(ctx, p, t)
		if ctx.Err() != nil {
			return a
		}

		type cand struct {
			file, label string
		}
		dir := filepath.Dir(p)
		candidates := []cand{
			{stem(p) + ".jpg", "Track cover"},
			{stem(p) + ".jpeg", "Track cover"},
			{stem(p) + ".png", "Track cover"},
			{stem(p) + ".webp", "Track cover"},
			{filepath.Join(dir, "cover.jpg"), "Folder cover"},
			{filepath.Join(dir, "cover.png"), "Folder cover"},
			{filepath.Join(dir, "folder.jpg"), "Folder cover"},
			{filepath.Join(dir, "folder.png"), "Folder cover"},
			{filepath.Join(dir, "front.jpg"), "Folder cover"},
			{filepath.Join(dir, "album.jpg"), "Folder cover"},
			{p, "Embedded art"},
		}
		for _, c := range candidates {
			if ctx.Err() != nil {
				break
			}
			st, e := os.Stat(c.file)
			if e != nil || !st.Mode().IsRegular() {
				continue
			}
			rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			raw, _ := exec.CommandContext(rctx, "ffmpeg", "-v", "error", "-i", c.file, "-an", "-frames:v", "1",
				"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", coverSize, coverSize, coverSize, coverSize),
				"-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
			cancel()
			if ctx.Err() != nil {
				break
			}
			if len(raw) == coverSize*coverSize*3 {
				a.RGB = raw
				a.CoverSource = c.label
				a.Accent, a.Accent2, a.HasColor = extractDominantColors(raw)
				pctx, pcancel := context.WithTimeout(ctx, 4*time.Second)
				pngBytes, _ := exec.CommandContext(pctx, "ffmpeg", "-v", "error", "-i", c.file, "-an", "-frames:v", "1",
					"-vf", "scale=384:384:force_original_aspect_ratio=increase,crop=384:384",
					"-c:v", "png", "-f", "image2pipe", "-").Output()
				pcancel()
				if len(pngBytes) > 0 {
					a.PNG = pngBytes
				}
				break
			}
		}
		return a
	}
}
