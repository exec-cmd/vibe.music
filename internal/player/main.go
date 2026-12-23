package player

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type shuffleAnim struct {
	active   bool
	frame    int
	maxFrame int
	subTick  int
	favCount int
	display  []string
	target   []string
	origin   map[string]int
	swapped  map[int]bool
	reverse  bool
}

type model struct {
	State
	catalog

	w, h           int
	row, pickerRow int
	menu, scroll   int
	action, scope  int
	actionKey      string
	frame          int
	tickRunning    bool

	sources    []Source
	pickerSel  map[string]bool
	pickerRows []int    // indices into sources after filter
	rows       []string // visible collection rows after filter

	mode         string // "", "picker", "search", "name", "prompt", "yt_prompt", "root", "full", "lyrics", "settings", "ai", "ai_chat", "ai_live", "review", "paths", "lists", "help"
	prevMode     string
	input, query string
	status       string
	statusKind   string // "", "ok", "warn", "err"

	paused    bool
	loading   bool
	analyzing bool
	marks     map[string]bool

	player      *stream
	art         art
	audio       samples
	levels      [32]float64
	waterfall   waterfallHistory
	cancelArt   context.CancelFunc
	peaks       [32]float64
	cancelAudio context.CancelFunc

	kittyImgID   uint32
	kittyKey     string
	kittyTx      string
	kittyVisible bool

	shuffleAnim shuffleAnim

	// Direct media jobs (covers & lyrics)
	mediaJobID   int
	mediaRunning bool
	mediaCh      <-chan mediaUpdate
	cancelMedia  context.CancelFunc
	mediaProg    mediaUpdate

	// AI live jobs
	aiJobID         int
	aiRunning       bool
	aiCh            <-chan aiEvent
	cancelAI        context.CancelFunc
	aiPhase         string
	aiFailedAt      string
	aiHasDownload   bool
	aiTaskName      string
	aiScopeName     string
	aiTrackCount    int
	aiStartedAt     time.Time
	aiElapsed       time.Duration
	aiStep, aiTotal int
	aiLogs          []string
	aiLogScroll     int
	plan            []change

	// Agent chat session
	chatHistory []chatMessage
	chatInput   string
	chatScroll  int
	chatRunning bool
	chatJobID   int
	chatStatus  string
	chatCh      <-chan chatEvent
	cancelChat  context.CancelFunc
}

func Run() {
	d, e := os.UserConfigDir()
	if e != nil {
		panic(e)
	}
	file := filepath.Join(d, "vibe.music", "state.json")
	s, e := readState(file)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	m := &model{
		State:     s,
		w:         100,
		h:         28,
		mode:      "picker",
		marks:     map[string]bool{},
		pickerSel: map[string]bool{},
		loading:   true,
	}
	_, e = tea.NewProgram(m, tea.WithAltScreen()).Run()
	m.stop()
	if m.kittyImgID != 0 {
		fmt.Print(kittyDeleteSeq(m.kittyImgID))
	}
	if m.cancelAI != nil {
		m.cancelAI()
	}
	if m.cancelMedia != nil {
		m.cancelMedia()
	}
	if m.cancelChat != nil {
		m.cancelChat()
	}
	if e == nil {
		m.clearSession()
		e = m.save(file)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}

type kittyAckMsg struct{ id uint32 }

func (m *model) coverBoxRect() (boxW, boxH int, visible bool) {
	if m.w < 36 || m.h < 14 || m.Stage != 0 {
		return 0, 0, false
	}
	w := m.w - 2
	inputRows := 0
	if m.textMode() || m.mode == "ai_chat" {
		inputRows = 1
	}
	bodyH := max(5, m.h-6-inputRows)
	var innerW, artH int
	switch m.mode {
	case "", "search":
		if m.mode == "search" && m.prevMode == "picker" {
			return 0, 0, false
		}
		if w < 82 {
			return 0, 0, false
		}
		leftW := int(float64(w) * 0.60)
		rightW := w - leftW - 3
		innerW = rightW - 2
		artH = max(4, bodyH-4)
	case "full":
		innerW = w - 4
		artH = bodyH - 2
	default:
		return 0, 0, false
	}
	if innerW < 4 || artH < 2 {
		return 0, 0, false
	}
	boxH = artH
	boxW = min(innerW, boxH*2)
	boxH = min(boxH, max(2, boxW/2))
	if boxW < 2 || boxH < 2 {
		return 0, 0, false
	}
	return boxW, boxH, true
}

func (m *model) syncKittyCover() tea.Cmd {
	boxW, boxH, visible := m.coverBoxRect()
	if !supportsKittyGraphics(m.CoverMode) || !visible || len(m.art.PNG) == 0 || m.art.Path == "" || m.art.Path != m.subject() {
		if m.kittyVisible {
			m.kittyVisible = false
			m.kittyKey = ""
			id := m.kittyImgID
			m.kittyTx = kittyDeleteSeq(id)
			return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return kittyAckMsg{id: id} })
		}
		return nil
	}
	key := fmt.Sprintf("%s|%dx%d|%d", m.art.Path, boxW, boxH, m.CoverMode)
	if key == m.kittyKey {
		return nil
	}
	prevDel := kittyDeleteSeq(m.kittyImgID)
	m.kittyImgID++
	if m.kittyImgID > 60000 {
		m.kittyImgID = 1
	}
	id := m.kittyImgID
	m.kittyTx = prevDel + kittyTransmitSeq(id, m.art.PNG, boxW, boxH)
	m.kittyKey = key
	m.kittyVisible = true
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return kittyAckMsg{id: id} })
}

func (m *model) syncSelectedSources() {
	var ids []string
	for _, s := range m.sources {
		if m.pickerSel[s.ID] {
			ids = append(ids, s.ID)
		}
	}
	m.SelectedSources = ids
}

func (m *model) scan() tea.Cmd {
	m.loading = true
	root, cache := m.Root, m.Cache
	return tea.Batch(
		m.ensureTick(),
		func() tea.Msg { return scan(root, cache) },
	)
}

func (m *model) Init() tea.Cmd { return m.scan() }

func (m *model) theme() Theme {
	return resolveTheme(m.Theme, m.art, m.SurfaceTint)
}

func (m *model) setStatus(msg, kind string) {
	m.status = clean(msg)
	m.statusKind = kind
}

func (m *model) needsTick() bool {
	return m.player != nil || m.busy()
}

func (m *model) busy() bool {
	return m.shuffleAnim.active || m.loading || m.aiRunning || m.mediaRunning || m.chatRunning
}

func (m *model) ensureTick() tea.Cmd {
	if m.tickRunning || !m.needsTick() {
		return nil
	}
	m.tickRunning = true
	interval := 50 * time.Millisecond
	if m.paused && !m.busy() {
		interval = 250 * time.Millisecond
	}
	return tea.Tick(interval, func(time.Time) tea.Msg { return tick{} })
}

func (m *model) focus() string {
	list := m.visibleTracks()
	if m.row >= 0 && m.row < len(list) {
		return list[m.row]
	}
	return ""
}

func (m *model) subject() string {
	if m.Current != "" {
		return m.Current
	}
	return m.focus()
}

func (m *model) visibleTracks() []string {
	if m.shuffleAnim.active && len(m.shuffleAnim.display) > 0 && m.query == "" {
		return m.shuffleAnim.display
	}
	return m.rows
}

func (m *model) buildSources() {
	var out []Source
	durOf := func(paths []string) float64 {
		var total float64
		for _, p := range paths {
			total += m.tracks[p].Seconds
		}
		return total
	}
	// 1. Favorites playlist (if non-empty)
	var favs []string
	for _, p := range m.Favorites {
		if _, ok := m.tracks[p]; ok {
			favs = add(favs, p)
		}
	}
	m.Favorites = favs
	if len(favs) > 0 {
		out = append(out, Source{
			ID:       "pl:Favorites",
			Kind:     "favorites",
			Name:     "Favorites",
			Sub:      "Liked tracks",
			Tracks:   favs,
			Duration: durOf(favs),
		})
	}
	// 2. Discovered .m3u/.m3u8 playlists
	var m3uNames []string
	for k := range m.m3us {
		m3uNames = append(m3uNames, k)
	}
	slices.Sort(m3uNames)
	for _, k := range m3uNames {
		tracks := m.m3us[k]
		if len(tracks) == 0 {
			continue
		}
		out = append(out, Source{
			ID:       "m3u:" + k,
			Kind:     "m3u",
			Name:     stem(filepath.Base(k)),
			Sub:      k,
			Tracks:   tracks,
			Duration: durOf(tracks),
		})
	}
	// 3. App-saved playlists
	var listNames []string
	for k := range m.Lists {
		listNames = append(listNames, k)
	}
	slices.Sort(listNames)
	for _, k := range listNames {
		var validTracks []string
		for _, p := range m.Lists[k] {
			if _, ok := m.tracks[p]; ok {
				validTracks = add(validTracks, p)
			}
		}
		m.Lists[k] = validTracks
		if len(validTracks) == 0 {
			continue
		}
		out = append(out, Source{
			ID:       "pl:" + k,
			Kind:     "playlist",
			Name:     k,
			Sub:      "Saved playlist",
			Tracks:   validTracks,
			Duration: durOf(validTracks),
		})
	}
	// 4. Directories containing audio
	byDir := map[string][]string{}
	for _, p := range m.paths {
		d := m.tracks[p].Dir
		byDir[d] = append(byDir[d], p)
	}
	for _, d := range m.dirs {
		tracks := byDir[d]
		if len(tracks) == 0 {
			continue
		}
		name := d
		sub := "Directory"
		if d == "." {
			name = "Root Folder"
			sub = filepath.Base(m.Root)
		}
		out = append(out, Source{
			ID:       "dir:" + d,
			Kind:     "dir",
			Name:     name,
			Sub:      sub,
			Tracks:   tracks,
			Duration: durOf(tracks),
		})
	}
	m.sources = out

	// Prune stale pickerSel entries
	validIDs := map[string]bool{}
	for _, s := range out {
		validIDs[s.ID] = true
	}
	for id := range m.pickerSel {
		if !validIDs[id] {
			delete(m.pickerSel, id)
		}
	}
	m.refreshPicker()
}

func (m *model) refreshPicker() {
	m.pickerRows = nil
	q := strings.ToLower(strings.TrimSpace(m.query))
	for i, s := range m.sources {
		if q != "" && !strings.Contains(strings.ToLower(s.Name+" "+s.Sub+" "+s.Kind), q) {
			continue
		}
		m.pickerRows = append(m.pickerRows, i)
	}
	m.pickerRow = max(0, min(m.pickerRow, len(m.pickerRows)-1))
}

func (m *model) selectedTracksPreview() (tracks []string, srcCount int, totalDur float64) {
	seen := map[string]bool{}
	for _, s := range m.sources {
		if !m.pickerSel[s.ID] {
			continue
		}
		srcCount++
		for _, p := range s.Tracks {
			if !seen[p] {
				seen[p] = true
				tracks = append(tracks, p)
				totalDur += m.tracks[p].Seconds
			}
		}
	}
	return tracks, srcCount, totalDur
}

func (m *model) isFavorite(p string) bool {
	return slices.Contains(m.Favorites, p)
}

func partitionFavorites(paths, favs []string) (pinned, rest []string) {
	favSet := make(map[string]bool, len(favs))
	for _, f := range favs {
		favSet[f] = true
	}
	for _, p := range paths {
		if favSet[p] {
			pinned = append(pinned, p)
		} else {
			rest = append(rest, p)
		}
	}
	return pinned, rest
}

func (m *model) applyFavoritePartition() {
	if len(m.Collection) > 0 {
		pinned, rest := partitionFavorites(m.Collection, m.Favorites)
		m.Collection = append(pinned, rest...)
	}
	if len(m.OriginalOrder) > 0 {
		pinned, rest := partitionFavorites(m.OriginalOrder, m.Favorites)
		m.OriginalOrder = append(pinned, rest...)
	}
}

func (m *model) syncCollectionFromPicker() tea.Cmd {
	tracks, srcCount, _ := m.selectedTracksPreview()
	m.syncSelectedSources()
	m.shuffleAnim = shuffleAnim{}
	if m.Shuffled && len(tracks) >= 2 {
		keep := make(map[string]bool, len(tracks))
		for _, p := range tracks {
			keep[p] = true
		}
		var nextOrder []string
		seen := make(map[string]bool, len(tracks))
		for _, p := range m.Collection {
			if keep[p] && !seen[p] {
				nextOrder = append(nextOrder, p)
				seen[p] = true
			}
		}
		for _, p := range tracks {
			if !seen[p] {
				nextOrder = append(nextOrder, p)
				seen[p] = true
			}
		}
		m.Collection = nextOrder
	} else {
		m.Collection = tracks
		m.Shuffled = false
	}
	m.OriginalOrder = slices.Clone(tracks)
	m.applyFavoritePartition()
	m.refresh()

	if len(m.Collection) == 0 {
		wasActive := m.player != nil || m.Current != ""
		m.stop()
		m.Current = ""
		m.Position = 0
		m.art = art{}
		m.row = 0
		if wasActive {
			m.setStatus("No active sources — playback stopped", "")
		}
		return nil
	}

	if m.Current != "" && !slices.Contains(m.Collection, m.Current) {
		nextTrack := m.Collection[0]
		if m.player != nil {
			m.setStatus("Source deactivated — playing "+label(m.tracks[nextTrack]), "ok")
			return m.start(nextTrack, 0)
		}
		m.Current = nextTrack
		m.Position = 0
		m.row = 0
		m.setStatus("Source deactivated — next up: "+label(m.tracks[nextTrack]), "")
		return m.requestArt(nextTrack)
	}

	if idx := slices.Index(m.rows, m.Current); idx >= 0 {
		m.row = idx
	}
	if srcCount > 0 {
		m.setStatus(fmt.Sprintf("%s from %d active source(s)", trackWord(len(tracks)), srcCount), "ok")
	}
	return nil
}

func (m *model) activatePickedSources() tea.Cmd {
	tracks, srcCount, _ := m.selectedTracksPreview()
	if srcCount == 0 && m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
		src := m.sources[m.pickerRows[m.pickerRow]]
		m.pickerSel[src.ID] = true
		tracks, srcCount, _ = m.selectedTracksPreview()
	}
	if len(tracks) == 0 {
		m.setStatus("Select at least one directory or playlist with tracks", "warn")
		return nil
	}
	syncCmd := m.syncCollectionFromPicker()
	m.query = ""
	m.mode = ""
	m.refresh()
	if m.player != nil && slices.Contains(m.Collection, m.Current) {
		if idx := slices.Index(m.rows, m.Current); idx >= 0 {
			m.row = idx
		}
		m.setStatus(fmt.Sprintf("Loaded %s from %d source(s)", trackWord(len(m.Collection)), srcCount), "ok")
		return syncCmd
	}
	if m.player == nil && len(m.Collection) > 0 {
		m.setStatus(fmt.Sprintf("Loaded %s from %d source(s)", trackWord(len(m.Collection)), srcCount), "ok")
		return tea.Batch(syncCmd, m.start(m.Collection[0], 0))
	}
	return syncCmd
}

func (m *model) refresh() {
	m.rows = nil
	q := strings.ToLower(strings.TrimSpace(m.query))
	for _, p := range m.Collection {
		t, ok := m.tracks[p]
		if !ok {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(t.Artist+" "+t.Title+" "+t.Album+" "+t.Dir+" "+p), q) {
			continue
		}
		m.rows = append(m.rows, p)
	}
	m.row = max(0, min(m.row, len(m.rows)-1))
}

func shuffleSlice(s []string) []string {
	out := slices.Clone(s)
	if len(out) < 2 {
		return out
	}
	for attempt := 0; attempt < 6; attempt++ {
		rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
		if !slices.Equal(out, s) {
			break
		}
	}
	return out
}

func (m *model) triggerShuffle() tea.Cmd {
	m.applyFavoritePartition()
	favs, rest := partitionFavorites(m.Collection, m.Favorites)
	if len(favs) < 2 && len(rest) < 2 {
		m.setStatus("Need at least 2 tracks in a group to shuffle", "warn")
		return nil
	}
	if !m.Shuffled || len(m.OriginalOrder) == 0 {
		m.OriginalOrder = slices.Clone(m.Collection)
	}
	origin := make(map[string]int, len(m.Collection))
	for i, p := range m.Collection {
		origin[p] = i + 1
	}
	shufFavs := shuffleSlice(favs)
	shufRest := shuffleSlice(rest)
	target := append(slices.Clone(shufFavs), shufRest...)
	m.shuffleAnim = shuffleAnim{
		active:   true,
		frame:    0,
		maxFrame: 14,
		favCount: len(favs),
		display:  slices.Clone(m.Collection),
		target:   target,
		origin:   origin,
		swapped:  map[int]bool{},
	}
	m.query = ""
	if len(favs) >= 2 && len(rest) >= 2 {
		m.setStatus("Shuffling favorites and tracks separately…", "ok")
	} else if len(favs) >= 2 {
		m.setStatus("Shuffling favorites at top…", "ok")
	} else {
		m.setStatus("Shuffling active collection…", "ok")
	}
	return m.ensureTick()
}

func (m *model) triggerUnshuffle() tea.Cmd {
	if !m.Shuffled || len(m.OriginalOrder) == 0 {
		m.setStatus("Collection is already in original order", "")
		return nil
	}
	var restored []string
	for _, p := range m.OriginalOrder {
		if slices.Contains(m.Collection, p) {
			restored = append(restored, p)
		}
	}
	for _, p := range m.Collection {
		if !slices.Contains(restored, p) {
			restored = append(restored, p)
		}
	}
	favs, rest := partitionFavorites(restored, m.Favorites)
	restored = append(slices.Clone(favs), rest...)
	origin := make(map[string]int, len(m.Collection))
	for i, p := range m.Collection {
		origin[p] = i + 1
	}
	m.shuffleAnim = shuffleAnim{
		active:   true,
		frame:    0,
		maxFrame: 10,
		favCount: len(favs),
		display:  slices.Clone(m.Collection),
		target:   restored,
		origin:   origin,
		swapped:  map[int]bool{},
		reverse:  true,
	}
	m.query = ""
	m.setStatus("Restoring original track order…", "ok")
	return m.ensureTick()
}

func (m *model) stepShuffleAnim() {
	sa := &m.shuffleAnim
	if !sa.active {
		return
	}
	// Ease-out cadence on the 50ms tick loop (~2.1s shuffle / ~1.5s restore)
	progress := float64(sa.frame) / float64(max(1, sa.maxFrame))
	ticksPerStep := 2 // 100ms initial riffle
	if progress >= 0.72 {
		ticksPerStep = 4 // 200ms final lock-in
	} else if progress >= 0.40 {
		ticksPerStep = 3 // 150ms mid settle
	}
	sa.subTick++
	if sa.subTick < ticksPerStep {
		return
	}
	sa.subTick = 0
	sa.frame++
	sa.swapped = map[int]bool{}
	n := len(sa.target)
	if sa.frame >= sa.maxFrame {
		m.Collection = slices.Clone(sa.target)
		m.Shuffled = !sa.reverse
		sa.active = false
		sa.display = nil
		sa.target = nil
		m.refresh()
		if m.Current != "" {
			if idx := slices.Index(m.rows, m.Current); idx >= 0 {
				m.row = idx
			}
		}
		if sa.reverse {
			m.setStatus("Restored original order", "ok")
		} else {
			m.setStatus(fmt.Sprintf("Shuffled %d tracks · u to restore", len(m.Collection)), "ok")
		}
		return
	}

	// Kinetic wave choreography strictly within favorite and non-favorite zones.
	stepProg := float64(sa.frame) / float64(sa.maxFrame)
	if stepProg < 0.45 {
		swapWithin := func(lo, hi int) {
			size := hi - lo
			if size < 2 {
				return
			}
			swaps := max(1, size/2)
			for k := 0; k < swaps; k++ {
				i := lo + rand.Intn(size)
				j := lo + rand.Intn(size)
				if i != j {
					sa.display[i], sa.display[j] = sa.display[j], sa.display[i]
					sa.swapped[i] = true
					sa.swapped[j] = true
				}
			}
		}
		split := max(0, min(sa.favCount, n))
		swapWithin(0, split)
		swapWithin(split, n)
	} else {
		lockProgress := (stepProg - 0.45) / 0.55
		lockCount := min(n, int(float64(n)*lockProgress)+1)
		for i := 0; i < lockCount; i++ {
			want := sa.target[i]
			if sa.display[i] != want {
				if j := slices.Index(sa.display[i:], want); j > 0 {
					sa.display[i], sa.display[i+j] = sa.display[i+j], sa.display[i]
					sa.swapped[i] = true
					sa.swapped[i+j] = true
				}
			}
		}
	}
}

func (m *model) requestArt(path string) tea.Cmd {
	if m.cancelArt != nil {
		m.cancelArt()
	}
	if m.art.Path != path {
		m.art = art{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelArt = cancel
	load := loadArt(ctx, m.Root, path, m.tracks[path])
	return func() tea.Msg {
		result := load()
		if ctx.Err() != nil {
			return nil
		}
		return result
	}
}

func (m *model) stop() {
	if m.cancelArt != nil {
		m.cancelArt()
		m.cancelArt = nil
	}
	m.player.stop()
	m.player = nil
	if m.cancelAudio != nil {
		m.cancelAudio()
		m.cancelAudio = nil
	}
	m.paused = false
	m.analyzing = false
	m.audio = samples{}
	m.levels = [32]float64{}
	m.waterfall = waterfallHistory{}
	m.peaks = [32]float64{}
}

func (m *model) start(p string, sec float64) tea.Cmd {
	_, ok := m.tracks[p]
	if !ok {
		return nil
	}
	m.stop()
	s, e := play(filepath.Join(m.Root, filepath.FromSlash(p)), sec, m.Volume)
	if e != nil {
		m.setStatus("mpv error: "+e.Error(), "err")
		return nil
	}
	m.Current = p
	m.Position = sec
	m.player = s
	m.scroll = 0
	if m.statusKind == "err" {
		m.setStatus("", "")
	}
	if idx := slices.Index(m.rows, p); idx >= 0 {
		m.row = idx
	}
	return tea.Batch(m.ensureTick(), m.requestArt(p))
}

func (m *model) next(delta int, auto bool) tea.Cmd {
	q := m.Collection
	if len(q) == 0 {
		m.stop()
		return nil
	}
	if auto && m.Repeat == 1 && m.Current != "" {
		return m.start(m.Current, 0)
	}
	i := slices.Index(q, m.Current)
	if i < 0 {
		i = 0
	} else {
		i += delta
	}
	if auto && i >= len(q) && m.Repeat != 2 {
		m.stop()
		m.Position = 0
		m.setStatus("Collection playback finished", "")
		return nil
	}
	return m.start(q[(i+len(q))%len(q)], 0)
}

func (m *model) pulse() tea.Cmd {
	m.tickRunning = false
	m.frame++
	if m.shuffleAnim.active {
		m.stepShuffleAnim()
	}
	var nextCmd tea.Cmd
	if m.player != nil {
	drain:
		for {
			select {
			case ev, ok := <-m.player.events:
				if !ok || ev.Event == "end-file" {
					if ev.Reason == "eof" {
						nextCmd = m.next(1, true)
						break drain
					}
					m.stop()
					m.setStatus("mpv error — check audio file and output device", "err")
					break drain
				}
				if x, ok := ev.Data.(float64); ok {
					if ev.Name == "time-pos" {
						m.Position = x
					} else if ev.Name == "duration" && !m.loading {
						t := m.tracks[m.Current]
						t.Seconds = x
						if t.Path != "" {
							m.tracks[m.Current] = t
						}
					}
				}
			default:
				break drain
			}
		}
		if m.player != nil && !m.paused {
			needAnalyze := m.mode == "" || m.mode == "full" || (m.mode == "search" && m.prevMode != "picker")
			if needAnalyze && !m.analyzing && (m.audio.source == nil || m.Position < m.audio.start || m.Position >= m.audio.start+11.8) {
				m.analyzing = true
				var ctx context.Context
				ctx, m.cancelAudio = context.WithCancel(context.Background())
				nextCmd = tea.Batch(nextCmd, analyze(ctx, m.player, filepath.Join(m.Root, filepath.FromSlash(m.Current)), m.Position))
			}
			if !needAnalyze {
				return tea.Batch(nextCmd, m.ensureTick())
			}
			v := m.audio.bands(m.Position)
			if m.Stage == 5 {
				m.waterfall.push(v)
			}
			for i, x := range v {
				m.levels[i] = max(x, m.levels[i]*0.84)
				if m.levels[i] > m.peaks[i] {
					m.peaks[i] = m.levels[i]
				} else {
					m.peaks[i] = max(0, m.peaks[i]-0.025)
				}
			}
		} else if m.paused {
			for i := range m.levels {
				m.levels[i] *= 0.72
				m.peaks[i] *= 0.85
			}
		}
	}
	return tea.Batch(nextCmd, m.ensureTick())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = v.Width, v.Height

	case catalog:
		m.loading = false
		if v.err != nil {
			m.setStatus("Cannot read music folder — press , for Settings", "err")
			if errors.Is(v.err, os.ErrNotExist) {
				m.mode = "root"
				m.input = m.Root
			}
			break
		}
		m.catalog = v
		m.Cache = v.tracks
		if m.status == "Rescanning library…" {
			m.setStatus("", "")
		}
		m.buildSources()
		if _, ok := m.tracks[m.Current]; !ok {
			m.Current = ""
			m.Position = 0
			m.stop()
		}
		m.Collection = slices.DeleteFunc(m.Collection, func(p string) bool { _, ok := m.tracks[p]; return !ok })
		m.OriginalOrder = slices.DeleteFunc(m.OriginalOrder, func(p string) bool { _, ok := m.tracks[p]; return !ok })
		m.applyFavoritePartition()
		m.refresh()
		if len(m.Collection) == 0 && (m.mode == "" || m.mode == "picker") {
			m.mode = "picker"
		}
		if subj := m.subject(); subj != "" {
			cmd = m.requestArt(subj)
		}

	case kittyAckMsg:
		if v.id == m.kittyImgID {
			m.kittyTx = ""
		}

	case art:
		if v.Path == m.subject() {
			m.kittyKey = ""
			m.art = v
		}

	case tick:
		cmd = m.pulse()

	case samples:
		if v.source == m.player {
			m.audio = v
			m.analyzing = false
		}

	case mediaUpdate:
		if v.JobID != m.mediaJobID {
			break
		}
		m.mediaProg = v
		if v.Finished {
			m.mediaRunning = false
			if m.cancelMedia != nil {
				m.cancelMedia()
				m.cancelMedia = nil
			}
			m.mediaCh = nil
			if v.Label == "Lyrics fetch" {
				if v.Err != nil {
					m.setStatus("Lyrics: "+v.Err.Error(), "err")
				} else {
					m.setStatus(v.Current, "ok")
				}
			} else if v.Label == "YouTube" {
				if v.Saved > 0 {
					msg := fmt.Sprintf("YouTube: %d downloaded", v.Saved)
					if v.Skipped > 0 {
						msg += fmt.Sprintf(", %d skipped", v.Skipped)
					}
					if v.Failed > 0 {
						msg += fmt.Sprintf(", %d failed", v.Failed)
					}
					m.setStatus(msg, "ok")
				} else if v.Err != nil {
					m.setStatus("YouTube: "+v.Err.Error(), "err")
				} else if v.Skipped > 0 {
					m.setStatus(fmt.Sprintf("YouTube: already exists (%d skipped)", v.Skipped), "")
				}
			} else {
				if v.Saved > 0 {
					msg := fmt.Sprintf("%s complete: %d saved", v.Label, v.Saved)
					if v.Skipped > 0 {
						msg += fmt.Sprintf(", %d skipped", v.Skipped)
					}
					if v.Failed > 0 {
						msg += fmt.Sprintf(", %d failed", v.Failed)
					}
					m.setStatus(msg, "ok")
				} else if v.Failed > 0 && v.Err != nil {
					m.setStatus(v.Label+": "+v.Err.Error(), "err")
				} else if v.Skipped > 0 {
					m.setStatus(fmt.Sprintf("%s: cover already exists (%d skipped)", v.Label, v.Skipped), "")
				}
			}
			if v.Rescan {
				cmd = m.scan()
			} else if v.ReloadArt {
				if subj := m.subject(); subj != "" {
					cmd = m.requestArt(subj)
				}
			}
		} else if m.mediaCh != nil {
			cmd = tea.Batch(waitMedia(m.mediaCh), m.ensureTick())
		}

	case chatEvent:
		if v.JobID != m.chatJobID {
			break
		}
		if v.Status != "" {
			m.chatStatus = v.Status
		}
		if v.Err != nil {
			m.chatRunning = false
			m.chatStatus = ""
			if m.cancelChat != nil {
				m.cancelChat()
				m.cancelChat = nil
			}
			m.chatCh = nil
			m.chatHistory = append(m.chatHistory, chatMessage{
				Role: "assistant",
				Text: "Error: " + v.Err.Error(),
				Time: time.Now().Format("15:04"),
			})
			m.chatScroll = 0
			m.setStatus("Chat: "+v.Err.Error(), "err")
		} else if v.Reply != nil {
			m.chatRunning = false
			m.chatStatus = ""
			if m.cancelChat != nil {
				m.cancelChat()
				m.cancelChat = nil
			}
			m.chatCh = nil
			m.chatHistory = append(m.chatHistory, *v.Reply)
			m.chatScroll = 0
		} else if m.chatCh != nil {
			cmd = tea.Batch(waitChat(m.chatCh), m.ensureTick())
		}

	case aiEvent:
		if v.JobID != m.aiJobID {
			break
		}
		if v.Phase != "" {
			if v.Phase == "Error" {
				m.aiFailedAt = m.aiPhase
			}
			m.aiPhase = v.Phase
		}
		if v.Total > 0 {
			m.aiStep, m.aiTotal = v.Step, v.Total
		}
		if v.Line != "" {
			m.aiLogs = append(m.aiLogs, v.Line)
			if len(m.aiLogs) > 200 {
				m.aiLogs = m.aiLogs[len(m.aiLogs)-200:]
			}
			m.aiLogScroll = max(0, len(m.aiLogs)-1)
		}
		if v.Result != nil {
			res := *v.Result
			m.aiRunning = false
			m.aiElapsed = time.Since(m.aiStartedAt)
			if m.cancelAI != nil {
				m.cancelAI()
				m.cancelAI = nil
			}
			m.aiCh = nil
			if res.Err != nil {
				m.setStatus("AI: "+res.Err.Error(), "err")
				if res.Rescan {
					cmd = m.scan()
				}
				break
			}
			if res.Name != "" && len(res.Paths) > 0 {
				name := res.Name
				for i := 2; m.Lists[name] != nil; i++ {
					name = fmt.Sprintf("%s %d", res.Name, i)
				}
				m.Lists[name] = res.Paths
				m.buildSources()
				// Also offer immediate collection load or highlight
				m.setStatus(fmt.Sprintf("AI created playlist '%s' (%d tracks) — open o", name, len(res.Paths)), "ok")
			} else if len(res.Paths) > 0 || res.Rescan {
				note := fmt.Sprintf("AI finished: %d item(s)", len(res.Paths))
				if res.Note != "" {
					note += " · " + res.Note
				}
				m.setStatus(note, "ok")
				cmd = m.scan()
			} else if res.Note != "" {
				m.setStatus("AI: "+res.Note, "")
			} else {
				m.setStatus("AI completed — no file changes needed", "ok")
			}
			if len(res.Plan) > 0 {
				m.plan = res.Plan
				m.mode = "review"
				m.menu = 0
				m.setStatus(fmt.Sprintf("Review %d proposed change(s)", len(res.Plan)), "ok")
			} else if res.ReloadArt && cmd == nil {
				if subj := m.subject(); subj != "" {
					cmd = m.requestArt(subj)
				}
			}
		} else if m.aiCh != nil {
			cmd = tea.Batch(waitAI(m.aiCh), m.ensureTick())
		}

	case tea.KeyMsg:
		old := m.subject()
		cmd = m.key(v)
		if old != m.subject() && m.Current == "" && m.subject() != "" {
			cmd = tea.Batch(cmd, m.requestArt(m.subject()))
		}
	}
	if kcmd := m.syncKittyCover(); kcmd != nil {
		cmd = tea.Batch(cmd, kcmd)
	}
	return m, cmd
}

func (m *model) lookupAgent() string {
	if m.AutoIdentify {
		return m.Agent
	}
	return ""
}

func (m *model) startCoverJob(single bool) tea.Cmd {
	if m.mediaRunning {
		m.setStatus("A download is already running — press Ctrl+X to cancel", "warn")
		return nil
	}
	var relDir string
	var tracks []Track
	if m.mode == "picker" {
		if m.pickerRow < 0 || m.pickerRow >= len(m.pickerRows) {
			return nil
		}
		src := m.sources[m.pickerRows[m.pickerRow]]
		if src.Kind == "dir" {
			relDir = strings.TrimPrefix(src.ID, "dir:")
			for _, p := range src.Tracks {
				tracks = append(tracks, m.tracks[p])
			}
			single = false
		} else if len(src.Tracks) > 0 {
			p := src.Tracks[0]
			relDir = m.tracks[p].Dir
			tracks = []Track{m.tracks[p]}
			single = true
		}
	} else {
		p := m.focus()
		if p == "" {
			p = m.Current
		}
		if p == "" {
			m.setStatus("No track selected for cover download", "warn")
			return nil
		}
		t := m.tracks[p]
		relDir = t.Dir
		if single {
			tracks = []Track{t}
		} else {
			for _, path := range m.paths {
				if m.tracks[path].Dir == relDir {
					tracks = append(tracks, m.tracks[path])
				}
			}
		}
	}
	if len(tracks) == 0 {
		m.setStatus("No tracks found for cover download", "warn")
		return nil
	}
	m.mediaJobID++
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	m.cancelMedia = cancel
	m.mediaRunning = true
	m.mediaCh = startCoverDownload(ctx, m.mediaJobID, m.Root, relDir, tracks, single, m.lookupAgent())
	m.mediaProg = mediaUpdate{JobID: m.mediaJobID, Label: "Cover download", Total: len(tracks)}
	return tea.Batch(waitMedia(m.mediaCh), m.ensureTick())
}

func (m *model) startLyricsJob() tea.Cmd {
	if m.mediaRunning {
		m.setStatus("A download is already running — press Ctrl+X to cancel", "warn")
		return nil
	}
	p := m.subject()
	if m.mode == "" && m.focus() != "" {
		p = m.focus()
	}
	if p == "" {
		m.setStatus("Select or play a track to fetch lyrics", "warn")
		return nil
	}
	t := m.tracks[p]
	m.mediaJobID++
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancelMedia = cancel
	m.mediaRunning = true
	m.mediaCh = startLyricsDownload(ctx, m.mediaJobID, m.Root, t, m.lookupAgent())
	m.mediaProg = mediaUpdate{JobID: m.mediaJobID, Label: "Lyrics fetch", Total: 1, Current: label(t)}
	return tea.Batch(waitMedia(m.mediaCh), m.ensureTick())
}

func (m *model) startYouTubeJob(rawInput string) tea.Cmd {
	if m.mediaRunning {
		m.setStatus("A download is already running — press Ctrl+X to cancel", "warn")
		return nil
	}
	raw := strings.TrimSpace(rawInput)
	if raw == "" {
		m.setStatus("Enter a YouTube URL or song title", "warn")
		return nil
	}
	defaultDir := "Downloads"
	if p := m.subject(); p != "" {
		if d := m.tracks[p].Dir; d != "" && d != "." && valid(d) {
			defaultDir = d
		}
	}
	m.mediaJobID++
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	m.cancelMedia = cancel
	m.mediaRunning = true
	m.mediaCh = startYouTubeDownload(ctx, m.mediaJobID, m.Root, defaultDir, raw)
	m.mediaProg = mediaUpdate{JobID: m.mediaJobID, Label: "YouTube", Total: 1, Current: truncateWords(raw, 48)}
	m.setStatus("Starting YouTube download…", "")
	return tea.Batch(waitMedia(m.mediaCh), m.ensureTick())
}

func (m *model) submitChat() tea.Cmd {
	if m.chatRunning {
		m.setStatus("Wait for the agent reply or press Ctrl+X to cancel", "warn")
		return nil
	}
	text := strings.TrimSpace(m.chatInput)
	if text == "" {
		return nil
	}
	m.chatInput = ""
	m.chatHistory = append(m.chatHistory, chatMessage{
		Role: "user",
		Text: text,
		Time: time.Now().Format("15:04"),
	})
	m.chatScroll = 0

	var cur Track
	if subj := m.subject(); subj != "" {
		cur = m.tracks[subj]
	}
	col := make([]Track, 0, len(m.Collection))
	for _, p := range m.Collection {
		if t, ok := m.tracks[p]; ok {
			col = append(col, t)
		}
	}
	m.chatJobID++
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	m.cancelChat = cancel
	m.chatRunning = true
	m.chatStatus = "Thinking…"
	m.chatCh = startChatJob(ctx, m.chatJobID, m.Agent, cur, col, m.dirs, len(m.paths), slices.Clone(m.chatHistory))
	return tea.Batch(waitChat(m.chatCh), m.ensureTick())
}

func (m *model) applyLatestChatProposal() tea.Cmd {
	for i := len(m.chatHistory) - 1; i >= 0; i-- {
		prop := m.chatHistory[i].Proposal
		if prop == nil || prop.Applied {
			continue
		}
		if prop.Kind == "playlist" {
			var paths []string
			for _, it := range prop.Items {
				if it.ID >= 1 && it.ID <= len(m.Collection) {
					paths = add(paths, m.Collection[it.ID-1])
				}
			}
			if len(paths) == 0 {
				m.setStatus("No matching tracks in active collection for proposal", "warn")
				return nil
			}
			baseName := prop.Name
			if baseName == "" {
				baseName = "Chat Mix"
			}
			name := baseName
			for k := 2; m.Lists[name] != nil; k++ {
				name = fmt.Sprintf("%s %d", baseName, k)
			}
			m.Lists[name] = paths
			prop.Applied = true
			m.buildSources()
			m.setStatus(fmt.Sprintf("Saved playlist '%s' (%s)", name, trackWord(len(paths))), "ok")
			return nil
		}
		if prop.Kind == "download" {
			var plan []change
			for _, x := range prop.Items {
				x.Artist = sanitizeFilename(x.Artist)
				x.Title = sanitizeFilename(x.Title)
				x.Genre = sanitizeFilename(x.Genre)
				if x.Genre == "" || !valid(x.Genre) {
					x.Genre = "Downloads"
				}
				if x.Title == "" || !valid(x.Title) {
					continue
				}
				name := x.Title
				if x.Artist != "" {
					name = x.Artist + " — " + name
				}
				plan = append(plan, change{To: filepath.ToSlash(filepath.Join(x.Genre, name+".mp3")), Song: x})
			}
			if len(plan) == 0 {
				m.setStatus("No valid download items in proposal", "warn")
				return nil
			}
			prop.Applied = true
			m.plan = plan
			m.mode = "review"
			m.menu = 0
			m.setStatus(fmt.Sprintf("Review %d proposed download(s)", len(plan)), "ok")
			return nil
		}
	}
	m.setStatus("No pending proposal to apply", "")
	return nil
}

func (m *model) scopedTracks() []Track {
	var out []Track
	switch m.scope {
	case 0: // Active Collection
		for _, p := range m.Collection {
			if t, ok := m.tracks[p]; ok {
				out = append(out, t)
			}
		}
	case 1: // Current Track
		if p := m.subject(); p != "" {
			if t, ok := m.tracks[p]; ok {
				out = append(out, t)
			}
		}
	case 2: // Full Library
		for _, p := range m.paths {
			out = append(out, m.tracks[p])
		}
	}
	return out
}

func (m *model) submitAI() tea.Cmd {
	act := featureByKey(m.actionKey)
	j := job{
		ActionKey: act.Key,
		Agent:     m.Agent,
		Prompt:    strings.TrimSpace(m.input),
		Root:      m.Root,
		Folders:   m.dirs,
	}
	if act.NeedsTracks {
		j.Tracks = m.scopedTracks()
		if len(j.Tracks) == 0 {
			m.setStatus("No tracks in selected scope ("+aiScopes[m.scope]+")", "warn")
			m.mode = "ai"
			return nil
		}
	} else {
		if j.Prompt == "" {
			m.setStatus("Describe what music to download", "warn")
			return nil
		}
		if p := m.subject(); p != "" {
			j.TargetDir = m.tracks[p].Dir
		}
	}

	m.aiJobID++
	j.JobID = m.aiJobID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	m.cancelAI = cancel
	m.aiRunning = true
	m.aiPhase = "Preparing"
	m.aiFailedAt = ""
	m.aiHasDownload = act.Key == "ai_download" || act.Key == "ai_media"
	m.aiTaskName = act.Name
	m.aiScopeName = aiScopes[m.scope]
	m.aiTrackCount = len(j.Tracks)
	m.aiStartedAt = time.Now()
	m.aiElapsed = 0
	m.aiStep, m.aiTotal = 0, 0
	scopeLine := fmt.Sprintf("Task: %s · Agent: %s", act.Name, m.Agent)
	if act.NeedsTracks {
		scopeLine += fmt.Sprintf(" · Scope: %s (%d tracks)", m.aiScopeName, len(j.Tracks))
	}
	m.aiLogs = []string{stampLine(scopeLine)}
	if j.Prompt != "" {
		m.aiLogs = append(m.aiLogs, stampLine("Prompt: "+j.Prompt))
	}
	m.aiLogScroll = len(m.aiLogs) - 1
	m.aiCh = startAIJob(ctx, j)
	m.setStatus(fmt.Sprintf("Running %s: %s…", m.Agent, act.Name), "")
	m.mode = "ai_live"
	return tea.Batch(waitAI(m.aiCh), m.ensureTick())
}

func (m *model) applyPlan() tea.Cmd {
	root := m.Root
	var downloads []change
	moved := 0
	var moveErr error
	for _, p := range m.plan {
		if p.Skip {
			continue
		}
		if p.From == "" {
			downloads = append(downloads, p)
			continue
		}
		if moveErr = move(root, p.From, p.To); moveErr != nil {
			m.setStatus(fmt.Sprintf("Moved %d file(s); failed on %s: %v", moved, p.From, moveErr), "err")
			break
		}
		m.replace(p.From, p.To)
		moved++
	}
	m.plan = nil
	if len(downloads) == 0 || moveErr != nil {
		m.mode = ""
		if len(m.Collection) == 0 {
			m.mode = "picker"
		}
		if moved > 0 && moveErr == nil {
			m.setStatus(fmt.Sprintf("Applied %d file change(s)", moved), "ok")
		}
		return m.scan()
	}
	m.aiJobID++
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	m.cancelAI = cancel
	m.aiRunning = true
	m.aiPhase = "Downloading"
	m.aiFailedAt = ""
	m.aiHasDownload = true
	m.aiTaskName = "Approved Downloads"
	m.aiStartedAt = time.Now()
	m.aiStep, m.aiTotal = 0, len(downloads)
	m.aiLogs = append(m.aiLogs, stampLine(fmt.Sprintf("Starting %d approved download(s)…", len(downloads))))
	m.aiCh = startAIDownloads(ctx, m.aiJobID, root, downloads)
	m.mode = "ai_live"
	return tea.Batch(waitAI(m.aiCh), m.ensureTick())
}
