package player

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type mediaUpdate struct {
	JobID     int
	Label     string
	Done      int
	Total     int
	Current   string
	Saved     int
	Skipped   int
	Failed    int
	Finished  bool
	Err       error
	ReloadArt bool
	Rescan    bool
}

func waitMedia(ch <-chan mediaUpdate) tea.Cmd {
	return func() tea.Msg {
		u, ok := <-ch
		if !ok {
			return nil
		}
		return u
	}
}

func fetchURL(ctx context.Context, u string) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", u, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "vibe.music/0.1.0")
	res, e := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if e != nil {
		return nil, fmt.Errorf("%s unreachable — check network", req.URL.Hostname())
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New(res.Status)
	}
	const maxResponseBytes = 8 << 20
	data, e := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if e != nil {
		return nil, e
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("response exceeds %d byte limit", maxResponseBytes)
	}
	return data, nil
}

func fetchCoverImage(ctx context.Context, artist, title, album string) ([]byte, string, error) {
	term := strings.TrimSpace(artist + " " + title)
	if term == "" {
		term = strings.TrimSpace(album)
	}
	if term == "" {
		return nil, "", errors.New("missing track metadata")
	}

	// 1. iTunes Search API
	data, err := fetchURL(ctx, "https://itunes.apple.com/search?entity=song&limit=3&term="+url.QueryEscape(term))
	if err == nil {
		var obj struct {
			Results []struct{ ArtworkUrl100 string }
		}
		if json.Unmarshal(data, &obj) == nil && len(obj.Results) > 0 {
			for _, res := range obj.Results {
				u, e := url.Parse(res.ArtworkUrl100)
				if e != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".mzstatic.com") {
					continue
				}
				hi := strings.Replace(u.String(), "100x100", "600x600", 1)
				img, e := fetchURL(ctx, hi)
				if e == nil {
					if ext, ok := imageExt(img); ok {
						return img, ext, nil
					}
				}
			}
		}
	}

	// 2. Fallback: Deezer API
	dzData, dzErr := fetchURL(ctx, "https://api.deezer.com/search?limit=1&q="+url.QueryEscape(term))
	if dzErr == nil {
		var dz struct {
			Data []struct {
				Album struct {
					CoverBig    string `json:"cover_big"`
					CoverMedium string `json:"cover_medium"`
				} `json:"album"`
			} `json:"data"`
		}
		if json.Unmarshal(dzData, &dz) == nil && len(dz.Data) > 0 {
			imgURL := dz.Data[0].Album.CoverBig
			if imgURL == "" {
				imgURL = dz.Data[0].Album.CoverMedium
			}
			if u, e := url.Parse(imgURL); e == nil && u.Scheme == "https" {
				if img, e := fetchURL(ctx, u.String()); e == nil {
					if ext, ok := imageExt(img); ok {
						return img, ext, nil
					}
				}
			}
		}
	}

	if err != nil {
		return nil, "", err
	}
	return nil, "", errors.New("cover art not found")
}

func imageExt(b []byte) (string, bool) {
	ct := http.DetectContentType(b)
	switch ct {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	}
	return "", false
}

func hasTrackCover(root, relPath string) bool {
	p := filepath.Join(root, filepath.FromSlash(relPath))
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
		if st, e := os.Stat(stem(p) + ext); e == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func hasTrackLyrics(root, relPath string) bool {
	p := filepath.Join(root, filepath.FromSlash(relPath))
	for _, ext := range []string{".lrc", ".txt"} {
		if st, e := os.Stat(stem(p) + ext); e == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

var noisyTitleIDRe = regexp.MustCompile(`[\[\(][A-Za-z0-9_-]{11}[\]\)]`)

func isUncertainTrack(t Track) bool {
	artist := strings.ToLower(strings.TrimSpace(t.Artist))
	title := strings.ToLower(strings.TrimSpace(t.Title))
	if artist == "" || title == "" {
		return true
	}
	genericArtists := []string{"unknown", "unknown artist", "various", "various artists", "audio", "track", "music", "va"}
	for _, g := range genericArtists {
		if artist == g {
			return true
		}
	}
	noisyPatterns := []string{
		"official video", "official audio", "official music video", "lyric video",
		"[mv]", "(mv)", "m/v", "320kbps", "128kbps", "ytmp3", "audiotrack", "audio track",
		"hd video", "full audio", "visualizer",
	}
	for _, pat := range noisyPatterns {
		if strings.Contains(title, pat) || strings.Contains(artist, pat) {
			return true
		}
	}
	if strings.HasPrefix(title, "track 0") || strings.HasPrefix(title, "audio 0") || noisyTitleIDRe.MatchString(t.Title) {
		return true
	}
	return false
}

func saveTrackCoverWithTrack(ctx context.Context, root, relPath string, lookup Track) (bool, error) {
	if hasTrackCover(root, relPath) {
		return false, nil
	}
	img, ext, err := fetchCoverImage(ctx, lookup.Artist, lookup.Title, lookup.Album)
	if err != nil {
		return false, err
	}
	dest := stem(filepath.FromSlash(relPath)) + ext
	if err := put(root, dest, bytes.NewReader(img)); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func hasFolderCover(root, relDir string) bool {
	dir := root
	if relDir != "" && relDir != "." {
		dir = filepath.Join(root, filepath.FromSlash(relDir))
	}
	for _, name := range []string{"cover.jpg", "cover.png", "folder.jpg", "folder.png", "front.jpg"} {
		if st, e := os.Stat(filepath.Join(dir, name)); e == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func fetchLyricsDirect(ctx context.Context, root, relPath string, t Track) (string, error) {
	p := filepath.Join(root, filepath.FromSlash(relPath))
	for _, ext := range []string{".lrc", ".txt"} {
		if st, e := os.Stat(stem(p) + ext); e == nil && st.Mode().IsRegular() {
			return "", errors.New("lyrics file already exists")
		}
	}
	q := "https://lrclib.net/api/get?artist_name=" + url.QueryEscape(t.Artist) + "&track_name=" + url.QueryEscape(t.Title)
	data, err := fetchURL(ctx, q)
	var synced, plain string
	if err == nil {
		var l struct{ SyncedLyrics, PlainLyrics string }
		if json.Unmarshal(data, &l) == nil {
			synced, plain = l.SyncedLyrics, l.PlainLyrics
		}
	}
	if synced == "" && plain == "" {
		// Fallback to LRCLIB search endpoint
		sdata, serr := fetchURL(ctx, "https://lrclib.net/api/search?q="+url.QueryEscape(strings.TrimSpace(t.Artist+" "+t.Title)))
		if serr != nil && err != nil {
			return "", err
		}
		if serr == nil {
			var list []struct{ SyncedLyrics, PlainLyrics string }
			if json.Unmarshal(sdata, &list) == nil && len(list) > 0 {
				synced, plain = list[0].SyncedLyrics, list[0].PlainLyrics
			}
		}
	}
	ext := ".lrc"
	body := synced
	if strings.TrimSpace(body) == "" {
		ext = ".txt"
		body = plain
	}
	if strings.TrimSpace(body) == "" {
		return "", errors.New("lyrics not found on LRCLIB")
	}
	dest := stem(filepath.FromSlash(relPath)) + ext
	if err := put(root, dest, strings.NewReader(body)); err != nil {
		return "", err
	}
	if ext == ".lrc" {
		return "Saved synced lyrics (.lrc)", nil
	}
	return "Saved plain lyrics (.txt)", nil
}

func downloadSingleCover(ctx context.Context, root string, t Track) (bool, error) {
	return saveTrackCoverWithTrack(ctx, root, t.Path, t)
}

func downloadSingleCoverWithFallback(ctx context.Context, root string, t Track, agentName string, onStatus func(string)) (saved bool, usedAI bool, err error) {
	if hasTrackCover(root, t.Path) {
		return false, false, nil
	}
	uncertain := isUncertainTrack(t)
	directTried := false
	if !uncertain {
		directTried = true
		saved, err = saveTrackCoverWithTrack(ctx, root, t.Path, t)
		if saved || (err != nil && strings.Contains(err.Error(), "unreachable")) {
			return saved, false, err
		}
	}
	if agentName != "" && agentInstalled(agentName) {
		if onStatus != nil {
			onStatus("AI identifying: " + label(t))
		}
		if ids, aerr := identifyTracksWithAI(ctx, agentName, []Track{t}, "", nil); aerr == nil {
			if ident, ok := ids[t.Path]; ok {
				lookup := t
				if ident.Artist != "" {
					lookup.Artist = ident.Artist
				}
				if ident.Title != "" {
					lookup.Title = ident.Title
				}
				if ident.Album != "" {
					lookup.Album = ident.Album
				}
				saved, err = saveTrackCoverWithTrack(ctx, root, t.Path, lookup)
				if saved {
					return true, true, nil
				}
				if err != nil && strings.Contains(err.Error(), "unreachable") {
					return false, true, err
				}
				usedAI = true
			}
		}
	}
	if !directTried {
		saved, err = saveTrackCoverWithTrack(ctx, root, t.Path, t)
		return saved, usedAI, err
	}
	return false, usedAI, err
}

func isSingleAlbumFolder(tracks []Track) (string, bool) {
	if len(tracks) < 2 {
		return "", false
	}
	album := ""
	for _, t := range tracks {
		a := strings.TrimSpace(t.Album)
		if a == "" {
			return "", false
		}
		if album == "" {
			album = a
		} else if !strings.EqualFold(album, a) {
			return "", false
		}
	}
	return album, album != ""
}

func startCoverDownload(ctx context.Context, jobID int, root, relDir string, tracks []Track, singleTrack bool, agentName string) <-chan mediaUpdate {
	ch := make(chan mediaUpdate, 16)
	go func() {
		defer close(ch)
		if singleTrack {
			t := tracks[0]
			ch <- mediaUpdate{JobID: jobID, Label: "Cover download", Done: 0, Total: 1, Current: label(t)}
			saved, usedAI, err := downloadSingleCoverWithFallback(ctx, root, t, agentName, func(msg string) {
				ch <- mediaUpdate{JobID: jobID, Label: "Cover download", Done: 0, Total: 1, Current: msg}
			})
			cur := label(t)
			if usedAI && saved {
				cur += " (AI identified)"
			}
			u := mediaUpdate{JobID: jobID, Label: "Cover download", Done: 1, Total: 1, Current: cur, Finished: true, Err: err, ReloadArt: saved}
			if saved {
				u.Saved = 1
			} else if err == nil {
				u.Skipped = 1
			} else {
				u.Failed = 1
			}
			ch <- u
			return
		}

		// Directory cover download: single-album folder -> cover.jpg; mixed folder -> per-track covers
		if album, ok := isSingleAlbumFolder(tracks); ok {
			ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 0, Total: 1, Current: album}
			if hasFolderCover(root, relDir) {
				ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 1, Total: 1, Current: album, Skipped: 1, Finished: true}
				return
			}
			ref := tracks[0]
			img, ext, err := fetchCoverImage(ctx, ref.Artist, album, album)
			if err != nil && !strings.Contains(err.Error(), "unreachable") {
				img, ext, err = fetchCoverImage(ctx, ref.Artist, ref.Title, album)
			}
			if err != nil && !strings.Contains(err.Error(), "unreachable") && agentName != "" && agentInstalled(agentName) {
				ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 0, Total: 1, Current: "AI identifying: " + album}
				if ids, aerr := identifyTracksWithAI(ctx, agentName, []Track{ref}, "Album: "+album, nil); aerr == nil {
					if ident, ok := ids[ref.Path]; ok {
						a := ident.Album
						if a == "" {
							a = ident.Title
						}
						img, ext, err = fetchCoverImage(ctx, ident.Artist, a, a)
					}
				}
			}
			if err != nil {
				ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 1, Total: 1, Current: album, Failed: 1, Finished: true, Err: err}
				return
			}
			dest := "cover" + ext
			if relDir != "" && relDir != "." {
				dest = filepath.Join(filepath.FromSlash(relDir), "cover"+ext)
			}
			if err := put(root, dest, bytes.NewReader(img)); err != nil {
				if errors.Is(err, os.ErrExist) {
					ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 1, Total: 1, Current: album, Skipped: 1, Finished: true}
					return
				}
				ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 1, Total: 1, Current: album, Failed: 1, Finished: true, Err: err}
				return
			}
			ch <- mediaUpdate{JobID: jobID, Label: "Directory cover", Done: 1, Total: 1, Current: album, Saved: 1, Finished: true, ReloadArt: true}
			return
		}

		total := len(tracks)
		saved, skipped, failed := 0, 0, 0
		var lastErr error
		for i, t := range tracks {
			if ctx.Err() != nil {
				lastErr = errors.New("cover download cancelled")
				break
			}
			ch <- mediaUpdate{JobID: jobID, Label: "Directory covers", Done: i, Total: total, Current: label(t), Saved: saved, Skipped: skipped, Failed: failed}
			ok, _, err := downloadSingleCoverWithFallback(ctx, root, t, agentName, func(msg string) {
				ch <- mediaUpdate{JobID: jobID, Label: "Directory covers", Done: i, Total: total, Current: msg, Saved: saved, Skipped: skipped, Failed: failed}
			})
			if err != nil {
				failed++
				lastErr = err
			} else if ok {
				saved++
			} else {
				skipped++
			}
		}
		ch <- mediaUpdate{
			JobID: jobID, Label: "Directory covers", Done: total, Total: total,
			Saved: saved, Skipped: skipped, Failed: failed, Finished: true,
			Err: lastErr, ReloadArt: saved > 0,
		}
	}()
	return ch
}

func startLyricsDownload(ctx context.Context, jobID int, root string, t Track, agentName string) <-chan mediaUpdate {
	ch := make(chan mediaUpdate, 8)
	go func() {
		defer close(ch)
		ch <- mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 0, Total: 1, Current: label(t)}
		if hasTrackLyrics(root, t.Path) {
			ch <- mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 1, Total: 1, Current: "Lyrics file already exists", Skipped: 1, Finished: true}
			return
		}
		uncertain := isUncertainTrack(t)
		directTried := false
		var note string
		var err error
		if !uncertain {
			directTried = true
			note, err = fetchLyricsDirect(ctx, root, t.Path, t)
			if err == nil || strings.Contains(err.Error(), "unreachable") {
				u := mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 1, Total: 1, Current: note, Finished: true, Err: err, ReloadArt: err == nil}
				if err == nil {
					u.Saved = 1
				} else {
					u.Failed = 1
				}
				ch <- u
				return
			}
		}
		if agentName != "" && agentInstalled(agentName) {
			ch <- mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 0, Total: 1, Current: "AI identifying: " + label(t)}
			if ids, aerr := identifyTracksWithAI(ctx, agentName, []Track{t}, "", nil); aerr == nil {
				if ident, ok := ids[t.Path]; ok {
					lookup := t
					if ident.Artist != "" {
						lookup.Artist = ident.Artist
					}
					if ident.Title != "" {
						lookup.Title = ident.Title
					}
					note, err = fetchLyricsDirect(ctx, root, t.Path, lookup)
					if err == nil {
						ch <- mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 1, Total: 1, Current: note + " (AI identified)", Saved: 1, Finished: true, ReloadArt: true}
						return
					}
					if strings.Contains(err.Error(), "unreachable") {
						ch <- mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 1, Total: 1, Failed: 1, Finished: true, Err: err}
						return
					}
				}
			}
		}
		if !directTried {
			note, err = fetchLyricsDirect(ctx, root, t.Path, t)
		}
		u := mediaUpdate{JobID: jobID, Label: "Lyrics fetch", Done: 1, Total: 1, Current: note, Finished: true, Err: err, ReloadArt: err == nil}
		if err == nil {
			u.Saved = 1
		} else {
			u.Failed = 1
		}
		ch <- u
	}()
	return ch
}

func parseYouTubeInput(rawInput, defaultDir string) (query string, urls []string, folder string) {
	var tokens []string
	folder = defaultDir
	if folder == "" || folder == "." || !valid(folder) {
		folder = "Downloads"
	}
	for _, tok := range strings.Fields(strings.TrimSpace(rawInput)) {
		if strings.HasPrefix(tok, "@") && len(tok) > 1 {
			cand := sanitizeFilename(strings.TrimPrefix(tok, "@"))
			if valid(cand) {
				folder = cand
				continue
			}
		}
		tokens = append(tokens, tok)
	}
	cleaned := strings.TrimSpace(strings.Join(tokens, " "))
	urls = extractURLs(cleaned)
	return cleaned, urls, folder
}

func splitArtistTitle(raw string) (artist, title string) {
	s := clean(raw)
	for _, sep := range []string{" — ", " - "} {
		if a, b, ok := strings.Cut(s, sep); ok {
			return strings.TrimSpace(a), strings.TrimSpace(b)
		}
	}
	return "", s
}

func startYouTubeDownload(ctx context.Context, jobID int, root, defaultDir, rawInput string) <-chan mediaUpdate {
	ch := make(chan mediaUpdate, 24)
	go func() {
		defer close(ch)
		if _, err := exec.LookPath("yt-dlp"); err != nil {
			ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Done: 1, Total: 1, Failed: 1, Finished: true, Err: errors.New("yt-dlp not found on PATH")}
			return
		}
		query, urls, folder := parseYouTubeInput(rawInput, defaultDir)
		if query == "" && len(urls) == 0 {
			ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Done: 1, Total: 1, Failed: 1, Finished: true, Err: errors.New("enter a YouTube URL or song title")}
			return
		}

		var items []suggestion
		if len(urls) > 0 {
			ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Done: 0, Total: len(urls), Current: "Inspecting URL…"}
			for _, u := range urls {
				if ctx.Err() != nil {
					ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Finished: true, Err: errors.New("download cancelled")}
					return
				}
				probe := command(ctx, os.TempDir(), "yt-dlp", "--ignore-config", "--flat-playlist", "--dump-json", "--playlist-end", "25", "--", u)
				out, err := probe.Output()
				added := 0
				if err == nil && len(out) > 0 {
					for _, line := range strings.Split(string(out), "\n") {
						line = strings.TrimSpace(line)
						if line == "" || !strings.HasPrefix(line, "{") {
							continue
						}
						var c ytCandidate
						if json.Unmarshal([]byte(line), &c) == nil && c.link() != "" {
							artist, title := splitArtistTitle(c.Title)
							if artist == "" {
								for _, cand := range []string{c.Uploader, c.Channel} {
									if s := clean(cand); s != "" {
										artist = s
										break
									}
								}
							}
							if title == "" {
								title = fmt.Sprintf("Track %d", added+1)
							}
							items = append(items, suggestion{
								Artist: sanitizeFilename(artist),
								Title:  sanitizeFilename(title),
								Genre:  folder,
								URL:    c.link(),
							})
							added++
							if added >= 25 {
								break
							}
						}
					}
				}
				if added == 0 {
					artist, title := probeURLMetadata(ctx, u)
					if title == "" {
						title = fmt.Sprintf("Track %d", len(items)+1)
					}
					items = append(items, suggestion{
						Artist: sanitizeFilename(artist),
						Title:  sanitizeFilename(title),
						Genre:  folder,
						URL:    u,
					})
				}
			}
		} else {
			artist, title := splitArtistTitle(query)
			if title == "" {
				title = query
			}
			items = append(items, suggestion{
				Artist: sanitizeFilename(artist),
				Title:  sanitizeFilename(title),
				Genre:  folder,
				Query:  query,
			})
		}

		total := len(items)
		saved, skipped, failed := 0, 0, 0
		var lastErr error
		for i, song := range items {
			if ctx.Err() != nil {
				lastErr = errors.New("download cancelled")
				break
			}
			if song.Title == "" {
				song.Title = fmt.Sprintf("Track %d", i+1)
			}
			if song.Genre == "" || !valid(song.Genre) {
				song.Genre = "Downloads"
			}
			name := song.Title
			if song.Artist != "" {
				name = song.Artist + " — " + song.Title
			}
			dest := filepath.ToSlash(filepath.Join(song.Genre, name+".mp3"))
			ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Done: i, Total: total, Current: name, Saved: saved, Skipped: skipped, Failed: failed}
			_, err := downloadTrack(ctx, root, dest, song, func(msg string) {
				ch <- mediaUpdate{JobID: jobID, Label: "YouTube", Done: i, Total: total, Current: msg, Saved: saved, Skipped: skipped, Failed: failed}
			})
			if err != nil {
				if errors.Is(err, os.ErrExist) {
					skipped++
				} else {
					failed++
					lastErr = err
				}
			} else {
				saved++
			}
		}
		ch <- mediaUpdate{
			JobID: jobID, Label: "YouTube", Done: total, Total: total,
			Saved: saved, Skipped: skipped, Failed: failed,
			Finished: true, Err: lastErr, Rescan: saved > 0, ReloadArt: saved > 0,
		}
	}()
	return ch
}

func put(root, p string, src io.Reader) error {
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	p = filepath.FromSlash(p)
	if !filepath.IsLocal(p) {
		return errors.New("path escapes music root")
	}
	if e = r.MkdirAll(filepath.Dir(p), 0755); e != nil {
		return e
	}
	f, e := r.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	_, e = io.Copy(f, src)
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		r.Remove(p)
	}
	return e
}
