package player

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

var stageNames = []string{"Cover", "Lyrics", "Wave", "Spectrum", "Minimal", "Waterfall", "Orbit", "Mirror"}
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
var eqGlyphs = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

const (
	boldOn  = "\033[1m"
	boldOff = "\033[22m"
	reset   = "\033[0m"
)

type settingsDef struct {
	Key   string
	Group string
	Label string
	Desc  string
	Act   bool
}

var settingsDefs = []settingsDef{
	{Key: "theme", Group: "APPEARANCE", Label: "Theme", Desc: "Choose a studio color palette or Adaptive cover mode."},
	{Key: "transparency", Group: "APPEARANCE", Label: "Transparency", Desc: "Peel canvas, panel, and modal fills for translucent terminals."},
	{Key: "contrast", Group: "APPEARANCE", Label: "Surface Contrast", Desc: "Adjust separation between panels, highlights, and canvas."},
	{Key: "frame", Group: "APPEARANCE", Label: "Frame Style", Desc: "Switch border geometry across panels and overlays."},
	{Key: "bar", Group: "APPEARANCE", Label: "Progress Bar", Desc: "Pick the glyph style for the transport timeline."},
	{Key: "cover", Group: "APPEARANCE", Label: "Cover Render", Desc: "Use Kitty graphics for crisp images or half-blocks fallback."},
	{Key: "stage", Group: "PLAYBACK", Label: "Stage View", Desc: "Select the default right-hand Listening Room stage."},
	{Key: "repeat", Group: "PLAYBACK", Label: "Repeat", Desc: "Cycle Off, current Track, or entire Collection loop."},
	{Key: "folder", Group: "LIBRARY", Label: "Music Folder", Desc: "Change the root directory scanned for music and playlists.", Act: true},
	{Key: "rescan", Group: "LIBRARY", Label: "Rescan Library", Desc: "Rebuild track metadata cache, folders, and playlists.", Act: true},
	{Key: "agent", Group: "AI", Label: "AI Agent", Desc: "Choose which installed AI CLI powers Features and Chat."},
	{Key: "autoIdentify", Group: "AI", Label: "Auto AI lookup", Desc: "Send track metadata to your AI agent for uncertain or missing cover and lyrics matches."},
}

type helpEntry struct {
	Key  string
	Desc string
}

type helpSection struct {
	Title string
	Items []helpEntry
}

var helpSections = []helpSection{
	{
		Title: "PLAYBACK",
		Items: []helpEntry{
			{"Enter", "Play highlighted track"},
			{"Space", "Play or pause"},
			{"n / N", "Next / previous track"},
			{"← → / [ ]", "Seek ±5 seconds"},
			{"+ / -", "Volume ±5%"},
			{"r", "Cycle repeat (Off / Track / All)"},
		},
	},
	{
		Title: "COLLECTION",
		Items: []helpEntry{
			{"↑ ↓ / j k", "Move cursor (g / G top/bottom)"},
			{"/", "Filter tracks (Esc clears)"},
			{"f / p", "Pin Favorite to top / playlist"},
			{"s / u", "Shuffle zones / restore order"},
			{"J / K", "Reorder inside same zone"},
			{"d", "Remove track from collection"},
		},
	},
	{
		Title: "SOURCES",
		Items: []helpEntry{
			{"o", "Toggle Sources (keeps playing)"},
			{"Space", "Toggle source live (syncs queue)"},
			{"A", "Select or clear all sources"},
			{"Enter", "Open active collection & play"},
			{"n / e / d", "New playlist / export .m3u / delete"},
			{"/", "Filter folders & playlists"},
		},
	},
	{
		Title: "FEATURES, CHAT & VIEWS",
		Items: []helpEntry{
			{"v / V", "Cycle stage view / fullscreen"},
			{"t / T", "Karaoke lyrics / fetch LRCLIB"},
			{"a", "Features (Direct Tools + AI)"},
			{"[ / ]", "Switch AI agent (in Features)"},
			{"Ctrl+R", "Apply proposal (in Agent Chat)"},
			{"Ctrl+X", "Cancel active AI / download job"},
			{", / ?", "Settings / Help"},
		},
	},
}

func fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = ansi.Truncate(s, n, "…")
	w := ansi.StringWidth(s)
	if w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

func fitCenter(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = ansi.Truncate(s, n, "…")
	w := ansi.StringWidth(s)
	if w >= n {
		return s
	}
	left := (n - w) / 2
	right := n - w - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}

func clock(x float64) string {
	if x < 0 {
		x = 0
	}
	tot := int(x)
	if tot >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", tot/3600, (tot%3600)/60, tot%60)
	}
	return fmt.Sprintf("%d:%02d", tot/60, tot%60)
}

func label(t Track) string {
	if t.Artist == "" {
		return t.Title
	}
	return t.Artist + " — " + t.Title
}

func offset(at, total, h int) int {
	if total <= h {
		return 0
	}
	return max(0, min(at-h/2, total-h))
}

func (m *model) spin() string {
	return spinnerFrames[m.frame%len(spinnerFrames)]
}

func (m *model) microEQ(th Theme) string {
	if m.paused {
		return th.Muted.fg() + "⏸  "
	}
	var b strings.Builder
	b.WriteString(th.Accent.fg())
	for k := 0; k < 3; k++ {
		band := m.levels[(k*5+2)%len(m.levels)]
		v := max(band, 0.18+0.25*(0.5+0.5*math.Sin(float64(m.frame)*0.32+float64(k)*1.9)))
		idx := min(len(eqGlyphs)-1, max(0, int(v*float64(len(eqGlyphs)))))
		b.WriteRune(eqGlyphs[idx])
	}
	return b.String()
}

func fitHints(maxW int, items ...string) string {
	var out string
	for _, it := range items {
		cand := it
		if out != "" {
			cand = out + "  " + it
		}
		if ansi.StringWidth(cand) <= maxW {
			out = cand
		} else if out == "" {
			return ansi.Truncate(it, maxW, "…")
		} else {
			break
		}
	}
	return out
}

func (m *model) settingsValue(key string) string {
	switch key {
	case "theme":
		return m.Theme
	case "transparency":
		return transparencyNames[m.Transparency]
	case "contrast":
		return surfaceTintNames[m.SurfaceTint]
	case "frame":
		return frameStyleNames[m.FrameStyle]
	case "bar":
		return barStyleNames[m.BarStyle]
	case "cover":
		return coverModeNames[m.CoverMode]
	case "stage":
		return stageNames[m.Stage]
	case "repeat":
		return []string{"Off", "Track", "Collection"}[m.Repeat%3]
	case "folder":
		return m.Root
	case "rescan":
		return "Refresh library"
	case "autoIdentify":
		if m.AutoIdentify {
			return "On"
		}
		return "Off"
	case "agent":
		if agentInstalled(m.Agent) {
			return "● " + m.Agent
		}
		return "○ " + m.Agent
	}
	return ""
}

func (m *model) options() []string {
	switch m.mode {
	case "paths":
		if m.menu < 0 || m.menu >= len(m.plan) {
			return nil
		}
		p := m.plan[m.menu]
		from := p.From
		if from == "" {
			from = "New download (yt-dlp + LRCLIB)"
		}
		var lines []string
		for _, s := range []string{"FROM", clean(from), "TO", clean(p.To)} {
			for s != "" {
				line := ansi.Truncate(s, max(8, m.w-10), "")
				if len(line) < len(s) {
					if split := strings.LastIndex(line, " "); split > len(line)/2 {
						line = line[:split+1]
					}
				}
				lines = append(lines, line)
				s = s[len(line):]
			}
		}
		return lines

	case "settings":
		out := make([]string, len(settingsDefs))
		for i, d := range settingsDefs {
			out[i] = d.Label + " " + m.settingsValue(d.Key)
		}
		return out

	case "review":
		var a []string
		for _, p := range m.plan {
			mark := "[✓] "
			if p.Skip {
				mark = "[ ] "
			}
			src := p.From
			if src == "" {
				src = "Download"
			}
			a = append(a, mark+src+"  →  "+p.To)
		}
		return a

	case "lyrics":
		var a []string
		for _, l := range m.art.Lines {
			a = append(a, l.Text)
		}
		return a

	case "help":
		var a []string
		for si, sec := range helpSections {
			if si > 0 {
				a = append(a, "")
			}
			a = append(a, sec.Title)
			for _, it := range sec.Items {
				a = append(a, fmt.Sprintf("%-11s %s", it.Key, it.Desc))
			}
		}
		return a
	}
	return nil
}

// modalBox draws a framed overlay with outer border cells strictly on canvasBG so modalBG never bleeds outside the frame.
func modalBox(th Theme, transparency, frameStyle int, title, rightTitle string, content []string, w, h int) []string {
	if w < 6 || h < 3 {
		cbg := th.canvasBG(transparency)
		out := make([]string, max(0, h))
		for i := range out {
			out[i] = cbg + strings.Repeat(" ", max(0, w))
		}
		return out
	}
	cbg := th.canvasBG(transparency)
	mbg := th.modalBG(transparency)
	bc := th.Border.fg()
	tl, tr, bl, br, hCh, vCh, minimal := frameGlyphs(frameStyle)

	if minimal {
		innerW := w - 2
		tText := clean(title)
		rText := clean(rightTitle)
		if rText != "" && innerW < ansi.StringWidth(rText)+10 {
			rText = ""
		}
		maxT := max(0, innerW-ansi.StringWidth(rText)-2)
		if tText != "" && ansi.StringWidth(tText) > maxT {
			tText = ansi.Truncate(tText, maxT, "…")
		}
		topLeft := ""
		if tText != "" {
			topLeft = boldOn + th.Accent.fg() + tText + boldOff + " "
		}
		topRight := ""
		if rText != "" {
			topRight = " " + th.Muted.fg() + rText
		}
		fill := max(0, innerW-ansi.StringWidth(topLeft)-ansi.StringWidth(topRight))
		out := make([]string, h)
		out[0] = mbg + " " + topLeft + th.Border.fg() + strings.Repeat(hCh, fill) + topRight + mbg + " "
		bodyH := h - 2
		for y := 0; y < bodyH; y++ {
			line := ""
			if y < len(content) {
				line = content[y]
			}
			padded := padWithBG(line, max(0, w-4), mbg+th.Text.fg())
			out[y+1] = mbg + "  " + padded + mbg + "  "
		}
		out[h-1] = mbg + " " + th.Border.fg() + strings.Repeat(hCh, innerW) + mbg + " "
		return out
	}

	innerW := w - 2
	tText := clean(title)
	rText := clean(rightTitle)
	if rText != "" && innerW < ansi.StringWidth(rText)+12 {
		rText = ""
	}
	rWidth := 0
	if rText != "" {
		rWidth = ansi.StringWidth(rText) + 2 // " " + text + " "
	}
	maxTitle := max(0, innerW-1-rWidth-2) // leading hCh + " " + title + " "
	if tText != "" && ansi.StringWidth(tText) > maxTitle {
		if maxTitle <= 1 {
			tText = ""
		} else {
			tText = ansi.Truncate(tText, maxTitle, "…")
		}
	}

	topTitle := ""
	if tText != "" {
		topTitle = " " + boldOn + th.Accent.fg() + tText + boldOff + cbg + bc + " "
	}
	topRight := ""
	if rText != "" {
		topRight = " " + th.Muted.fg() + rText + cbg + bc + " "
	}
	used := ansi.StringWidth(topTitle) + ansi.StringWidth(topRight)
	fill := max(0, innerW-1-used)
	top := cbg + bc + tl + hCh + topTitle + strings.Repeat(hCh, fill) + topRight + tr
	bot := cbg + bc + bl + strings.Repeat(hCh, innerW) + br

	out := make([]string, h)
	out[0] = top
	bodyH := h - 2
	for y := 0; y < bodyH; y++ {
		line := ""
		if y < len(content) {
			line = content[y]
		}
		padded := padWithBG(line, innerW-2, mbg+th.Text.fg())
		out[y+1] = cbg + bc + vCh + mbg + " " + padded + mbg + " " + cbg + bc + vCh
	}
	out[h-1] = bot
	return out
}

func padWithBG(s string, n int, tailStyle string) string {
	if n <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > n {
		s = ansi.Truncate(s, n, "…")
		w = ansi.StringWidth(s)
	}
	if w < n {
		return s + tailStyle + strings.Repeat(" ", n-w)
	}
	return s
}

func trackWord(n int) string {
	if n == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", n)
}

// renderCoverArt renders Kitty Graphics Protocol image placeholders when active, or crisp Unicode half-blocks (▀).
func (m *model) renderCoverArt(th Theme, bg string, w, h int) []string {
	if w < 4 || h < 2 {
		return make([]string, max(0, h))
	}
	boxH := h
	boxW := min(w, boxH*2)
	boxH = min(boxH, max(2, boxW/2))
	padL := max(0, (w-boxW)/2)
	padT := max(0, (h-boxH)/2)

	if supportsKittyGraphics(m.CoverMode) && len(m.art.PNG) > 0 && m.art.Path == m.subject() && m.kittyImgID > 0 {
		return kittyPlaceholderLines(m.kittyImgID, bg, w, h, boxW, boxH)
	}

	lines := make([]string, h)
	if len(m.art.RGB) == coverSize*coverSize*3 && m.art.Path == m.subject() {
		for y := 0; y < boxH; y++ {
			var b strings.Builder
			if padL > 0 {
				b.WriteString(bg)
				b.WriteString(strings.Repeat(" ", padL))
			}
			pyTop := min(coverSize-1, int(float64(y*2)/float64(boxH*2)*float64(coverSize)))
			pyBot := min(coverSize-1, int(float64(y*2+1)/float64(boxH*2)*float64(coverSize)))
			for x := 0; x < boxW; x++ {
				px := min(coverSize-1, int(float64(x)/float64(boxW)*float64(coverSize)))
				iTop := (pyTop*coverSize + px) * 3
				iBot := (pyBot*coverSize + px) * 3
				topC := RGB{m.art.RGB[iTop], m.art.RGB[iTop+1], m.art.RGB[iTop+2]}
				botC := RGB{m.art.RGB[iBot], m.art.RGB[iBot+1], m.art.RGB[iBot+2]}
				b.WriteString(topC.fg())
				b.WriteString(botC.bg())
				b.WriteRune('▀')
			}
			b.WriteString(bg)
			lines[padT+y] = b.String()
		}
		return lines
	}

	// Minimal spinning vinyl disc when no cover art exists
	cx := float64(boxW) / 2.0
	cy := float64(boxH)
	rad := min(cx, cy) * 0.90
	spinAngle := 0.0
	if m.player != nil && !m.paused {
		spinAngle = float64(m.frame) * 0.14
	}
	for y := 0; y < boxH; y++ {
		var b strings.Builder
		if padL > 0 {
			b.WriteString(bg)
			b.WriteString(strings.Repeat(" ", padL))
		}
		for x := 0; x < boxW; x++ {
			dx := float64(x) + 0.5 - cx
			dy := (float64(y)+0.5)*2.0 - cy
			dist := math.Hypot(dx, dy)
			ang := math.Atan2(dy, dx) + spinAngle
			switch {
			case dist < rad*0.14:
				b.WriteString(bg + th.Text.fg() + "●")
			case dist < rad*0.36:
				b.WriteString(bg + th.Accent.fg() + "▓")
			case dist < rad*0.95:
				ring := int(dist*1.3) % 3
				shine := math.Sin(ang*2) > 0.72
				if shine {
					b.WriteString(bg + th.Accent.fg() + "·")
				} else if ring == 0 {
					b.WriteString(bg + th.Muted.fg() + "░")
				} else {
					b.WriteString(bg + th.Faint.fg() + "·")
				}
			default:
				b.WriteString(bg + " ")
			}
		}
		lines[padT+y] = b.String()
	}
	return lines
}

// renderVisualizer renders audio-reactive Braille Wave or 32-band Spectrum with peak-hold caps.
func (m *model) renderVisualizer(th Theme, bg string, w, h int, spectrum bool) []string {
	if m.Stage >= 5 {
		return m.visualRows(w, h)
	}
	lines := make([]string, max(0, h))
	if w < 4 || h < 2 {
		return lines
	}
	power := 0.0
	for _, v := range m.levels {
		power += v
	}
	power = min(1, power*0.48)
	if m.player != nil && !m.paused && power < 0.08 {
		power = 0.14 + 0.08*math.Sin(float64(m.frame)*0.22)
	}
	phase := m.Position*2.4 + float64(m.frame)*0.06
	if m.paused || m.player == nil {
		phase = m.Position * 2.4
	}

	if spectrum {
		bars := min(len(m.levels), max(8, w/2))
		faint, peak := th.Faint.fg(), th.Accent2.fg()
		for y := 0; y < h; y++ {
			var b strings.Builder
			b.Grow(w*3 + len(bg))
			b.WriteString(bg)
			fill := blendRGB(th.Accent, th.Accent2, float64(h-y)/float64(h)).fg()
			lastColor := ""
			rowThresh := 1.0 - float64(y+1)/float64(h)
			rowTop := 1.0 - float64(y)/float64(h)
			for x := 0; x < w; x++ {
				bi := min(bars-1, x*bars/w)
				lvl := min(0.84, m.levels[bi]*0.82)
				pk := min(0.92, m.peaks[bi]*0.88)
				if m.player != nil && !m.paused && lvl < 0.05 {
					lvl = 0.08 + 0.12*math.Abs(math.Sin(float64(bi)*0.45+phase))
				}
				if pk <= lvl+0.02 {
					pk = min(0.94, lvl+0.06)
				}
				isGap := w >= 24 && (x%2 == 1)
				if isGap {
					b.WriteByte(' ')
					continue
				}
				color, glyph := faint, '·'
				if pk >= rowThresh && pk < rowTop && pk > 0.08 && lvl < rowTop {
					color, glyph = peak, '▀'
				} else if lvl >= rowTop {
					color, glyph = fill, '█'
				} else if lvl > rowThresh {
					frac := (lvl - rowThresh) / (rowTop - rowThresh)
					idx := min(len(eqGlyphs)-1, max(0, int(frac*float64(len(eqGlyphs)))))
					color, glyph = fill, eqGlyphs[idx]
				}
				if color != lastColor {
					b.WriteString(color)
					lastColor = color
				}
				b.WriteRune(glyph)
			}
			lines[y] = b.String()
		}
		return lines
	}

	for y := 0; y < h; y++ {
		var line strings.Builder
		c := blendRGB(th.Accent, th.Accent2, float64(y)/float64(max(1, h-1)))
		line.WriteString(bg + c.fg())
		for x := 0; x < w; x++ {
			var cell rune
			for dx := 0; dx < 2; dx++ {
				for dy := 0; dy < 4; dy++ {
					u := (float64(x*2+dx) + 0.5) / float64(w*2)
					v := (float64(y*4+dy) + 0.5) / float64(h*4)
					on := false
					for k := 0; k < 6; k++ {
						z := float64(k) / 5.0
						wave := 0.50 + (z-0.5)*0.36 +
							math.Sin(u*6.28+phase+z*2.2)*(0.08+power*0.14) +
							math.Sin(u*12.5-phase*0.8-z*3.1)*(0.04+power*0.09)
						if math.Abs(v-wave) < 0.14/float64(h) && (dx == 0 || k == 2 || k == 3) {
							on = true
							break
						}
					}
					if on {
						cell |= 1 << [2][4]int{{0, 1, 2, 6}, {3, 4, 5, 7}}[dx][dy]
					}
				}
			}
			if cell == 0 {
				line.WriteByte(' ')
			} else {
				line.WriteRune(0x2800 + cell)
			}
		}
		lines[y] = line.String()
	}
	return lines
}

// renderKaraokeLyrics renders kew-style auto-centered karaoke lyrics.
func (m *model) renderKaraokeLyrics(th Theme, bg string, w, h int) []string {
	lines := make([]string, max(0, h))
	if h <= 0 {
		return lines
	}
	if m.art.Path != m.subject() || len(m.art.Lines) == 0 {
		mid := max(0, h/2-1)
		if mid < h {
			lines[mid] = bg + th.Muted.fg() + fitCenter("No lyrics found", w)
		}
		if mid+2 < h {
			hint := "Open Features (a) to fetch lyrics"
			if m.mode == "lyrics" {
				hint = "Press T to fetch from LRCLIB"
			}
			lines[mid+2] = bg + th.Accent.fg() + fitCenter(hint, w)
		}
		return lines
	}

	active := -1
	for i, l := range m.art.Lines {
		if l.At >= 0 && l.At <= m.Position+0.15 {
			active = i
		}
	}

	n := len(m.art.Lines)
	baseIdx := 0
	if m.mode == "lyrics" && m.scroll > 0 {
		baseIdx = m.scroll
	} else if active >= 0 {
		baseIdx = active - h/2
	} else if n < h {
		baseIdx = -(h - n) / 2
	}

	innerLyricW := max(4, w-2)
	for y := 0; y < h; y++ {
		i := baseIdx + y
		if i < 0 || i >= n {
			continue
		}
		txt := clean(m.art.Lines[i].Text)
		switch {
		case i == active:
			lines[y] = bg + " " + boldOn + th.Accent.fg() + fitCenter("♪ "+txt, innerLyricW) + boldOff + " "
		case active >= 0 && i == active+1:
			lines[y] = bg + " " + th.Text.fg() + fitCenter(txt, innerLyricW) + " "
		default:
			lines[y] = bg + " " + th.Muted.fg() + fitCenter(txt, innerLyricW) + " "
		}
	}
	return lines
}

// splitColumns composes a clean borderless two-column workspace separated by a thin hairline.
func splitColumns(th Theme, transparency, frameStyle int, left, right []string, leftW, rightW, h int) []string {
	pbg := th.panelBG(transparency)
	cbg := th.canvasBG(transparency)
	_, _, _, _, _, vCh, _ := frameGlyphs(frameStyle)
	out := make([]string, h)
	sep := cbg + " " + th.Border.fg() + vCh + cbg + " "
	tail := pbg + th.Text.fg()
	emptyLeft := pbg + strings.Repeat(" ", leftW)
	for y := 0; y < h; y++ {
		lPad := emptyLeft
		if y < len(left) && left[y] != "" {
			lPad = pbg + " " + padWithBG(left[y], leftW-2, tail) + pbg + " "
		}
		if rightW <= 0 {
			out[y] = lPad
			continue
		}
		r := ""
		if y < len(right) {
			r = right[y]
		}
		out[y] = lPad + sep + pbg + " " + padWithBG(r, rightW-2, tail) + pbg + " "
	}
	return out
}

func joinColumns(bg string, th Theme, left, right []string, leftW, rightW, h int) []string {
	out := make([]string, h)
	sep := bg + " " + th.Border.fg() + "│" + bg + " "
	for y := 0; y < h; y++ {
		l := ""
		if y < len(left) {
			l = left[y]
		}
		r := ""
		if y < len(right) {
			r = right[y]
		}
		out[y] = bg + padWithBG(l, leftW, bg+th.Text.fg()) + sep + bg + padWithBG(r, rightW, bg+th.Text.fg())
	}
	return out
}

func (m *model) pickerView(th Theme, w, h int) []string {
	pbg := th.panelBG(m.Transparency)
	if len(m.sources) == 0 {
		body := make([]string, h)
		mid := max(0, h/2-2)
		if m.loading {
			if mid < h {
				body[mid] = pbg + th.Accent.fg() + fitCenter(m.spin()+" Scanning library…", w-2)
			}
		} else {
			if mid < h {
				body[mid] = pbg + th.Text.fg() + boldOn + fitCenter("No music found", w-2) + boldOff
			}
			if mid+2 < h {
				body[mid+2] = pbg + th.Muted.fg() + fitCenter(m.Root, w-2)
			}
			if mid+4 < h {
				body[mid+4] = pbg + th.Accent.fg() + fitCenter(", settings to change folder  ·  a to download music", w-2)
			}
		}
		return splitColumns(th, m.Transparency, m.FrameStyle, body, nil, w, 0, h)
	}

	split := w >= 76
	leftW := w
	rightW := 0
	if split {
		leftW = int(float64(w) * 0.56)
		rightW = w - leftW - 3
	}

	innerLW := leftW - 2
	leftContent := make([]string, 0, h)
	listH := h
	if m.query != "" {
		leftContent = append(leftContent, pbg+th.Muted.fg()+" / "+th.Text.fg()+m.query)
		listH = max(1, h-1)
	}

	start := offset(m.pickerRow, len(m.pickerRows), listH)
	for y := 0; y < listH; y++ {
		pos := start + y
		if pos >= len(m.pickerRows) {
			break
		}
		s := m.sources[m.pickerRows[pos]]
		checked := m.pickerSel[s.ID]
		focused := pos == m.pickerRow
		box := "○ "
		if checked {
			box = "◉ "
		}
		icon := "▸ "
		switch s.Kind {
		case "favorites":
			icon = "♥ "
		case "m3u", "playlist":
			icon = "♪ "
		}
		meta := fmt.Sprintf("%2d · %s", len(s.Tracks), clock(s.Duration))
		dispName := s.Name
		if s.Kind == "m3u" {
			dispName = s.Name + " [m3u]"
		}
		nameW := max(8, innerLW-len(meta)-7)
		if focused {
			row := th.SelectBg.bg() + th.SelectFg.fg() + boldOn +
				" " + box + icon + fit(dispName, nameW) + " " + meta + " " + boldOff + pbg
			leftContent = append(leftContent, fit(row, innerLW))
		} else {
			boxCol := th.Faint.fg()
			iconCol := th.Muted.fg()
			nameCol := th.Text.fg()
			if checked {
				boxCol = th.Accent.fg()
				nameCol = th.Accent.fg()
			}
			if s.Kind == "favorites" || s.Kind == "m3u" || s.Kind == "playlist" {
				iconCol = th.Accent2.fg()
			}
			row := pbg + " " + boxCol + box + iconCol + icon + nameCol + fit(dispName, nameW) + " " + th.Muted.fg() + meta
			leftContent = append(leftContent, row)
		}
	}

	if !split {
		return splitColumns(th, m.Transparency, m.FrameStyle, leftContent, nil, leftW, 0, h)
	}

	innerRW := rightW - 2
	var rightContent []string
	if m.pickerRow >= 0 && m.pickerRow < len(m.pickerRows) {
		cur := m.sources[m.pickerRows[m.pickerRow]]
		rightContent = append(rightContent, pbg+th.Text.fg()+boldOn+fit(cur.Name, innerRW)+boldOff)
		rightContent = append(rightContent, pbg+th.Muted.fg()+fit(fmt.Sprintf("%s · %s", trackWord(len(cur.Tracks)), clock(cur.Duration)), innerRW))
		rightContent = append(rightContent, "")
		maxPreview := max(1, h-5)
		for i, tp := range cur.Tracks {
			if i >= maxPreview {
				rem := len(cur.Tracks) - maxPreview
				rightContent = append(rightContent, pbg+th.Muted.fg()+fmt.Sprintf("   … +%d more", rem))
				break
			}
			t := m.tracks[tp]
			dur := clock(t.Seconds)
			rightContent = append(rightContent, pbg+th.Muted.fg()+fmt.Sprintf("%02d ", i+1)+th.Text.fg()+fit(label(t), max(6, innerRW-len(dur)-4))+" "+th.Muted.fg()+dur)
		}
	}

	selTracks, selCount, selDur := m.selectedTracksPreview()
	if selCount > 0 {
		for len(rightContent) < h-1 {
			rightContent = append(rightContent, "")
		}
		summary := fmt.Sprintf("%d selected · %s · %s", selCount, trackWord(len(selTracks)), clock(selDur))
		rightContent = append(rightContent[:h-1], pbg+th.Accent.fg()+boldOn+fit(summary, innerRW)+boldOff)
	}

	return splitColumns(th, m.Transparency, m.FrameStyle, leftContent, rightContent, leftW, rightW, h)
}

func (m *model) playerView(th Theme, w, h int) []string {
	pbg := th.panelBG(m.Transparency)
	showStage := w >= 82
	leftW := w
	rightW := 0
	if showStage {
		leftW = int(float64(w) * 0.60)
		rightW = w - leftW - 3
	}

	tracks := m.visibleTracks()
	innerLW := leftW - 2
	leftContent := make([]string, 0, h)

	listH := h
	if m.query != "" {
		leftContent = append(leftContent, pbg+th.Muted.fg()+" / "+th.Text.fg()+m.query+th.Muted.fg()+fmt.Sprintf("  (%d)", len(tracks)))
		listH = max(1, h-1)
	} else if m.shuffleAnim.active {
		leftContent = append(leftContent, pbg+th.Accent.fg()+" "+m.spin()+" Shuffling…")
		listH = max(1, h-1)
	} else if m.Shuffled {
		leftContent = append(leftContent, pbg+th.Accent2.fg()+" ⇄ shuffled"+th.Muted.fg()+fmt.Sprintf(" · %s", trackWord(len(tracks))))
		listH = max(1, h-1)
	}

	if len(tracks) == 0 {
		leftContent = append(leftContent, "")
		if m.query != "" {
			leftContent = append(leftContent, pbg+th.Muted.fg()+fitCenter("No matches · Esc to clear", innerLW))
		} else {
			leftContent = append(leftContent, pbg+th.Muted.fg()+fitCenter("No tracks loaded · press o", innerLW))
		}
	} else {
		favCount := 0
		for _, p := range tracks {
			if m.isFavorite(p) {
				favCount++
			} else {
				break
			}
		}
		type trackDispRow struct {
			isDivider bool
			trackIdx  int
		}
		dispRows := make([]trackDispRow, 0, len(tracks)+1)
		cursorDisp := 0
		for i := range tracks {
			if i == m.row {
				cursorDisp = len(dispRows)
			}
			dispRows = append(dispRows, trackDispRow{trackIdx: i})
			if favCount > 0 && favCount < len(tracks) && i == favCount-1 {
				dispRows = append(dispRows, trackDispRow{isDivider: true})
			}
		}

		start := offset(cursorDisp, len(dispRows), listH)
		for y := 0; y < listH; y++ {
			di := start + y
			if di >= len(dispRows) {
				break
			}
			dr := dispRows[di]
			if dr.isDivider {
				lbl := " ▲ ♥ Favorites "
				dashL := 2
				dashR := max(0, innerLW-dashL-ansi.StringWidth(lbl)-1)
				div := pbg + " " + th.Border.fg() + strings.Repeat("─", dashL) + th.Accent2.fg() + lbl + th.Border.fg() + strings.Repeat("─", dashR)
				leftContent = append(leftContent, fit(div, innerLW))
				continue
			}
			j := dr.trackIdx
			p := tracks[j]
			song := m.tracks[p]
			isPlaying := p == m.Current
			isSelected := j == m.row && !m.shuffleAnim.active
			isSwapped := m.shuffleAnim.active && m.shuffleAnim.swapped[j]

			idxText := fmt.Sprintf("%02d ", j+1)
			if isSwapped {
				idxText = fmt.Sprintf("⇄%02d", j+1)
			} else if isPlaying && m.player != nil {
				idxText = ""
			}

			flag := " "
			if m.isFavorite(p) {
				flag = "♥"
			}

			dur := clock(song.Seconds)
			nameW := max(8, innerLW-len(dur)-9)
			name := label(song)

			switch {
			case isSwapped:
				row := th.surfaceBG(m.Transparency) + th.Accent2.fg() + boldOn +
					" " + idxText + " " + flag + " " + fit(name, nameW) + " " + dur + " " + boldOff + pbg
				leftContent = append(leftContent, fit(row, innerLW))
			case isSelected:
				lead := idxText
				if isPlaying && m.player != nil {
					if m.paused {
						lead = "⏸  "
					} else {
						lead = "▶  "
					}
				}
				row := th.SelectBg.bg() + th.SelectFg.fg() + boldOn +
					" " + lead + " " + flag + " " + fit(name, nameW) + " " + dur + " " + boldOff + pbg
				leftContent = append(leftContent, fit(row, innerLW))
			case isPlaying:
				lead := th.Accent.fg() + "▶  "
				if m.player != nil {
					lead = m.microEQ(th)
				}
				row := pbg + " " + lead + " " + th.Accent.fg() + flag + " " + boldOn + th.Accent.fg() + fit(name, nameW) + boldOff + " " + th.Accent.fg() + dur
				leftContent = append(leftContent, row)
			default:
				flagCol := th.Muted.fg()
				if flag == "♥" {
					flagCol = th.Accent2.fg()
				}
				row := pbg + " " + th.Muted.fg() + idxText + " " + flagCol + flag + " " + th.Text.fg() + fit(name, nameW) + " " + th.Muted.fg() + dur
				leftContent = append(leftContent, row)
			}
		}
	}

	if !showStage {
		return splitColumns(th, m.Transparency, m.FrameStyle, leftContent, nil, leftW, 0, h)
	}

	innerRW := rightW - 2
	subj := m.tracks[m.subject()]
	var stageContent []string

	switch m.Stage {
	case 0: // Cover Art
		artH := max(4, h-4)
		stageContent = append(stageContent, m.renderCoverArt(th, pbg, innerRW, artH)...)
		stageContent = append(stageContent, "")
		stageContent = append(stageContent, pbg+boldOn+th.Text.fg()+fitCenter(subj.Title, innerRW)+boldOff)
		stageContent = append(stageContent, pbg+th.Accent.fg()+fitCenter(subj.Artist, innerRW))
		if subj.Album != "" {
			stageContent = append(stageContent, pbg+th.Muted.fg()+fitCenter(subj.Album, innerRW))
		}

	case 1: // Inline Karaoke Lyrics
		stageContent = append(stageContent, m.renderKaraokeLyrics(th, pbg, innerRW, h)...)

	case 2, 3, 5, 6, 7:
		visH := max(4, h-3)
		stageContent = append(stageContent, m.renderVisualizer(th, pbg, innerRW, visH, m.Stage == 3)...)
		stageContent = append(stageContent, "")
		stageContent = append(stageContent, pbg+boldOn+th.Text.fg()+fitCenter(subj.Title, innerRW)+boldOff)
		stageContent = append(stageContent, pbg+th.Accent.fg()+fitCenter(subj.Artist, innerRW))

	case 4: // Minimal
		mid := max(1, h/2-2)
		for i := 0; i < mid; i++ {
			stageContent = append(stageContent, "")
		}
		stageContent = append(stageContent, pbg+th.Text.fg()+boldOn+fitCenter(subj.Title, innerRW)+boldOff)
		stageContent = append(stageContent, pbg+th.Accent.fg()+fitCenter(subj.Artist, innerRW))
		if subj.Album != "" {
			stageContent = append(stageContent, pbg+th.Muted.fg()+fitCenter(subj.Album, innerRW))
		}
	}

	return splitColumns(th, m.Transparency, m.FrameStyle, leftContent, stageContent, leftW, rightW, h)
}

func (m *model) settingsView(th Theme, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	bodyH := max(1, h-2)

	split := innerW >= 74
	leftW := innerW
	rightW := 0
	if split {
		leftW = int(float64(innerW) * 0.56)
		rightW = innerW - leftW - 3
	}

	// Build flat display rows with group headers, tracking which line corresponds to m.menu.
	type sRow struct {
		isHeader bool
		text     string
		idx      int
	}
	var allRows []sRow
	focusLine := 0
	lastGroup := ""
	for i, def := range settingsDefs {
		if def.Group != lastGroup {
			if len(allRows) > 0 {
				allRows = append(allRows, sRow{isHeader: true, text: ""})
			}
			allRows = append(allRows, sRow{isHeader: true, text: def.Group})
			lastGroup = def.Group
		}
		if i == m.menu {
			focusLine = len(allRows)
		}
		allRows = append(allRows, sRow{idx: i, text: def.Label})
	}

	start := offset(focusLine, len(allRows), bodyH)
	// Keep the section header directly above the focused item visible when possible.
	if start > 0 && focusLine == start && allRows[start-1].isHeader && allRows[start-1].text != "" {
		start--
	}

	var leftLines []string
	for y := 0; y < bodyH; y++ {
		rIdx := start + y
		if rIdx >= len(allRows) {
			break
		}
		r := allRows[rIdx]
		if r.isHeader {
			if r.text == "" {
				leftLines = append(leftLines, mbg)
			} else {
				leftLines = append(leftLines, mbg+boldOn+th.Muted.fg()+" "+r.text+boldOff)
			}
			continue
		}
		def := settingsDefs[r.idx]
		val := m.settingsValue(def.Key)
		focused := r.idx == m.menu
		labelW := min(20, max(12, leftW/2-2))
		valW := max(6, leftW-labelW-6)
		barW := max(6, leftW-1)
		if def.Act {
			vStr := ansi.Truncate(val, max(2, valW-1), "…") + " →"
			if focused {
				leftLines = append(leftLines, th.SelectBg.bg()+th.SelectFg.fg()+boldOn+fit(fmt.Sprintf(" › %-*s %s", labelW, def.Label, vStr), barW)+boldOff+mbg)
			} else {
				leftLines = append(leftLines, mbg+"   "+th.Text.fg()+fit(def.Label, labelW)+" "+th.Muted.fg()+fit(vStr, valW+1))
			}
		} else {
			vStr := "◀ " + ansi.Truncate(val, max(2, valW-3), "…") + " ▶"
			if focused {
				leftLines = append(leftLines, th.SelectBg.bg()+th.SelectFg.fg()+boldOn+fit(fmt.Sprintf(" › %-*s %s", labelW, def.Label, vStr), barW)+boldOff+mbg)
			} else {
				valCol := th.Accent.fg()
				if def.Key == "agent" {
					if agentInstalled(m.Agent) {
						valCol = th.Good.fg()
					} else {
						valCol = th.Warn.fg()
					}
				}
				leftLines = append(leftLines, mbg+"   "+th.Text.fg()+fit(def.Label, labelW)+" "+valCol+fit(vStr, valW+1))
			}
		}
	}

	if !split {
		return modalBox(th, m.Transparency, m.FrameStyle, "Settings", fmt.Sprintf("%d/%d", m.menu+1, len(settingsDefs)), leftLines, w, h)
	}

	// Right column: Live Theme Preview, Swatches & Focused Setting Details
	var right []string
	kind := "DARK"
	if th.Light {
		kind = "LIGHT"
	}
	right = append(right, mbg+boldOn+th.Text.fg()+fit(th.Name, max(6, rightW-7))+boldOff+" "+th.Muted.fg()+kind)
	right = append(right, mbg+th.Border.fg()+strings.Repeat("─", rightW))

	swatches := []struct {
		name string
		c    RGB
	}{
		{"Ac", th.Accent},
		{"A2", th.Accent2},
		{"Tx", th.Text},
		{"Mt", th.Muted},
		{"Ok", th.Good},
		{"Wn", th.Warn},
		{"Er", th.Err},
		{"Bd", th.Border},
		{"Sf", th.Surface},
	}
	var swLine, swLbl strings.Builder
	swLine.WriteString(mbg)
	swLbl.WriteString(mbg + th.Muted.fg())
	for i, s := range swatches {
		if (i+1)*3 > rightW {
			break
		}
		swLine.WriteString(s.c.fg() + "██ ")
		swLbl.WriteString(s.name + " ")
	}
	right = append(right, swLine.String())
	right = append(right, swLbl.String())
	right = append(right, "")

	// Mini live preview using active FrameStyle & BarStyle
	tl, tr, bl, br, hCh, vCh, minimal := frameGlyphs(m.FrameStyle)
	pCh, nCh, rCh, _ := barGlyphs(m.BarStyle)
	prevW := min(rightW, max(16, rightW))
	if minimal {
		right = append(right, mbg+boldOn+th.Accent.fg()+"Preview "+boldOff+th.Border.fg()+strings.Repeat(hCh, max(0, prevW-8)))
		right = append(right, mbg+"  "+th.Accent.fg()+"▶ "+th.Text.fg()+fit("Glass Harbor", max(4, prevW-10))+" "+th.Muted.fg()+"3:24")
		pbW := max(6, prevW-14)
		pl := pbW * 3 / 5
		bar := th.Accent.fg() + strings.Repeat(pCh, pl) + boldOn + nCh + boldOff + th.Faint.fg() + strings.Repeat(rCh, max(0, pbW-pl-1))
		right = append(right, mbg+"  "+th.Text.fg()+"1:58 "+bar+" "+th.Muted.fg()+"3:24")
		right = append(right, mbg+th.Border.fg()+strings.Repeat(hCh, prevW))
	} else {
		pInner := max(4, prevW-2)
		tag := " Preview "
		topFill := max(0, pInner-1-ansi.StringWidth(tag))
		right = append(right, mbg+th.Border.fg()+tl+hCh+th.Accent.fg()+tag+th.Border.fg()+strings.Repeat(hCh, topFill)+tr)
		sample := th.Accent.fg() + "▶ " + th.Text.fg() + fit("Glass Harbor", max(4, pInner-9)) + " " + th.Muted.fg() + "3:24"
		right = append(right, mbg+th.Border.fg()+vCh+mbg+" "+padWithBG(sample, pInner-2, mbg)+" "+th.Border.fg()+vCh)
		pbW := max(6, pInner-12)
		pl := pbW * 3 / 5
		bar := th.Accent.fg() + strings.Repeat(pCh, pl) + boldOn + nCh + boldOff + th.Faint.fg() + strings.Repeat(rCh, max(0, pbW-pl-1))
		bLine := th.Text.fg() + "1:58 " + bar + " " + th.Muted.fg() + "3:24"
		right = append(right, mbg+th.Border.fg()+vCh+mbg+" "+padWithBG(bLine, pInner-2, mbg)+" "+th.Border.fg()+vCh)
		right = append(right, mbg+th.Border.fg()+bl+strings.Repeat(hCh, pInner)+br)
	}
	right = append(right, "")

	cur := settingsDefs[m.menu]
	right = append(right, mbg+boldOn+th.Accent.fg()+cur.Label+boldOff)
	for _, wl := range wrapText(cur.Desc, rightW) {
		right = append(right, mbg+th.Text.fg()+wl)
	}
	if note := m.settingNote(cur.Key); note != "" {
		right = append(right, "")
		right = append(right, mbg+th.Accent2.fg()+fit(note, rightW))
	}

	content := joinColumns(mbg, th, leftLines, right, leftW, rightW, bodyH)
	return modalBox(th, m.Transparency, m.FrameStyle, "Settings", fmt.Sprintf("%s · %s", m.Theme, transparencyNames[m.Transparency]), content, w, h)
}

func (m *model) settingNote(key string) string {
	switch key {
	case "cover":
		if os.Getenv("TMUX") != "" && m.CoverMode == 0 {
			return "Auto: tmux detected → using half-blocks"
		}
		if supportsKittyGraphics(m.CoverMode) {
			return "Active: Kitty graphics protocol"
		}
		return "Active: true-color half-blocks"
	case "theme":
		return fmt.Sprintf("%d palettes + Adaptive available", len(themeNames)-1)
	case "frame":
		return fmt.Sprintf("Style %d/%d · live preview above", m.FrameStyle+1, len(frameStyleNames))
	case "bar":
		return fmt.Sprintf("Style %d/%d · live preview above", m.BarStyle+1, len(barStyleNames))
	case "folder":
		return fmt.Sprintf("%s indexed in %d folder(s)", trackWord(len(m.paths)), len(m.dirs))
	case "agent":
		if agentInstalled(m.Agent) {
			return "● CLI detected and ready"
		}
		return "○ CLI not found on PATH"
	}
	return ""
}

func wrapText(s string, width int) []string {
	if width <= 4 {
		return []string{s}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if ansi.StringWidth(cur)+1+ansi.StringWidth(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

func (m *model) featuresView(th Theme, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	bodyH := max(1, h-2)
	scopedCount := len(m.scopedTracks())
	agentBadge := th.Good.fg() + "●"
	agentState := "ready"
	if !agentInstalled(m.Agent) {
		agentBadge = th.Warn.fg() + "○"
		agentState = "not found"
	}

	var content []string
	header := mbg + th.Muted.fg() + "Agent [ ] " + th.Accent.fg() + "◀ " + agentBadge + " " + boldOn + th.Text.fg() + m.Agent + boldOff + th.Muted.fg() + " (" + agentState + ")" + th.Accent.fg() + " ▶"
	if innerW >= 64 {
		header += mbg + th.Muted.fg() + "   Scope (Tab): " + boldOn + th.Accent.fg() + aiScopes[m.scope] + boldOff + th.Muted.fg() + fmt.Sprintf(" (%s)", trackWord(scopedCount))
	}
	content = append(content, header)
	if innerW < 64 {
		content = append(content, mbg+th.Muted.fg()+"Scope (Tab): "+boldOn+th.Accent.fg()+aiScopes[m.scope]+boldOff+th.Muted.fg()+fmt.Sprintf(" (%s)", trackWord(scopedCount)))
	}
	content = append(content, mbg+th.Border.fg()+strings.Repeat("─", innerW))

	remH := max(1, bodyH-len(content))
	split := innerW >= 74
	leftW := innerW
	rightW := 0
	if split {
		leftW = int(float64(innerW) * 0.55)
		rightW = innerW - leftW - 3
	}

	type fRow struct {
		isHeader bool
		text     string
		idx      int
	}
	var allRows []fRow
	focusLine := 0
	lastGroup := ""
	for i, act := range featureActions {
		if act.Group != lastGroup {
			if len(allRows) > 0 {
				allRows = append(allRows, fRow{isHeader: true, text: ""})
			}
			allRows = append(allRows, fRow{isHeader: true, text: act.Group})
			lastGroup = act.Group
		}
		if i == m.menu {
			focusLine = len(allRows)
		}
		allRows = append(allRows, fRow{idx: i, text: act.Name})
	}

	start := offset(focusLine, len(allRows), remH)
	if start > 0 && focusLine == start && allRows[start-1].isHeader && allRows[start-1].text != "" {
		start--
	}

	var leftLines []string
	barW := max(6, leftW-1)
	for y := 0; y < remH; y++ {
		ri := start + y
		if ri >= len(allRows) {
			break
		}
		r := allRows[ri]
		if r.isHeader {
			if r.text == "" {
				leftLines = append(leftLines, mbg)
			} else {
				hdrCol := th.Accent2.fg()
				if r.text == "AI AGENTS" {
					hdrCol = th.Accent.fg()
				}
				leftLines = append(leftLines, mbg+boldOn+hdrCol+" "+r.text+boldOff)
			}
			continue
		}
		act := featureActions[r.idx]
		glyph := "✦"
		glyphCol := th.Accent.fg()
		if act.Deterministic {
			glyph = "◆"
			glyphCol = th.Accent2.fg()
		}
		if r.idx == m.menu {
			leftLines = append(leftLines, th.SelectBg.bg()+th.SelectFg.fg()+boldOn+fit(" › "+glyph+" "+act.Name, barW)+boldOff+mbg)
		} else {
			leftLines = append(leftLines, mbg+"   "+glyphCol+glyph+" "+th.Text.fg()+fit(act.Name, max(4, barW-5)))
		}
	}

	if !split {
		content = append(content, leftLines...)
		return modalBox(th, m.Transparency, m.FrameStyle, "Features", m.Agent, content, w, h)
	}

	act := featureActions[m.menu]
	badgeCol := th.Accent.fg()
	badgeGlyph := "✦ "
	if act.Deterministic {
		badgeCol = th.Accent2.fg()
		badgeGlyph = "◆ "
	}
	var right []string
	right = append(right, "")
	right = append(right, mbg+boldOn+badgeCol+badgeGlyph+act.Badge+boldOff)
	right = append(right, mbg+boldOn+th.Text.fg()+fit(act.Name, rightW)+boldOff)
	right = append(right, mbg+th.Border.fg()+strings.Repeat("─", rightW))
	for _, wl := range wrapText(act.Description, rightW) {
		right = append(right, mbg+th.Text.fg()+wl)
	}
	right = append(right, "")
	for _, wl := range wrapText("✓ "+act.Safety, rightW) {
		right = append(right, mbg+th.Good.fg()+wl)
	}
	right = append(right, "")
	right = append(right, mbg+boldOn+th.Muted.fg()+"EXAMPLES"+boldOff)
	for _, ex := range act.Examples {
		right = append(right, mbg+badgeCol+"• "+th.Text.fg()+fit(ex, max(4, rightW-2)))
	}
	if len(m.aiLogs) > 0 {
		right = append(right, "")
		right = append(right, mbg+th.Accent2.fg()+fit("● Last AI run ready — press L for log", rightW))
	}
	right = append(right, "")
	if act.Deterministic {
		right = append(right, mbg+th.Muted.fg()+fit("Enter run · Esc back", rightW))
	} else {
		right = append(right, mbg+th.Muted.fg()+fit("Enter run · [ ] agent · Tab scope · Esc back", rightW))
	}

	content = append(content, joinColumns(mbg, th, leftLines, right, leftW, rightW, remH)...)
	return modalBox(th, m.Transparency, m.FrameStyle, "Features", fmt.Sprintf("%s · %s", m.Agent, aiScopes[m.scope]), content, w, h)
}

func (m *model) aiChatView(th Theme, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	bodyH := max(1, h-2)

	agentBadge := th.Good.fg() + "●"
	if !agentInstalled(m.Agent) {
		agentBadge = th.Warn.fg() + "○"
	}
	curInfo := "No track playing"
	if p := m.subject(); p != "" {
		curInfo = label(m.tracks[p])
	}
	ctxLine := mbg + agentBadge + " " + boldOn + th.Text.fg() + m.Agent + boldOff +
		th.Faint.fg() + " │ " + th.Muted.fg() + fit(curInfo, max(8, innerW-ansi.StringWidth(m.Agent)-16))
	if innerW >= 68 {
		ctxLine = mbg + agentBadge + " " + boldOn + th.Text.fg() + m.Agent + boldOff +
			th.Faint.fg() + " │ " + th.Muted.fg() + fmt.Sprintf("%s in queue · ", trackWord(len(m.Collection))) +
			th.Text.fg() + curInfo
	}
	content := []string{
		fit(ctxLine, innerW),
		mbg + th.Border.fg() + strings.Repeat("─", innerW),
	}

	msgH := max(1, bodyH-len(content))
	if len(m.chatHistory) == 0 && !m.chatRunning {
		mid := max(0, msgH/2-3)
		for i := 0; i < mid; i++ {
			content = append(content, mbg)
		}
		content = append(content, mbg+boldOn+th.Accent.fg()+fitCenter("Ask "+m.Agent+" about your music", innerW)+boldOff)
		content = append(content, mbg+th.Muted.fg()+fitCenter("Remembers this session · proposals apply with Ctrl+R", innerW))
		content = append(content, mbg)
		for _, ex := range []string{
			`"What fits after the current track?"`,
			`"Build a 3-track late night playlist"`,
			`"Suggest similar artists to download"`,
		} {
			content = append(content, mbg+th.Accent2.fg()+fitCenter(ex, innerW))
		}
		return modalBox(th, m.Transparency, m.FrameStyle, "Agent Chat", m.Agent, content, w, h)
	}

	var transcript []string
	textW := max(8, innerW-4)
	for _, msg := range m.chatHistory {
		if msg.Role == "user" {
			transcript = append(transcript, mbg+boldOn+th.Accent.fg()+"You "+boldOff+th.Faint.fg()+msg.Time)
			for _, wl := range wrapText(msg.Text, textW) {
				transcript = append(transcript, mbg+"  "+th.Text.fg()+wl)
			}
		} else {
			transcript = append(transcript, mbg+boldOn+th.Accent2.fg()+m.Agent+" "+boldOff+th.Faint.fg()+msg.Time)
			for _, para := range strings.Split(msg.Text, "\n") {
				if strings.TrimSpace(para) == "" {
					transcript = append(transcript, mbg)
					continue
				}
				for _, wl := range wrapText(para, textW) {
					transcript = append(transcript, mbg+"  "+th.Text.fg()+wl)
				}
			}
			if msg.Proposal != nil {
				transcript = append(transcript, mbg)
				sbg := th.surfaceBG(m.Transparency)
				cardW := max(10, innerW-3)
				kindLbl := "PLAYLIST PROPOSAL"
				if msg.Proposal.Kind == "download" {
					kindLbl = "DOWNLOAD PROPOSAL"
				}
				stateTxt := "Ctrl+R to apply"
				stateCol := th.Accent.fg()
				if msg.Proposal.Applied {
					stateTxt = "✓ Applied"
					stateCol = th.Good.fg()
				}
				title := msg.Proposal.Name
				if title == "" {
					title = "Proposed items"
				}
				hdr := sbg + "  " + boldOn + th.Accent2.fg() + kindLbl + boldOff + th.Muted.fg() + " · " + th.Text.fg() + title + "  " + stateCol + boldOn + stateTxt + boldOff
				transcript = append(transcript, mbg+" "+padWithBG(hdr, cardW, sbg)+mbg)
				if msg.Proposal.Summary != "" {
					transcript = append(transcript, mbg+" "+padWithBG(sbg+"  "+th.Muted.fg()+msg.Proposal.Summary, cardW, sbg)+mbg)
				}
				countLine := fmt.Sprintf("  %s (%d item(s))", kindLbl, len(msg.Proposal.Items))
				if len(msg.Proposal.Items) > 0 {
					var parts []string
					for i, it := range msg.Proposal.Items {
						if i >= 3 {
							parts = append(parts, fmt.Sprintf("+%d more", len(msg.Proposal.Items)-3))
							break
						}
						if msg.Proposal.Kind == "playlist" && it.ID >= 1 && it.ID <= len(m.Collection) {
							parts = append(parts, label(m.tracks[m.Collection[it.ID-1]]))
						} else if it.Title != "" {
							parts = append(parts, strings.TrimSpace(it.Artist+" — "+it.Title))
						}
					}
					if len(parts) > 0 {
						countLine = "  " + strings.Join(parts, " · ")
					}
				}
				transcript = append(transcript, mbg+" "+padWithBG(sbg+th.Text.fg()+countLine, cardW, sbg)+mbg)
			}
		}
		transcript = append(transcript, mbg)
	}
	if m.chatRunning {
		st := m.chatStatus
		if st == "" {
			st = "Thinking…"
		}
		transcript = append(transcript, mbg+th.Accent.fg()+m.spin()+" "+m.Agent+": "+fit(st, max(8, innerW-len(m.Agent)-6)))
	}

	maxScroll := max(0, len(transcript)-msgH)
	if m.chatScroll > maxScroll {
		m.chatScroll = maxScroll
	}
	end := len(transcript) - m.chatScroll
	start := max(0, end-msgH)
	for i := start; i < end; i++ {
		content = append(content, transcript[i])
	}

	badge := fmt.Sprintf("%d msg", len(m.chatHistory))
	if m.chatRunning {
		badge = m.spin() + " LIVE"
	}
	return modalBox(th, m.Transparency, m.FrameStyle, "Agent Chat", badge, content, w, h)
}

func (m *model) aiLiveView(th Theme, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	var content []string

	stages := []string{"Preparing", "Thinking", "Streaming", "Complete"}
	if m.aiHasDownload {
		stages = []string{"Preparing", "Thinking", "Streaming", "Downloading", "Complete"}
	}
	stageIndex := func(ph string) int {
		switch ph {
		case "Preparing":
			return 0
		case "Thinking":
			return 1
		case "Streaming", "Parsing", "Processing":
			return 2
		case "Downloading":
			if m.aiHasDownload {
				return 3
			}
			return 2
		case "Complete", "Review":
			return len(stages) - 1
		}
		return 0
	}
	activeIdx := stageIndex(m.aiPhase)
	failed := m.aiPhase == "Error"
	if failed {
		activeIdx = stageIndex(m.aiFailedAt)
	}
	sep := " › "
	var pipe strings.Builder
	pipe.WriteString(mbg)
	for i, st := range stages {
		if i > 0 {
			pipe.WriteString(th.Muted.fg() + sep)
		}
		switch {
		case i < activeIdx:
			pipe.WriteString(th.Good.fg() + "✓ " + st)
		case i == activeIdx && failed:
			pipe.WriteString(th.Err.fg() + boldOn + "✕ " + st + boldOff)
		case i == activeIdx && m.aiRunning:
			pipe.WriteString(th.Accent.fg() + boldOn + m.spin() + " " + m.aiPhase + boldOff)
		case i == activeIdx:
			pipe.WriteString(th.Good.fg() + boldOn + "✓ " + m.aiPhase + boldOff)
		default:
			pipe.WriteString(th.Muted.fg() + "○ " + st)
		}
	}
	content = append(content, pipe.String())

	elapsed := ""
	if !m.aiStartedAt.IsZero() {
		d := m.aiElapsed
		if m.aiRunning || d == 0 {
			d = time.Since(m.aiStartedAt)
		}
		elapsed = fmt.Sprintf("%.1fs", d.Seconds())
	}
	content = append(content, mbg+th.Muted.fg()+fmt.Sprintf("%s · %s · %s", m.Agent, m.aiTaskName, elapsed))

	if m.aiTotal > 0 {
		barW := min(32, max(10, innerW-24))
		filled := min(barW, m.aiStep*barW/max(1, m.aiTotal))
		bar := th.Accent.fg() + strings.Repeat("█", filled) + th.Faint.fg() + strings.Repeat("░", barW-filled)
		content = append(content, mbg+th.Text.fg()+"["+bar+th.Text.fg()+fmt.Sprintf("] %d/%d", m.aiStep, m.aiTotal))
	}
	content = append(content, mbg+th.Border.fg()+strings.Repeat("─", innerW))

	logH := max(2, h-2-len(content))
	start := max(0, min(m.aiLogScroll-logH+1, len(m.aiLogs)-logH))
	if start < 0 {
		start = 0
	}
	for i := 0; i < logH; i++ {
		idx := start + i
		if idx >= len(m.aiLogs) {
			break
		}
		line := m.aiLogs[idx]
		col := th.Text.fg()
		if strings.Contains(line, "Failed") || strings.Contains(line, "error") || strings.Contains(line, "unavailable") {
			col = th.Err.fg()
		} else if strings.Contains(line, "Thought:") || strings.Contains(line, "Summary:") || strings.Contains(line, "Matched:") {
			col = th.Accent2.fg()
		} else if idx == len(m.aiLogs)-1 && m.aiRunning {
			col = th.Accent.fg()
		}
		content = append(content, mbg+col+fit(line, innerW))
	}

	badge := m.aiPhase
	if m.aiRunning {
		badge = m.spin() + " LIVE"
	}
	return modalBox(th, m.Transparency, m.FrameStyle, "AI Activity", badge, content, w, h)
}

func (m *model) helpView(th Theme, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	bodyH := max(1, h-2)

	renderSection := func(sec helpSection, colW int) []string {
		lines := []string{mbg + boldOn + th.Accent.fg() + sec.Title + boldOff}
		keyW := min(11, max(8, colW/3))
		descW := max(4, colW-keyW-2)
		for _, it := range sec.Items {
			lines = append(lines, mbg+" "+boldOn+th.Accent2.fg()+fit(it.Key, keyW)+boldOff+" "+th.Text.fg()+fit(it.Desc, descW))
		}
		return lines
	}

	if innerW >= 78 {
		leftW := (innerW - 3) / 2
		rightW := innerW - leftW - 3
		var left, right []string
		left = append(left, "")
		left = append(left, renderSection(helpSections[0], leftW)...)
		left = append(left, "")
		left = append(left, renderSection(helpSections[1], leftW)...)
		right = append(right, "")
		right = append(right, renderSection(helpSections[2], rightW)...)
		right = append(right, "")
		right = append(right, renderSection(helpSections[3], rightW)...)
		content := joinColumns(mbg, th, left, right, leftW, rightW, bodyH)
		return modalBox(th, m.Transparency, m.FrameStyle, "Help", "Keyboard shortcuts", content, w, h)
	}

	var all []string
	for si, sec := range helpSections {
		if si > 0 {
			all = append(all, "")
		}
		all = append(all, renderSection(sec, innerW)...)
	}
	start := max(0, min(m.scroll, max(0, len(all)-bodyH)))
	var content []string
	for y := 0; y < bodyH && start+y < len(all); y++ {
		content = append(content, all[start+y])
	}
	return modalBox(th, m.Transparency, m.FrameStyle, "Help", "Keyboard shortcuts", content, w, h)
}

func (m *model) overlayListView(th Theme, title, rightBadge string, w, h int) []string {
	mbg := th.modalBG(m.Transparency)
	innerW := max(4, w-4)
	bodyH := max(1, h-2)
	opts := m.options()
	start := offset(m.menu, len(opts), bodyH)
	active := m.menu
	if m.mode == "paths" {
		start = m.scroll
		active = -1
	}

	var content []string
	for y := 0; y < bodyH; y++ {
		j := start + y
		if j >= len(opts) {
			break
		}
		txt := clean(opts[j])
		if j == active {
			content = append(content, th.SelectBg.bg()+th.SelectFg.fg()+boldOn+fit(" › "+txt, innerW)+boldOff+mbg)
		} else if m.mode == "paths" && (txt == "FROM" || txt == "TO") {
			content = append(content, mbg+th.Accent.fg()+boldOn+txt+boldOff)
		} else {
			content = append(content, mbg+th.Text.fg()+"   "+txt)
		}
	}
	return modalBox(th, m.Transparency, m.FrameStyle, title, rightBadge, content, w, h)
}

func (m *model) renderVolume(th Theme, showPips bool) string {
	if !showPips {
		return fmt.Sprintf("%s%3d%%", th.Muted.fg(), m.Volume)
	}
	filled := (m.Volume + 10) / 20
	if m.Volume == 0 {
		filled = 0
	}
	filled = max(0, min(5, filled))
	pips := th.Accent.fg() + strings.Repeat("▪", filled) + th.Faint.fg() + strings.Repeat("·", 5-filled)
	return pips + " " + fmt.Sprintf("%s%3d%%", th.Muted.fg(), m.Volume)
}

func (m *model) View() string {
	th := m.theme()
	cbg := th.canvasBG(m.Transparency)
	chbg := th.chromeBG(m.Transparency)
	_, _, _, _, hCh, _, _ := frameGlyphs(m.FrameStyle)

	if m.w < 36 || m.h < 14 {
		lines := make([]string, max(1, m.h))
		msg := []string{
			boldOn + th.Accent.fg() + "◉ vibe.music" + boldOff,
			th.Text.fg() + "Window too small",
			th.Muted.fg() + fmt.Sprintf("%d×%d (min 36×14)", m.w, m.h),
		}
		top := max(0, (m.h-len(msg))/2)
		for y := 0; y < m.h; y++ {
			txt := ""
			if y >= top && y-top < len(msg) {
				txt = fitCenter(msg[y-top], m.w)
			} else {
				txt = strings.Repeat(" ", m.w)
			}
			lines[y] = cbg + txt + reset
		}
		return strings.Join(lines, "\n")
	}
	w := m.w - 2
	inputRows := 0
	if m.textMode() || m.mode == "ai_chat" {
		inputRows = 1
	}
	bodyH := max(5, m.h-6-inputRows)

	// Bottom bar: frequent actions only (rarer actions moved to the header).
	hint := fitHints(w, "Space play", "n/N track", "←/→ seek", "+/- vol", "f fav", "s shuffle", "r repeat", "/ search", "o sources")
	switch {
	case w < 60:
		hint = fitHints(w, "Space play", "n/N track", "f fav", "s shuf", "r rep", "o src")
	case w < 82:
		hint = fitHints(w, "Space play", "n/N track", "f fav", "s shuf", "r rep", "/ find", "o src")
	case w < 104:
		hint = fitHints(w, "Space play", "n/N track", "←/→ seek", "+/- vol", "f fav", "s shuf", "r rep", "/ find", "o src")
	}

	var body []string
	switch m.mode {
	case "picker":
		body = m.pickerView(th, w, bodyH)
		if len(m.sources) == 0 {
			hint = fitHints(w, "a download", ", settings", "? help", "q quit")
		} else {
			hint = fitHints(w, "Space toggle", "Enter play", "A all", "n new list", "/ filter", "o player")
			switch {
			case w < 56:
				hint = fitHints(w, "Space toggle", "Enter play", "o player")
			case w < 80:
				hint = fitHints(w, "Space toggle", "Enter play", "A all", "/ filter")
			}
		}
	case "", "search":
		if m.mode == "search" && m.prevMode == "picker" {
			body = m.pickerView(th, w, bodyH)
		} else {
			body = m.playerView(th, w, bodyH)
		}
		if m.mode == "search" {
			hint = "Type to filter  Enter apply  Ctrl+U clear  Esc cancel"
			if w < 56 {
				hint = "Type filter  Enter ok  Esc cancel"
			}
		}
	case "full":
		mbg := th.modalBG(m.Transparency)
		var inner []string
		switch m.Stage {
		case 0:
			inner = m.renderCoverArt(th, mbg, w-4, bodyH-2)
		case 1:
			inner = m.renderKaraokeLyrics(th, mbg, w-4, bodyH-2)
		case 2, 3, 5, 6, 7:
			inner = m.renderVisualizer(th, mbg, w-4, bodyH-2, m.Stage == 3)
		default:
			t := m.tracks[m.subject()]
			inner = make([]string, bodyH-2)
			mid := max(0, (bodyH-2)/2-1)
			if mid < len(inner) {
				inner[mid] = mbg + th.Text.fg() + boldOn + fitCenter(label(t), w-4) + boldOff
			}
		}
		body = modalBox(th, m.Transparency, m.FrameStyle, stageNames[m.Stage], "", inner, w, bodyH)
		hint = "Space play  n/N track  v view  t lyrics  Esc back"
	case "lyrics":
		mbg := th.modalBG(m.Transparency)
		inner := m.renderKaraokeLyrics(th, mbg, w-4, bodyH-2)
		body = modalBox(th, m.Transparency, m.FrameStyle, m.tracks[m.subject()].Title, m.art.LyricSource, inner, w, bodyH)
		hint = "↑ ↓ scroll  T fetch lyrics  Space play  n/N track  Esc back"
		if w < 62 {
			hint = "↑ ↓ scroll  T fetch  Space play  Esc back"
		}
	case "ai":
		body = m.featuresView(th, w, bodyH)
		hint = fitHints(w, "↑ ↓ select", "[ ] agent", "Tab scope", "Enter run", "L log", "Esc back")
	case "ai_chat":
		body = m.aiChatView(th, w, bodyH)
		if m.chatRunning {
			hint = fitHints(w, "Ctrl+X cancel", "PgUp/PgDn scroll", "Esc back")
		} else {
			hint = fitHints(w, "Enter send", "Ctrl+R apply", "Ctrl+N clear", "PgUp/PgDn scroll", "Esc back")
		}
	case "ai_live":
		body = m.aiLiveView(th, w, bodyH)
		if m.aiRunning {
			hint = "↑ ↓ scroll  Esc hide  Ctrl+X cancel"
		} else {
			hint = "↑ ↓ scroll  Enter next  Esc back"
		}
	case "settings":
		body = m.settingsView(th, w, bodyH)
		hint = "↑ ↓ select  ← → / Enter change  Esc back"
	case "review":
		body = m.overlayListView(th, "Review Plan", fmt.Sprintf("%d item(s)", len(m.plan)), w, bodyH)
		hint = "Space toggle  Tab details  Enter apply  Esc discard"
	case "paths":
		body = m.overlayListView(th, "Change Details", "", w, bodyH)
		hint = "↑ ↓ scroll  Tab back  Esc cancel"
	case "help":
		body = m.helpView(th, w, bodyH)
		if w-4 >= 78 && bodyH-2 >= 16 {
			hint = "Esc back"
		} else {
			hint = "↑ ↓ scroll  Esc back"
		}
	case "root", "name", "prompt", "yt_prompt":
		mbg := th.modalBG(m.Transparency)
		title := map[string]string{
			"root":      "Music Folder",
			"name":      "Playlist Name",
			"prompt":    featureByKey(m.actionKey).Name,
			"yt_prompt": "Download from YouTube",
		}[m.mode]
		desc := map[string]string{
			"root":      "Enter an absolute path to your music folder.",
			"name":      "Enter a playlist name to save the track or selection.",
			"prompt":    fmt.Sprintf("%s — %s", m.Agent, featureByKey(m.actionKey).PromptHint),
			"yt_prompt": "Paste a YouTube video/playlist URL or type 'Artist - Song' (add @Folder to choose destination).",
		}[m.mode]
		if m.mode == "name" && m.prevMode == "picker" {
			desc = "Save selected sources as a new playlist."
		}
		content := []string{"", mbg + th.Text.fg() + boldOn + fit(desc, max(10, w-6)) + boldOff}
		if m.mode == "yt_prompt" {
			target := "Downloads"
			if p := m.subject(); p != "" && m.tracks[p].Dir != "" && m.tracks[p].Dir != "." {
				target = m.tracks[p].Dir
			}
			content = append(content,
				"",
				mbg+th.Muted.fg()+"Default folder: "+th.Accent2.fg()+target+"/"+th.Muted.fg()+"  ·  Format: MP3 + cover + LRCLIB lyrics",
				mbg+th.Accent2.fg()+"• "+th.Text.fg()+"https://youtu.be/...",
				mbg+th.Accent2.fg()+"• "+th.Text.fg()+"Luna North - Glass Harbor @Ambient",
			)
		}
		content = append(content, "", mbg+th.Muted.fg()+"Press Enter to confirm, Esc to cancel.")
		body = modalBox(th, m.Transparency, m.FrameStyle, title, "", content, w, bodyH)
		hint = fitHints(w, "Enter confirm", "Ctrl+U clear", "Esc back")
	}

	// Top header: brand mark + mode context left, active job or rarer quick actions right.
	modeLabel := ""
	switch m.mode {
	case "picker":
		modeLabel = "Sources"
	case "settings":
		modeLabel = "Settings"
	case "ai", "ai_live", "review", "paths", "yt_prompt":
		modeLabel = "Features"
	case "ai_chat":
		modeLabel = "Chat"
	case "help":
		modeLabel = "Help"
	case "lyrics":
		modeLabel = "Lyrics"
	}
	brand := boldOn + th.Accent.fg() + "◉ vibe.music" + boldOff
	if modeLabel != "" && w >= 42 {
		brand += th.Faint.fg() + " │ " + th.Muted.fg() + modeLabel
	}
	rightHead := ""
	if m.aiRunning {
		rightHead = th.Accent2.fg() + boldOn + m.spin() + " " + m.Agent + ": " + m.aiPhase + " [a]" + boldOff
	} else if m.mediaRunning {
		rightHead = th.Accent2.fg() + boldOn + fmt.Sprintf("%s %s %d/%d", m.spin(), m.mediaProg.Label, m.mediaProg.Done, max(1, m.mediaProg.Total)) + boldOff
	} else if m.loading {
		rightHead = th.Accent.fg() + m.spin() + " Scanning…"
	} else if m.chatRunning {
		rightHead = th.Accent2.fg() + boldOn + m.spin() + " " + m.Agent + ": " + m.chatStatus + boldOff
	} else if m.textMode() || m.mode == "ai_chat" {
		rightHead = th.Text.fg() + "Esc" + th.Muted.fg() + " back"
	} else {
		pill := func(k, txt string) string {
			return th.Text.fg() + k + th.Muted.fg() + " " + txt
		}
		switch {
		case w >= 86:
			rightHead = pill("v", "view") + "   " + pill("a", "features") + "   " + pill(",", "settings") + "   " + pill("?", "help")
		case w >= 62:
			rightHead = pill("v", "view") + "  " + pill("a", "feat") + "  " + pill(",", "set") + "  " + pill("?", "help")
		case w >= 46:
			rightHead = pill(",", "set") + "  " + pill("?", "help")
		}
	}
	top := padWithBG(brand, max(12, w-ansi.StringWidth(rightHead)), chbg) + rightHead

	// Row 2: quiet air line (or active progress/status toast)
	statusLine := ""
	if m.mediaRunning && m.mediaProg.Total > 0 {
		barW := min(24, max(8, w/4))
		filled := min(barW, m.mediaProg.Done*barW/max(1, m.mediaProg.Total))
		bar := th.Accent.fg() + strings.Repeat("█", filled) + th.Faint.fg() + strings.Repeat("░", barW-filled)
		statusLine = th.Accent2.fg() + m.spin() + " " + m.mediaProg.Label + " [" + bar + th.Accent2.fg() +
			fmt.Sprintf("] %d/%d ", m.mediaProg.Done, m.mediaProg.Total) + th.Muted.fg() + m.mediaProg.Current
	} else if m.status != "" {
		col := th.Accent.fg()
		prefix := "• "
		switch m.statusKind {
		case "ok":
			col = th.Good.fg()
			prefix = "✓ "
		case "warn":
			col = th.Warn.fg()
			prefix = "! "
		case "err":
			col = th.Err.fg()
			prefix = "✕ "
		}
		statusLine = col + prefix + m.status
	}

	var inputLine string
	if m.mode == "ai_chat" {
		value := clean(m.chatInput)
		if value == "" {
			inputLine = th.Accent.fg() + boldOn + "› " + boldOff + th.Accent.fg() + "▏" + th.Muted.fg() + " Message " + m.Agent + "…"
		} else {
			if nw := ansi.StringWidth(value); nw > w-6 {
				value = ansi.TruncateLeft(value, nw-w+7, "…")
			}
			inputLine = th.Accent.fg() + boldOn + "› " + boldOff + th.Text.fg() + value + th.Accent.fg() + "▏"
		}
	} else if m.textMode() {
		value := clean(m.input)
		if nw := ansi.StringWidth(value); nw > w-6 {
			value = ansi.TruncateLeft(value, nw-w+7, "…")
		}
		inputLine = th.Accent.fg() + boldOn + "› " + boldOff + th.Text.fg() + value + th.Accent.fg() + "▏"
	}

	// Transport Deck
	rule := th.Border.fg() + strings.Repeat(hCh, w)

	playIcon := th.Muted.fg() + "■"
	if m.player != nil {
		if m.paused {
			playIcon = th.Warn.fg() + boldOn + "⏸" + boldOff
		} else {
			playIcon = th.Accent.fg() + boldOn + "▶" + boldOff
		}
	}
	curTrack := m.tracks[m.Current]
	curLabel := label(curTrack)
	if curLabel == "" {
		curLabel = "Stopped"
	}
	favMark := ""
	if m.Current != "" && slices.Contains(m.Favorites, m.Current) {
		favMark = "  " + th.Accent2.fg() + "♥"
	}
	var modeBits []string
	if m.Repeat == 1 {
		modeBits = append(modeBits, th.Accent.fg()+"↻ 1")
	} else if m.Repeat == 2 {
		modeBits = append(modeBits, th.Accent.fg()+"↻ ALL")
	}
	if m.Shuffled {
		modeBits = append(modeBits, th.Accent2.fg()+"⇄")
	}
	modeBits = append(modeBits, m.renderVolume(th, w >= 58))
	rightDeck := strings.Join(modeBits, "  ")
	nowLine := padWithBG(playIcon+"  "+th.Text.fg()+boldOn+curLabel+boldOff+favMark, max(10, w-ansi.StringWidth(rightDeck)-1), chbg) + " " + rightDeck

	pCh, nCh, rCh, stoppedNCh := barGlyphs(m.BarStyle)
	posStr, endStr := clock(m.Position), clock(curTrack.Seconds)
	barW := max(6, w-len(posStr)-len(endStr)-4)
	ratio := 0.0
	if curTrack.Seconds > 0 {
		ratio = min(1, max(0, m.Position/curTrack.Seconds))
	}
	played := int(float64(barW) * ratio)
	rem := max(0, barW-played-1)
	needle := nCh
	if m.player == nil {
		needle = stoppedNCh
	}
	timeline := th.Text.fg() + posStr + "  " +
		th.Accent.fg() + strings.Repeat(pCh, max(0, played)) +
		boldOn + needle + boldOff +
		th.Faint.fg() + strings.Repeat(rCh, rem) +
		"  " + th.Muted.fg() + endStr

	hintLine := th.Muted.fg() + hint

	var out strings.Builder
	size := len(m.kittyTx) + m.h*64 + 6*w
	for _, line := range body {
		size += len(line)
	}
	out.Grow(size)
	out.WriteString(m.kittyTx)
	text := th.Text.fg()
	writeRow := func(line, bg string) {
		out.WriteString(bg)
		out.WriteString(text)
		out.WriteByte(' ')
		out.WriteString(padWithBG(line, w, bg))
		out.WriteString(bg)
		out.WriteString(" " + reset + "\n")
	}
	statusBG := cbg
	if m.Transparency == 2 {
		statusBG = chbg
	}
	writeRow(top, chbg)
	writeRow(statusLine, statusBG)
	for _, b := range body {
		writeRow(b, cbg)
	}
	if m.textMode() || m.mode == "ai_chat" {
		writeRow(inputLine, chbg)
	}
	writeRow(rule, chbg)
	writeRow(nowLine, chbg)
	writeRow(timeline, chbg)
	writeRow(hintLine, chbg)
	return strings.TrimSuffix(out.String(), "\n")
}
