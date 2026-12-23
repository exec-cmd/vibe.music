package player

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) textMode() bool {
	switch m.mode {
	case "search", "name", "prompt", "yt_prompt", "root":
		return true
	}
	return false
}

func (m *model) returnMode() string {
	if len(m.Collection) == 0 {
		return "picker"
	}
	return ""
}

func (m *model) edit(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		if m.mode == "search" {
			m.query = ""
			if m.prevMode == "picker" {
				m.refreshPicker()
			} else {
				m.refresh()
			}
			m.mode = m.prevMode
			return nil
		}
		if m.mode == "prompt" || m.mode == "yt_prompt" {
			m.mode = "ai"
			return nil
		}
		if m.mode == "name" && m.prevMode == "picker" {
			m.mode = "picker"
			return nil
		}
		m.mode = m.returnMode()
		return nil

	case "enter":
		switch m.mode {
		case "root":
			root := strings.TrimSpace(m.input)
			if strings.HasPrefix(root, "~/") {
				home, _ := os.UserHomeDir()
				root = filepath.Join(home, root[2:])
			}
			if !filepath.IsAbs(root) || filepath.Clean(root) == "/" {
				m.setStatus("Enter an absolute directory path", "warn")
				return nil
			}
			root = filepath.Clean(root)
			if e := os.MkdirAll(root, 0755); e != nil {
				m.setStatus(e.Error(), "err")
				return nil
			}
			if root != m.Root {
				m.stop()
				m.Root = root
				m.Cache = map[string]Track{}
				m.Current = ""
				m.Position = 0
				m.Collection = nil
				m.OriginalOrder = nil
				m.SelectedSources = nil
				m.pickerSel = map[string]bool{}
				m.Favorites = nil
				m.Lists = map[string][]string{}
				m.query = ""
				m.marks = map[string]bool{}
				m.rows = nil
				m.art = art{}
			}
			m.mode = "picker"
			return m.scan()

		case "name":
			name := clean(m.input)
			if name == "" {
				m.setStatus("Enter a playlist name", "warn")
				return nil
			}
			if m.prevMode == "picker" {
				tracks, _, _ := m.selectedTracksPreview()
				if len(tracks) == 0 && m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
					tracks = slices.Clone(m.sources[m.pickerRows[m.pickerRow]].Tracks)
				}
				if len(tracks) == 0 {
					m.setStatus("Select a directory or playlist with tracks first", "warn")
					m.mode = "picker"
					return nil
				}
				m.Lists[name] = slices.Clone(tracks)
				m.buildSources()
				m.setStatus(fmt.Sprintf("Saved playlist '%s' (%s)", name, trackWord(len(tracks))), "ok")
				m.mode = "picker"
				return nil
			}
			if m.Lists[name] == nil {
				m.Lists[name] = []string{}
			}
			target := m.focus()
			if target == "" {
				target = m.Current
			}
			if target != "" {
				m.Lists[name] = add(m.Lists[name], target)
				m.setStatus("Added track to playlist '"+name+"'", "ok")
			} else if len(m.Collection) > 0 {
				m.Lists[name] = slices.Clone(m.Collection)
				m.setStatus("Saved active collection as '"+name+"'", "ok")
			}
			m.buildSources()
			m.mode = m.returnMode()
			return nil

		case "prompt":
			return m.submitAI()

		case "yt_prompt":
			cmd := m.startYouTubeJob(m.input)
			if strings.TrimSpace(m.input) == "" {
				return cmd
			}
			m.input = ""
			if m.prevMode == "picker" {
				m.mode = "picker"
			} else {
				m.mode = m.returnMode()
			}
			return cmd

		case "search":
			m.mode = m.prevMode
			return nil
		}
		m.mode = m.returnMode()
		return nil

	case "backspace", "ctrl+h":
		r := []rune(m.input)
		if len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	case "ctrl+u":
		m.input = ""
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			m.input += string(k.Runes)
			if k.Type == tea.KeySpace && len(k.Runes) == 0 {
				m.input += " "
			}
		}
	}
	if m.mode == "search" {
		m.query = m.input
		if m.prevMode == "picker" {
			m.pickerRow = 0
			m.refreshPicker()
		} else {
			m.row = 0
			m.refresh()
		}
	}
	return nil
}

func (m *model) cycleTheme(delta int) {
	idx := slices.Index(themeNames, m.Theme)
	if idx < 0 {
		idx = 0
	}
	m.Theme = themeNames[(idx+delta+len(themeNames))%len(themeNames)]
	m.setStatus("Theme: "+m.Theme, "ok")
}

func (m *model) cycleTransparency(delta int) {
	m.Transparency = (m.Transparency + delta + len(transparencyNames)) % len(transparencyNames)
	m.setStatus("Transparency: "+transparencyNames[m.Transparency], "ok")
}

func (m *model) key(k tea.KeyMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	if m.mode == "ai_chat" {
		return m.chatKey(k)
	}
	if m.textMode() {
		return m.edit(k)
	}
	if key == "ctrl+x" {
		if m.aiRunning && m.cancelAI != nil {
			m.cancelAI()
			m.setStatus("Cancelling AI task…", "warn")
			return nil
		}
		if m.mediaRunning && m.cancelMedia != nil {
			m.cancelMedia()
			m.setStatus("Cancelling download…", "warn")
			return nil
		}
	}

	dir := 0
	switch key {
	case "up", "k":
		dir = -1
	case "down", "j":
		dir = 1
	case "pgdown":
		dir = max(1, m.h-10)
	case "pgup":
		dir = -max(1, m.h-10)
	case "g", "home":
		dir = -10000000
	case "G", "end":
		dir = 10000000
	}

	// Overlay modes
	switch m.mode {
	case "help", "lyrics", "paths":
		if key == "esc" || key == "q" || (m.mode == "help" && key == "?") || (m.mode == "lyrics" && key == "t") {
			m.mode = m.returnMode()
			m.scroll = 0
			return nil
		}
		if m.mode == "lyrics" && key == "T" {
			return m.startLyricsJob()
		}
		if m.mode == "paths" && key == "tab" {
			m.mode = "review"
			m.scroll = 0
			return nil
		}
		if dir != 0 {
			m.scroll = max(0, min(m.scroll+dir, max(0, len(m.options())-(m.h-10))))
			return nil
		}
		return m.transportKey(key)

	case "full":
		if key == "esc" || key == "q" || key == "V" {
			m.mode = m.returnMode()
			return nil
		}
		return m.transportKey(key)

	case "ai_live":
		if key == "esc" || key == "q" {
			m.mode = m.returnMode()
			return nil
		}
		if dir != 0 {
			m.aiLogScroll = max(0, min(m.aiLogScroll+dir, max(0, len(m.aiLogs)-1)))
			return nil
		}
		if key == "enter" && !m.aiRunning {
			if len(m.plan) > 0 {
				m.mode = "review"
				m.menu = 0
				return nil
			}
			m.mode = "ai"
			return nil
		}
		return m.transportKey(key)

	case "settings":
		if key == "esc" || key == "q" || key == "," {
			if m.prevMode == "picker" {
				m.mode = "picker"
			} else {
				m.mode = m.returnMode()
			}
			return nil
		}
		m.menu = max(0, min(m.menu+dir, len(settingsDefs)-1))
		delta := 0
		if key == "enter" || key == "right" || key == "l" || key == " " {
			delta = 1
		} else if key == "left" || key == "h" {
			delta = -1
		}
		if delta != 0 {
			switch settingsDefs[m.menu].Key {
			case "theme":
				m.cycleTheme(delta)
			case "transparency":
				m.cycleTransparency(delta)
			case "contrast":
				m.SurfaceTint = (m.SurfaceTint + delta + len(surfaceTintNames)) % len(surfaceTintNames)
				m.setStatus("Surface contrast: "+surfaceTintNames[m.SurfaceTint], "ok")
			case "frame":
				m.FrameStyle = (m.FrameStyle + delta + len(frameStyleNames)) % len(frameStyleNames)
				m.setStatus("Frame style: "+frameStyleNames[m.FrameStyle], "ok")
			case "bar":
				m.BarStyle = (m.BarStyle + delta + len(barStyleNames)) % len(barStyleNames)
				m.setStatus("Progress bar: "+barStyleNames[m.BarStyle], "ok")
			case "cover":
				m.CoverMode = (m.CoverMode + delta + len(coverModeNames)) % len(coverModeNames)
				m.kittyKey = ""
				m.setStatus("Cover render: "+coverModeNames[m.CoverMode], "ok")
			case "stage":
				m.Stage = (m.Stage + delta + len(stageNames)) % len(stageNames)
				m.setStatus("Stage: "+stageNames[m.Stage], "ok")
			case "repeat":
				m.Repeat = (m.Repeat + delta + 3) % 3
				m.setStatus("Repeat: "+[]string{"Off", "Track", "Collection"}[m.Repeat], "ok")
			case "folder":
				if !m.aiRunning && !m.loading && delta > 0 {
					m.mode = "root"
					m.input = m.Root
				}
			case "rescan":
				if !m.loading && delta > 0 {
					if m.prevMode == "picker" {
						m.mode = "picker"
					} else {
						m.mode = m.returnMode()
					}
					m.Cache = map[string]Track{}
					m.setStatus("Rescanning library…", "")
					return m.scan()
				}
			case "autoIdentify":
				m.AutoIdentify = !m.AutoIdentify
				m.setStatus("Auto AI lookup: "+m.settingsValue("autoIdentify"), "ok")
			case "agent":
				idx := slices.Index(agents, m.Agent)
				if idx < 0 {
					idx = 0
				}
				m.Agent = agents[(idx+delta+len(agents))%len(agents)]
				m.setStatus("AI Agent: "+m.Agent, "ok")
			}
		}
		return nil

	case "ai":
		if key == "esc" || key == "q" {
			if m.prevMode == "picker" {
				m.mode = "picker"
			} else {
				m.mode = m.returnMode()
			}
			return nil
		}
		m.menu = max(0, min(m.menu+dir, len(featureActions)-1))
		switch key {
		case "tab", "right", "l":
			m.scope = (m.scope + 1) % len(aiScopes)
		case "left", "h":
			m.scope = (m.scope - 1 + len(aiScopes)) % len(aiScopes)
		case "[", "A":
			idx := max(0, slices.Index(agents, m.Agent))
			m.Agent = agents[(idx-1+len(agents))%len(agents)]
			m.setStatus("AI Agent: "+m.Agent, "ok")
		case "]":
			idx := max(0, slices.Index(agents, m.Agent))
			m.Agent = agents[(idx+1)%len(agents)]
			m.setStatus("AI Agent: "+m.Agent, "ok")
		case "L":
			if len(m.aiLogs) > 0 {
				m.mode = "ai_live"
			}
		case "enter":
			act := featureActions[m.menu]
			backTo := m.returnMode()
			if m.prevMode == "picker" {
				backTo = "picker"
			}
			switch act.Key {
			case "yt_download":
				m.mode = "yt_prompt"
				m.input = ""
			case "fetch_cover":
				m.mode = backTo
				return m.startCoverJob(true)
			case "fetch_folder":
				m.mode = backTo
				return m.startCoverJob(false)
			case "fetch_lyrics":
				m.mode = backTo
				return m.startLyricsJob()
			case "ai_chat":
				m.mode = "ai_chat"
				m.chatScroll = 0
			default:
				m.actionKey = act.Key
				m.action = m.menu
				m.mode = "prompt"
				m.input = ""
			}
		}
		return nil

	case "review":
		if key == "esc" || key == "q" {
			m.plan = nil
			m.mode = m.returnMode()
			m.setStatus("Discarded proposed changes", "")
			return nil
		}
		if len(m.plan) == 0 {
			m.mode = m.returnMode()
			return nil
		}
		m.menu = max(0, min(m.menu+dir, len(m.plan)-1))
		switch key {
		case "tab":
			m.mode = "paths"
			m.scroll = 0
		case " ":
			m.plan[m.menu].Skip = !m.plan[m.menu].Skip
		case "enter":
			return m.applyPlan()
		}
		return nil
	}

	// Sources mode (kew-style directory & playlist selector)
	if m.mode == "picker" {
		if dir != 0 {
			m.pickerRow = max(0, min(m.pickerRow+dir, len(m.pickerRows)-1))
			return nil
		}
		switch key {
		case "q":
			// When returning from an active session, q goes back to player without stopping music.
			if len(m.Collection) > 0 {
				m.mode = ""
				return nil
			}
			return tea.Quit
		case "o":
			if len(m.Collection) > 0 {
				m.mode = ""
			}
			return nil
		case "esc":
			if m.query != "" {
				m.query = ""
				m.refreshPicker()
				return nil
			}
			if len(m.Collection) > 0 {
				m.mode = ""
			}
			return nil
		case " ":
			if m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
				src := m.sources[m.pickerRows[m.pickerRow]]
				m.pickerSel[src.ID] = !m.pickerSel[src.ID]
				if !m.pickerSel[src.ID] {
					delete(m.pickerSel, src.ID)
				}
				return m.syncCollectionFromPicker()
			}
			return nil
		case "A":
			allSelected := len(m.pickerRows) > 0
			for _, idx := range m.pickerRows {
				if !m.pickerSel[m.sources[idx].ID] {
					allSelected = false
					break
				}
			}
			if allSelected {
				for _, idx := range m.pickerRows {
					delete(m.pickerSel, m.sources[idx].ID)
				}
				cmd := m.syncCollectionFromPicker()
				m.setStatus("Cleared selection — playback stopped", "")
				return cmd
			}
			for _, idx := range m.pickerRows {
				m.pickerSel[m.sources[idx].ID] = true
			}
			return m.syncCollectionFromPicker()
		case "enter":
			return m.activatePickedSources()
		case "p":
			// Toggle play/pause while browsing sources
			return m.transportKey(" ")
		case "n":
			// Create a playlist from selected (or highlighted) sources
			m.prevMode = "picker"
			m.mode = "name"
			m.input = ""
			return nil
		case "e":
			if m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
				src := m.sources[m.pickerRows[m.pickerRow]]
				if src.Kind == "playlist" || src.Kind == "favorites" {
					if err := exportM3U(m.Root, src.Name, src.Tracks); err != nil {
						m.setStatus("Export failed: "+err.Error(), "err")
					} else {
						m.setStatus("Exported '"+src.Name+".m3u'", "ok")
						return m.scan()
					}
				} else {
					m.setStatus("Highlight a saved playlist to export .m3u", "warn")
				}
			}
			return nil
		case "d", "delete":
			if m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
				src := m.sources[m.pickerRows[m.pickerRow]]
				if src.Kind == "playlist" {
					delete(m.Lists, src.Name)
					delete(m.pickerSel, src.ID)
					m.buildSources()
					cmd := m.syncCollectionFromPicker()
					m.setStatus("Deleted playlist '"+src.Name+"'", "")
					return cmd
				}
				m.setStatus("Only saved playlists can be deleted here", "warn")
			}
			return nil
		case "/":
			m.prevMode = "picker"
			m.input = m.query
			m.mode = "search"
			return nil
		case "a":
			if m.aiRunning {
				m.mode = "ai_live"
			} else if !m.loading {
				m.prevMode = "picker"
				m.mode = "ai"
				m.menu = 0
				m.scope = 2 // Full Library
			}
			return nil
		case ",":
			m.prevMode = "picker"
			m.mode = "settings"
			m.menu = 0
			return nil
		case "?":
			m.mode = "help"
			m.scroll = 0
			return nil
		}
		return m.transportKey(key)
	}

	// Player mode (m.mode == "")
	if dir != 0 {
		list := m.visibleTracks()
		m.row = max(0, min(m.row+dir, len(list)-1))
		return nil
	}
	p := m.focus()
	switch key {
	case "q":
		return tea.Quit
	case "esc":
		if m.query != "" {
			m.query = ""
			m.refresh()
		}
		return nil
	case "o":
		m.query = ""
		m.refreshPicker()
		m.mode = "picker"
		return nil
	case "enter":
		if p != "" {
			return m.start(p, 0)
		}
	case "/":
		m.prevMode = ""
		m.input = m.query
		m.mode = "search"
		return nil
	case "s":
		return m.triggerShuffle()
	case "u":
		return m.triggerUnshuffle()
	case "f":
		if p != "" {
			if slices.Contains(m.Favorites, p) {
				m.Favorites = drop(m.Favorites, p)
				m.setStatus("Removed from Favorites", "")
			} else {
				m.Favorites = add(m.Favorites, p)
				m.setStatus("Pinned to Favorites", "ok")
			}
			if !m.shuffleAnim.active {
				m.applyFavoritePartition()
				m.refresh()
				if idx := slices.Index(m.rows, p); idx >= 0 {
					m.row = idx
				}
			}
			m.buildSources()
		}
		return nil
	case "p":
		m.prevMode = ""
		m.mode = "name"
		m.input = ""
		return nil
	case "J", "K":
		if p == "" || m.query != "" || m.shuffleAnim.active {
			return nil
		}
		i := slices.Index(m.Collection, p)
		j := i + 1
		if key == "K" {
			j = i - 1
		}
		if i >= 0 && j >= 0 && j < len(m.Collection) {
			if m.isFavorite(m.Collection[i]) != m.isFavorite(m.Collection[j]) {
				m.setStatus("Favorites stay pinned at the top", "")
				return nil
			}
			m.Collection[i], m.Collection[j] = m.Collection[j], m.Collection[i]
			m.row = j
			m.refresh()
		}
		return nil
	case "d", "delete":
		if p != "" && !m.shuffleAnim.active {
			m.Collection = drop(m.Collection, p)
			m.OriginalOrder = drop(m.OriginalOrder, p)
			m.refresh()
			if len(m.Collection) == 0 {
				m.stop()
				m.Current = ""
				m.Position = 0
				m.art = art{}
				m.mode = "picker"
				m.setStatus("Removed last track — playback stopped", "")
				return nil
			}
			if p == m.Current {
				nextTrack := m.Collection[min(m.row, len(m.Collection)-1)]
				if m.player != nil {
					m.setStatus("Removed track — playing "+label(m.tracks[nextTrack]), "")
					return m.start(nextTrack, 0)
				}
				m.Current = ""
				m.Position = 0
				m.art = art{}
			}
			m.setStatus("Removed track", "")
		}
		return nil
	case "a":
		if m.aiRunning {
			m.mode = "ai_live"
		} else if !m.loading {
			m.prevMode = ""
			m.mode = "ai"
			m.menu = 0
			m.scope = 0
		}
		return nil
	case ",":
		m.prevMode = ""
		m.mode = "settings"
		m.menu = 0
		return nil
	case "?":
		m.mode = "help"
		m.scroll = 0
		return nil
	}
	return m.transportKey(key)
}

func (m *model) chatKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.mode = "ai"
		return nil
	case "ctrl+x":
		if m.chatRunning && m.cancelChat != nil {
			m.cancelChat()
			m.setStatus("Cancelling chat request…", "warn")
		}
		return nil
	case "ctrl+n":
		if !m.chatRunning {
			m.chatHistory = nil
			m.chatScroll = 0
			m.setStatus("Started a new chat", "")
		}
		return nil
	case "ctrl+r":
		return m.applyLatestChatProposal()
	case "pgup":
		m.chatScroll += max(2, m.h/3)
		return nil
	case "pgdown":
		m.chatScroll = max(0, m.chatScroll-max(2, m.h/3))
		return nil
	case "up":
		if m.chatInput == "" {
			m.chatScroll += 2
		}
		return nil
	case "down":
		if m.chatInput == "" {
			m.chatScroll = max(0, m.chatScroll-2)
		}
		return nil
	case "enter":
		return m.submitChat()
	case "backspace", "ctrl+h":
		r := []rune(m.chatInput)
		if len(r) > 0 {
			m.chatInput = string(r[:len(r)-1])
		}
		return nil
	case "ctrl+u":
		m.chatInput = ""
		return nil
	default:
		if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
			m.chatInput += string(k.Runes)
			if k.Type == tea.KeySpace && len(k.Runes) == 0 {
				m.chatInput += " "
			}
		}
	}
	return nil
}

func (m *model) transportKey(key string) tea.Cmd {
	switch key {
	case " ":
		if m.player == nil {
			if m.Current != "" {
				return m.start(m.Current, m.Position)
			}
			if p := m.focus(); p != "" {
				return m.start(p, 0)
			}
			return nil
		}
		m.paused = !m.paused
		m.player.send("set_property", "pause", m.paused)
		return m.ensureTick()
	case "+", "=":
		m.Volume = min(100, m.Volume+5)
		m.player.send("set_property", "volume", m.Volume)
	case "-":
		m.Volume = max(0, m.Volume-5)
		m.player.send("set_property", "volume", m.Volume)
	case "[", "<", "left":
		m.player.send("seek", -5, "relative+exact")
	case "]", ">", "right":
		m.player.send("seek", 5, "relative+exact")
	case "n":
		return m.next(1, false)
	case "N":
		return m.next(-1, false)
	case "r":
		m.Repeat = (m.Repeat + 1) % 3
		m.setStatus("Repeat: "+[]string{"Off", "Track", "Collection"}[m.Repeat], "ok")
	case "v":
		m.Stage = (m.Stage + 1) % len(stageNames)
		m.setStatus("View: "+stageNames[m.Stage], "")
	case "V":
		if m.mode == "full" {
			m.mode = m.returnMode()
		} else {
			m.mode = "full"
		}
	case "t":
		if m.mode == "lyrics" {
			m.mode = m.returnMode()
		} else {
			m.mode = "lyrics"
			m.scroll = 0
			m.setStatus("", "")
		}
	}
	return nil
}
