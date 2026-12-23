package player

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

type reply func(*http.Request) (*http.Response, error)

func (fn reply) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestCoverAndLyricsDirect(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "AlbumDir"), 0755)
	os.MkdirAll(filepath.Join(root, "MixedDir"), 0755)

	transport := http.DefaultTransport
	defer func() { http.DefaultTransport = transport }()
	http.DefaultTransport = reply(func(req *http.Request) (*http.Response, error) {
		var data string
		switch req.URL.Host {
		case "itunes.apple.com":
			data = `{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/image/100x100.jpg"}]}`
		case "is1-ssl.mzstatic.com":
			data = "\xff\xd8\xff\xe0testjpeg"
		case "lrclib.net":
			data = `{"syncedLyrics":"[ar:Luna]\n[00:04.25][00:14.00]First line\n[00:20.50]Second line","plainLyrics":"fallback"}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})

	// 1. Single-track cover download + skip existing
	tr := Track{Path: "MixedDir/A.flac", Title: "A", Artist: "Luna", Dir: "MixedDir"}
	saved, err := downloadSingleCover(context.Background(), root, tr)
	if err != nil || !saved {
		t.Fatalf("single cover download failed: saved=%v err=%v", saved, err)
	}
	saved2, err := downloadSingleCover(context.Background(), root, tr)
	if err != nil || saved2 {
		t.Fatalf("expected existing cover to be skipped: saved=%v err=%v", saved2, err)
	}

	// 2. Single-album directory cover -> cover.jpg
	albumTracks := []Track{
		{Path: "AlbumDir/01.flac", Title: "One", Artist: "Luna", Album: "Midnight", Dir: "AlbumDir"},
		{Path: "AlbumDir/02.flac", Title: "Two", Artist: "Luna", Album: "Midnight", Dir: "AlbumDir"},
	}
	ch := startCoverDownload(context.Background(), 1, root, "AlbumDir", albumTracks, false, "")
	var last mediaUpdate
	for u := range ch {
		last = u
	}
	if !last.Finished || last.Saved != 1 || last.Err != nil {
		t.Fatalf("album dir cover failed: %+v", last)
	}
	if _, err := os.Stat(filepath.Join(root, "AlbumDir/cover.jpg")); err != nil {
		t.Fatalf("expected AlbumDir/cover.jpg: %v", err)
	}

	// 3. Mixed directory cover -> per-track covers (skipping A.flac which already has one)
	mixedTracks := []Track{
		tr,
		{Path: "MixedDir/B.flac", Title: "B", Artist: "Distant", Album: "Other", Dir: "MixedDir"},
	}
	ch2 := startCoverDownload(context.Background(), 2, root, "MixedDir", mixedTracks, false, "")
	for u := range ch2 {
		last = u
	}
	if !last.Finished || last.Saved != 1 || last.Skipped != 1 {
		t.Fatalf("mixed dir cover failed: %+v", last)
	}
	if _, err := os.Stat(filepath.Join(root, "MixedDir/B.jpg")); err != nil {
		t.Fatalf("expected MixedDir/B.jpg: %v", err)
	}

	// 4. Direct LRCLIB lyrics fetch + metadata tag stripping
	note, err := fetchLyricsDirect(context.Background(), root, tr.Path, tr)
	if err != nil || !strings.Contains(note, ".lrc") {
		t.Fatalf("lyrics fetch failed: note=%q err=%v", note, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "MixedDir/A.lrc"))
	if err != nil {
		t.Fatal(err)
	}
	lines := lyrics(string(data))
	if len(lines) != 3 || lines[0].At != 4.25 || lines[1].At != 14 || lines[2].At != 20.5 {
		t.Fatalf("unexpected parsed lyrics: %+v", lines)
	}
}

func TestFuzzyLyrics(t *testing.T) {
	dir := t.TempDir()
	trackPath := filepath.Join(dir, "01 - Glass Harbor.flac")
	os.WriteFile(trackPath, []byte("x"), 0644)
	os.WriteFile(filepath.Join(dir, "Luna North - Glass Harbor (Official).lrc"), []byte("[00:02.00]Quiet water\n"), 0644)
	lines, src := findLyrics(trackPath, Track{Artist: "Luna North", Title: "Glass Harbor"})
	if len(lines) != 1 || lines[0].Text != "Quiet water" || !strings.HasPrefix(src, "Fuzzy") {
		t.Fatalf("fuzzy lyrics failed: lines=%+v src=%q", lines, src)
	}
}

func TestSourcePickerAndM3U(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Jazz", "Techno"} {
		os.MkdirAll(filepath.Join(root, d), 0755)
	}
	os.WriteFile(filepath.Join(root, "Jazz/a.mp3"), []byte("x"), 0644)
	os.WriteFile(filepath.Join(root, "Techno/b.mp3"), []byte("x"), 0644)
	if err := exportM3U(root, "LateNight", []string{"Jazz/a.mp3"}); err != nil {
		t.Fatal(err)
	}
	// Also test .pls and file:// URL-encoded M3U entries
	os.WriteFile(filepath.Join(root, "Encoded.m3u8"), []byte("#EXTM3U\nfile://"+filepath.Join(root, "Jazz/a.mp3")+"\n"), 0644)
	os.WriteFile(filepath.Join(root, "Club.pls"), []byte("[playlist]\nFile1=Techno\\b.mp3\nNumberOfEntries=1\n"), 0644)
	cat := scan(root, map[string]Track{})
	if cat.err != nil {
		t.Fatal(cat.err)
	}
	if len(cat.m3us["LateNight.m3u"]) != 1 || cat.m3us["LateNight.m3u"][0] != "Jazz/a.mp3" {
		t.Fatalf("m3u not discovered: %+v", cat.m3us)
	}
	if len(cat.m3us["Encoded.m3u8"]) != 1 || cat.m3us["Encoded.m3u8"][0] != "Jazz/a.mp3" {
		t.Fatalf("file:// m3u8 not parsed: %+v", cat.m3us)
	}
	if len(cat.m3us["Club.pls"]) != 1 || cat.m3us["Club.pls"][0] != "Techno/b.mp3" {
		t.Fatalf(".pls playlist not parsed: %+v", cat.m3us)
	}
	m := &model{
		State:     State{Root: root, Lists: map[string][]string{}},
		catalog:   cat,
		pickerSel: map[string]bool{"dir:Jazz": true},
	}
	m.buildSources()
	tracks, count, _ := m.selectedTracksPreview()
	if count != 1 || !slices.Equal(tracks, []string{"Jazz/a.mp3"}) {
		t.Fatalf("active collection leaked unselected directory: tracks=%v count=%d", tracks, count)
	}
}

func TestShuffleAnimationAndUnshuffle(t *testing.T) {
	orig := []string{"a.flac", "b.flac", "c.flac", "d.flac", "e.flac", "f.flac"}
	tracks := map[string]Track{}
	for _, p := range orig {
		tracks[p] = Track{Path: p, Title: p}
	}
	m := &model{
		State:   State{Collection: slices.Clone(orig), Lists: map[string][]string{}},
		catalog: catalog{tracks: tracks, paths: orig},
	}
	m.refresh()
	m.triggerShuffle()
	if !m.shuffleAnim.active {
		t.Fatal("expected shuffle animation to start")
	}
	for m.shuffleAnim.active {
		m.stepShuffleAnim()
	}
	if !m.Shuffled || slices.Equal(m.Collection, orig) {
		t.Fatalf("expected shuffled order distinct from original: %v", m.Collection)
	}
	m.triggerUnshuffle()
	for m.shuffleAnim.active {
		m.stepShuffleAnim()
	}
	if m.Shuffled || !slices.Equal(m.Collection, orig) {
		t.Fatalf("expected unshuffle to restore original order: got %v want %v", m.Collection, orig)
	}
}

func TestThemesAndTransparency(t *testing.T) {
	// Synthesize vivid cyan cover pixels
	rgb := make([]byte, coverSize*coverSize*3)
	for i := 0; i < len(rgb); i += 3 {
		rgb[i], rgb[i+1], rgb[i+2] = 40, 210, 235
	}
	c1, c2, ok := extractDominantColors(rgb)
	if !ok {
		t.Fatal("failed to extract dominant color")
	}
	a := art{RGB: rgb, Accent: c1, Accent2: c2, HasColor: true}
	for _, name := range themeNames {
		th := resolveTheme(name, a, 2)
		if cr := contrastRatio(th.Text, th.Panel); cr < 4.5 {
			t.Fatalf("theme %s text contrast too low: %.2f", name, cr)
		}
		if cr := contrastRatio(th.Muted, th.Panel); cr < 4.5 {
			t.Fatalf("theme %s muted text contrast too low: %.2f", name, cr)
		}
		if cr := contrastRatio(th.SelectFg, th.SelectBg); cr < 4.5 {
			t.Fatalf("theme %s selection contrast too low: %.2f", name, cr)
		}
		if th.canvasBG(0) == "\033[49m" {
			t.Fatalf("opaque mode should set canvas bg")
		}
		if th.canvasBG(1) != "\033[49m" || th.panelBG(1) == "\033[49m" {
			t.Fatalf("semi mode should keep solid panels over transparent canvas")
		}
		if th.panelBG(2) != "\033[49m" || th.chromeBG(2) == "\033[49m" || th.modalBG(2) == "\033[49m" {
			t.Fatalf("soft mode should make workspace transparent while keeping subtle chrome/modals")
		}
		if th.panelBG(3) != "\033[49m" || th.chromeBG(3) != "\033[49m" || th.modalBG(3) != "\033[49m" {
			t.Fatalf("full mode should emit default bg reset everywhere")
		}
	}
}

func TestMove(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "Jazz"), 0755)
	for _, n := range []string{"a.mp3", "a.lrc", "Jazz/b.lrc"} {
		os.WriteFile(filepath.Join(d, n), []byte(n), 0644)
	}
	if move(d, "a.mp3", "Jazz/b.mp3") == nil {
		t.Fatal("overwrote lyrics")
	}
	if err := move(d, "a.mp3", "Jazz/c.mp3"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, "Jazz/c.lrc"))
	if string(b) != "a.lrc" {
		t.Fatal("lost lyrics")
	}
	if move(d, "Jazz/c.mp3", "../escape.mp3") == nil {
		t.Fatal("escaped root")
	}
}

func TestAIDownloadMatchingAndURLs(t *testing.T) {
	urls := extractURLs("download https://youtu.be/abc123, and https://soundcloud.com/a/b into Jazz")
	if len(urls) != 2 || urls[0] != "https://youtu.be/abc123" || urls[1] != "https://soundcloud.com/a/b" {
		t.Fatalf("extractURLs failed: %v", urls)
	}
	if got := sanitizeFilename("  AC/DC: Back? "); got != "AC-DC- Back" {
		t.Fatalf("unexpected sanitizeFilename: %q", got)
	}
	cands := []ytCandidate{
		{ID: "short1", Title: "Кино - Группа крови", Duration: 18},
		{ID: "mix1", Title: "Кино - Группа крови (1 Hour Mix)", Duration: 3600},
		{ID: "kar1", Title: "Кино - Группа крови (Karaoke cover)", Duration: 245},
		{ID: "real1", Title: "Группа крови", Channel: "Кино - Topic", Duration: 285},
	}
	best, ok := pickBestCandidate(cands, suggestion{Artist: "Кино", Title: "Группа крови"})
	if !ok || best.ID != "real1" {
		t.Fatalf("expected real1 candidate, got %+v (ok=%v)", best, ok)
	}
}

func TestSessionResetOnSaveAndRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	orig := State{
		Root:            "/tmp/music",
		Agent:           "OpenCode",
		Theme:           "Catppuccin Mocha",
		Transparency:    2,
		SurfaceTint:     3,
		FrameStyle:      1,
		BarStyle:        2,
		CoverMode:       1,
		Volume:          55,
		Repeat:          2,
		Stage:           1,
		Current:         "Jazz/a.flac",
		Position:        42.5,
		Shuffled:        true,
		SelectedSources: []string{"dir:Jazz"},
		Collection:      []string{"Jazz/a.flac"},
		OriginalOrder:   []string{"Jazz/a.flac"},
		Favorites:       []string{"Jazz/a.flac"},
		Lists:           map[string][]string{"Chill": {"Jazz/a.flac"}},
	}
	orig.clearSession()
	if err := orig.save(file); err != nil {
		t.Fatal(err)
	}
	// Also test loading a legacy state.json that still had session fields populated.
	legacy, _ := json.Marshal(map[string]any{
		"Root":            "/tmp/music",
		"Theme":           "Tokyo Night",
		"FrameStyle":      2,
		"BarStyle":        3,
		"CoverMode":       2,
		"Current":         "Jazz/a.flac",
		"Position":        19.0,
		"Shuffled":        true,
		"SelectedSources": []string{"dir:Jazz"},
		"Collection":      []string{"Jazz/a.flac"},
		"OriginalOrder":   []string{"Jazz/a.flac"},
		"Favorites":       []string{"Jazz/a.flac"},
		"Lists":           map[string][]string{"Chill": {"Jazz/a.flac"}},
	})
	if err := os.WriteFile(file, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readState(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.Current != "" || got.Position != 0 || got.Shuffled || len(got.SelectedSources) != 0 || len(got.Collection) != 0 || len(got.OriginalOrder) != 0 {
		t.Fatalf("expected session fields reset on read, got %+v", got)
	}
	if got.Theme != "Tokyo Night" || got.FrameStyle != 2 || got.BarStyle != 3 || got.CoverMode != 2 || len(got.Favorites) != 1 || len(got.Lists["Chill"]) != 1 {
		t.Fatalf("expected preferences and playlists preserved, got %+v", got)
	}
}

func TestLiveSourceDeactivation(t *testing.T) {
	tracks := map[string]Track{
		"A/1.flac": {Path: "A/1.flac", Dir: "A", Artist: "Art", Title: "One"},
		"A/2.flac": {Path: "A/2.flac", Dir: "A", Artist: "Art", Title: "Two"},
		"B/3.flac": {Path: "B/3.flac", Dir: "B", Artist: "Art", Title: "Three"},
	}
	m := &model{
		State: State{
			Root:  t.TempDir(),
			Lists: map[string][]string{"Shared": {"A/2.flac"}},
		},
		catalog: catalog{
			tracks: tracks,
			paths:  []string{"A/1.flac", "A/2.flac", "B/3.flac"},
			dirs:   []string{"A", "B"},
		},
		pickerSel: map[string]bool{"dir:A": true, "dir:B": true, "pl:Shared": true},
	}
	m.buildSources()
	m.syncCollectionFromPicker()
	if len(m.Collection) != 3 {
		t.Fatalf("expected 3 unique tracks, got %v", m.Collection)
	}
	m.Current = "A/1.flac"
	// Deactivate dir:A — A/1.flac must drop and Current switches to A/2.flac (still kept by pl:Shared).
	delete(m.pickerSel, "dir:A")
	m.syncCollectionFromPicker()
	if slices.Contains(m.Collection, "A/1.flac") || !slices.Contains(m.Collection, "A/2.flac") || !slices.Contains(m.Collection, "B/3.flac") {
		t.Fatalf("unexpected collection after deactivating dir:A: %v", m.Collection)
	}
	if m.Current != "A/2.flac" {
		t.Fatalf("expected Current to switch to available track A/2.flac, got %q", m.Current)
	}
	// Deactivate remaining sources — stops and empties collection.
	delete(m.pickerSel, "pl:Shared")
	delete(m.pickerSel, "dir:B")
	m.syncCollectionFromPicker()
	if len(m.Collection) != 0 || m.Current != "" {
		t.Fatalf("expected empty collection and stopped Current, got coll=%v cur=%q", m.Collection, m.Current)
	}
}

func TestStylesAndModalBorderGeometry(t *testing.T) {
	if len(themeNames) != 14 {
		t.Fatalf("expected 14 themes, got %d", len(themeNames))
	}
	for s := range frameStyleNames {
		_, _, _, _, h, v, _ := frameGlyphs(s)
		if h == "" || v == "" {
			t.Fatalf("frame style %d missing h/v glyph", s)
		}
	}
	for s := range barStyleNames {
		p, n, r, sn := barGlyphs(s)
		if p == "" || n == "" || r == "" || sn == "" {
			t.Fatalf("bar style %d missing glyph", s)
		}
	}

	// Verify modalBox puts canvasBG (not modalBG) on border cells and preserves exact width/height.
	th := resolveTheme("Obsidian Studio", art{}, 2)
	cbg := th.canvasBG(1) // \033[49m
	mbg := th.modalBG(1)  // Panel bg
	for fs := 0; fs < 3; fs++ {
		lines := modalBox(th, 1, fs, "Very Long Modal Title That Should Truncate Cleanly", "Right Badge", []string{"content line"}, 40, 6)
		if len(lines) != 6 {
			t.Fatalf("frame %d: expected 6 lines, got %d", fs, len(lines))
		}
		for i, ln := range lines {
			if got := ansi.StringWidth(ln); got != 40 {
				t.Fatalf("frame %d line %d: width=%d want 40", fs, i, got)
			}
		}
		if !strings.HasPrefix(lines[0], cbg) || strings.Contains(lines[0], mbg) {
			t.Fatalf("frame %d top border leaked modalBG: %q", fs, lines[0])
		}
		if !strings.HasPrefix(lines[5], cbg) || strings.Contains(lines[5], mbg) {
			t.Fatalf("frame %d bottom border leaked modalBG: %q", fs, lines[5])
		}
		if !strings.HasPrefix(lines[1], cbg) {
			t.Fatalf("frame %d left border did not start with canvasBG: %q", fs, lines[1])
		}
	}

	// Verify View() height/width invariant across key modes & breakpoints.
	m := &model{
		State: State{
			Root:       "/tmp/music",
			Agent:      "OpenCode",
			Theme:      "Catppuccin Mocha",
			Volume:     50,
			Collection: []string{"Jazz/a.flac"},
			Lists:      map[string][]string{},
		},
		catalog: catalog{
			tracks: map[string]Track{"Jazz/a.flac": {Path: "Jazz/a.flac", Artist: "Luna", Title: "Harbor", Dir: "Jazz", Seconds: 90}},
			paths:  []string{"Jazz/a.flac"},
			dirs:   []string{"Jazz"},
		},
		pickerSel: map[string]bool{"dir:Jazz": true},
	}
	m.buildSources()
	m.refresh()
	for _, sz := range [][2]int{{118, 32}, {84, 24}, {52, 18}, {36, 14}} {
		m.w, m.h = sz[0], sz[1]
		for _, mode := range []string{"", "picker", "settings", "ai", "ai_chat", "yt_prompt", "help", "ai_live", "review", "full", "lyrics"} {
			m.mode = mode
			for _, fs := range []int{0, 1, 2, 3} {
				m.FrameStyle = fs
				view := m.View()
				rows := strings.Split(view, "\n")
				if len(rows) != m.h {
					t.Fatalf("size %v mode %q frame %d: got %d rows, want %d", sz, mode, fs, len(rows), m.h)
				}
				for ri, row := range rows {
					if got := ansi.StringWidth(row); got != m.w {
						t.Fatalf("size %v mode %q frame %d row %d: width=%d want %d", sz, mode, fs, ri, got, m.w)
					}
				}
			}
		}
	}
}

func TestKittyProtocolHelpers(t *testing.T) {
	png := make([]byte, 4000)
	for i := range png {
		png[i] = byte(i % 251)
	}
	tx := kittyTransmitSeq(7, png, 20, 10)
	if !strings.Contains(tx, "a=T,f=100,i=7,c=20,r=10,U=1,q=2,m=1;") {
		t.Fatalf("unexpected kitty first chunk header: %q", tx[:min(80, len(tx))])
	}
	if !strings.Contains(tx, "\033_Gm=0;") {
		t.Fatalf("expected final m=0 chunk")
	}
	if w := ansi.StringWidth(tx); w != 0 {
		t.Fatalf("expected APC transmit sequence width 0, got %d", w)
	}
	del := kittyDeleteSeq(7)
	if del != "\033_Ga=d,d=I,i=7,q=2\033\\" {
		t.Fatalf("unexpected delete seq: %q", del)
	}
	lines := kittyPlaceholderLines(7, "\033[49m", 24, 12, 20, 10)
	if len(lines) != 12 {
		t.Fatalf("expected 12 lines, got %d", len(lines))
	}
	nonEmpty := 0
	for _, ln := range lines {
		if ln != "" {
			nonEmpty++
			if !strings.ContainsRune(ln, kittyPlaceholder) {
				t.Fatalf("missing placeholder rune in %q", ln)
			}
			if got := ansi.StringWidth(ln); got != 22 { // padL=2 + boxW=20
				t.Fatalf("placeholder line width=%d want 22", got)
			}
		}
	}
	if nonEmpty != 10 {
		t.Fatalf("expected 10 placeholder rows, got %d", nonEmpty)
	}
}

func TestFavoritesPinnedAndPartitionedShuffle(t *testing.T) {
	orig := []string{"f1.flac", "r1.flac", "f2.flac", "r2.flac", "f3.flac", "r3.flac"}
	tracks := map[string]Track{}
	for _, p := range orig {
		tracks[p] = Track{Path: p, Artist: "Art", Title: p}
	}
	m := &model{
		State: State{
			Collection: slices.Clone(orig),
			Favorites:  []string{"f1.flac", "f2.flac", "f3.flac"},
			Lists:      map[string][]string{},
		},
		catalog: catalog{tracks: tracks, paths: orig},
	}
	m.applyFavoritePartition()
	m.refresh()
	if !slices.Equal(m.Collection[:3], []string{"f1.flac", "f2.flac", "f3.flac"}) {
		t.Fatalf("expected favorites pinned at top, got %v", m.Collection)
	}

	m.triggerShuffle()
	if !m.shuffleAnim.active || m.shuffleAnim.favCount != 3 {
		t.Fatalf("expected partitioned shuffle anim with favCount=3, got active=%v favCount=%d", m.shuffleAnim.active, m.shuffleAnim.favCount)
	}
	for m.shuffleAnim.active {
		m.stepShuffleAnim()
		if !m.shuffleAnim.active {
			break
		}
		for i := 0; i < 3; i++ {
			if !m.isFavorite(m.shuffleAnim.display[i]) {
				t.Fatalf("non-favorite crossed into favorite zone during anim: %v", m.shuffleAnim.display)
			}
		}
		for i := 3; i < len(m.shuffleAnim.display); i++ {
			if m.isFavorite(m.shuffleAnim.display[i]) {
				t.Fatalf("favorite crossed into non-favorite zone during anim: %v", m.shuffleAnim.display)
			}
		}
	}
	if !m.Shuffled {
		t.Fatal("expected Shuffled=true after shuffle")
	}
	for i := 0; i < 3; i++ {
		if !m.isFavorite(m.Collection[i]) {
			t.Fatalf("expected favorite at index %d, got %v", i, m.Collection)
		}
	}
	if slices.Equal(m.Collection[:3], []string{"f1.flac", "f2.flac", "f3.flac"}) && slices.Equal(m.Collection[3:], []string{"r1.flac", "r2.flac", "r3.flac"}) {
		t.Fatalf("expected shuffle to reorder tracks within zones, got %v", m.Collection)
	}
	// Unshuffle restores original order within each zone.
	m.triggerUnshuffle()
	for m.shuffleAnim.active {
		m.stepShuffleAnim()
	}
	wantRestored := []string{"f1.flac", "f2.flac", "f3.flac", "r1.flac", "r2.flac", "r3.flac"}
	if !slices.Equal(m.Collection, wantRestored) {
		t.Fatalf("unshuffle mismatch: got %v want %v", m.Collection, wantRestored)
	}
}

func TestUncertainTrackAndAIFallback(t *testing.T) {
	if !isUncertainTrack(Track{Artist: "Unknown Artist", Title: "Song"}) {
		t.Fatal("expected Unknown Artist to be uncertain")
	}
	if !isUncertainTrack(Track{Artist: "Luna", Title: "Harbor (Official Video)"}) {
		t.Fatal("expected Official Video title to be uncertain")
	}
	if !isUncertainTrack(Track{Artist: "Luna", Title: "Harbor [dQw4w9WgXcQ]"}) {
		t.Fatal("expected bracketed 11-char ID title to be uncertain")
	}
	if isUncertainTrack(Track{Artist: "Luna North", Title: "Glass Harbor"}) {
		t.Fatal("expected clean metadata not to be uncertain")
	}

	// Verify AI fallback triggers on uncertain track using a mock opencode CLI.
	binDir := t.TempDir()
	mock := filepath.Join(binDir, "opencode")
	os.WriteFile(mock, []byte("#!/bin/sh\nread -r _\necho '{\"type\":\"text\",\"part\":{\"text\":\"{\\\"items\\\":[{\\\"id\\\":1,\\\"artist\\\":\\\"Luna North\\\",\\\"title\\\":\\\"Glass Harbor\\\",\\\"album\\\":\\\"Tide Studies\\\",\\\"confidence\\\":\\\"high\\\"}]}\"}}'\n"), 0700)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	transport := http.DefaultTransport
	defer func() { http.DefaultTransport = transport }()
	seenQuery := ""
	http.DefaultTransport = reply(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "itunes.apple.com":
			seenQuery = req.URL.Query().Get("term")
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/image/100x100.jpg"}]}`))}, nil
		case "is1-ssl.mzstatic.com":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\xff\xd8\xff\xe0jpeg"))}, nil
		default:
			t.Fatalf("unexpected host %s", req.URL.Host)
		}
		return nil, nil
	})

	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Rips"), 0755)
	noisy := Track{Path: "Rips/track01.mp3", Artist: "Unknown", Title: "Glass Harbor (Official Video)", Dir: "Rips"}
	saved, usedAI, err := downloadSingleCoverWithFallback(context.Background(), root, noisy, "OpenCode", nil)
	if err != nil || !saved || !usedAI {
		t.Fatalf("expected AI fallback cover save: saved=%v usedAI=%v err=%v", saved, usedAI, err)
	}
	if !strings.Contains(seenQuery, "Luna North") || !strings.Contains(seenQuery, "Glass Harbor") {
		t.Fatalf("expected AI-cleaned query to hit iTunes, got %q", seenQuery)
	}
}

func TestYouTubeDirectDownload(t *testing.T) {
	q, urls, folder := parseYouTubeInput("Luna North - Glass Harbor @Ambient", "Downloads")
	if q != "Luna North - Glass Harbor" || len(urls) != 0 || folder != "Ambient" {
		t.Fatalf("parseYouTubeInput mismatch: q=%q urls=%v folder=%q", q, urls, folder)
	}
	q2, urls2, folder2 := parseYouTubeInput("https://youtu.be/abc123 @Live", "Downloads")
	if q2 == "" || len(urls2) != 1 || urls2[0] != "https://youtu.be/abc123" || folder2 != "Live" {
		t.Fatalf("parseYouTubeInput URL mismatch: q=%q urls=%v folder=%q", q2, urls2, folder2)
	}

	binDir := t.TempDir()
	mockYT := filepath.Join(binDir, "yt-dlp")
	os.WriteFile(mockYT, []byte("#!/bin/sh\ncase \"$*\" in\n*\"--flat-playlist\"*) echo '{\"id\":\"abc123\",\"title\":\"Luna - April\",\"uploader\":\"Luna\",\"duration\":215}';;\n*) printf 'fake-mp3' > track.mp3;;\nesac\n"), 0700)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	transport := http.DefaultTransport
	defer func() { http.DefaultTransport = transport }()
	http.DefaultTransport = reply(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})

	root := t.TempDir()
	ch := startYouTubeDownload(context.Background(), 1, root, "Downloads", "https://youtu.be/abc123 @Dream")
	var last mediaUpdate
	for u := range ch {
		last = u
	}
	if !last.Finished || last.Saved != 1 || !last.Rescan {
		t.Fatalf("expected successful YouTube download, got %+v", last)
	}
	if _, err := os.Stat(filepath.Join(root, "Dream/Luna — April.mp3")); err != nil {
		t.Fatalf("expected Dream/Luna — April.mp3: %v", err)
	}
}

func TestAgentChatParsingAndProposal(t *testing.T) {
	replyTxt, prop := parseChatResponse(`{"reply":"Here is a calm evening mix.","proposal":{"kind":"playlist","name":"Calm Evening","summary":"3 mellow tracks","items":[{"id":1},{"id":2}]}}`)
	if replyTxt != "Here is a calm evening mix." || prop == nil || prop.Kind != "playlist" || prop.Name != "Calm Evening" || len(prop.Items) != 2 {
		t.Fatalf("unexpected chat parse: reply=%q prop=%+v", replyTxt, prop)
	}
	plainTxt, plainProp := parseChatResponse("Just a friendly plain-text music answer.")
	if plainTxt != "Just a friendly plain-text music answer." || plainProp != nil {
		t.Fatalf("unexpected plain chat parse: %q %+v", plainTxt, plainProp)
	}

	tracks := map[string]Track{
		"A/1.flac": {Path: "A/1.flac", Artist: "Luna", Title: "One"},
		"A/2.flac": {Path: "A/2.flac", Artist: "Kuroda", Title: "Two"},
	}
	m := &model{
		State:   State{Collection: []string{"A/1.flac", "A/2.flac"}, Lists: map[string][]string{}},
		catalog: catalog{tracks: tracks, paths: []string{"A/1.flac", "A/2.flac"}},
		chatHistory: []chatMessage{
			{Role: "assistant", Text: replyTxt, Proposal: prop},
		},
	}
	m.applyLatestChatProposal()
	if !prop.Applied || !slices.Equal(m.Lists["Calm Evening"], []string{"A/1.flac", "A/2.flac"}) {
		t.Fatalf("expected proposal applied into Lists, got applied=%v lists=%+v", prop.Applied, m.Lists)
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("VIBE_LIVE") != "1" {
		t.Skip()
	}
	for _, a := range agents {
		if !agentInstalled(a) {
			continue
		}
		t.Run(a, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
			defer cancel()
			r := (job{
				Agent:  a,
				Prompt: "Build a playlist with both tracks",
				Tracks: []Track{{Path: "1", Artist: "Dawn Z", Title: "April Zero"}, {Path: "2", Artist: "Sea Q", Title: "Tiny Lake"}},
			}).run(ctx, nil)
			if r.Err != nil || len(r.Paths) != 2 {
				t.Fatalf("%v, tracks %d", r.Err, len(r.Paths))
			}
		})
	}
}
