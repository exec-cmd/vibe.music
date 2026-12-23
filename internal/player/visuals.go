package player

import (
	"math"
	"strings"
)

const waterfallDepth = 64

// waterfallHistory keeps the most recent spectrum rows in a fixed-size ring so
// scrolling history never grows memory during playback.
type waterfallHistory struct {
	rows  [waterfallDepth][32]float64
	next  int
	count int
}

func (h *waterfallHistory) push(v [32]float64) {
	h.rows[h.next] = v
	h.next = (h.next + 1) % waterfallDepth
	if h.count < waterfallDepth {
		h.count++
	}
}

func (h *waterfallHistory) row(age int) ([32]float64, bool) {
	if age < 0 || age >= h.count {
		return [32]float64{}, false
	}
	idx := (h.next - 1 - age) % waterfallDepth
	if idx < 0 {
		idx += waterfallDepth
	}
	return h.rows[idx], true
}

// visualRows renders the Waterfall (5), Orbit (6), and Mirror (7) stages as
// exactly h rows of display width w, using the active theme panel background.
func (m *model) visualRows(w, h int) []string {
	if h <= 0 || w <= 0 {
		return make([]string, max(0, h))
	}
	th := m.theme()
	bg := th.panelBG(m.Transparency)
	if m.mode == "full" {
		bg = th.modalBG(m.Transparency)
	}
	switch m.Stage {
	case 5:
		return m.waterfallRows(th, bg, w, h)
	case 6:
		return m.orbitRows(th, bg, w, h)
	case 7:
		return m.mirrorRows(th, bg, w, h)
	default:
		lines := make([]string, h)
		blank := bg + strings.Repeat(" ", w)
		for y := range lines {
			lines[y] = blank
		}
		return lines
	}
}

func visualRamp(th Theme) [8]string {
	var ramp [8]string
	for i := range ramp {
		t := float64(i) / float64(len(ramp)-1)
		var c RGB
		if t < 0.5 {
			c = blendRGB(th.Faint, th.Accent, t*2)
		} else {
			c = blendRGB(th.Accent, th.Accent2, (t-0.5)*2)
		}
		ramp[i] = c.fg()
	}
	return ramp
}

func visualClamp(v float64) float64 {
	return max(0, min(1, v))
}

func (m *model) waterfallRows(th Theme, bg string, w, h int) []string {
	lines := make([]string, h)
	ramp := visualRamp(th)
	for y := 0; y < h; y++ {
		row, ok := m.waterfall.row(y)
		if !ok && y == 0 && m.waterfall.count == 0 {
			row, ok = m.levels, true
		}
		var b strings.Builder
		b.WriteString(bg)
		for x := 0; x < w; x++ {
			bi := x * len(row) / w
			v := 0.0
			if ok {
				v = visualClamp(row[bi])
			}
			if v < 0.03 {
				b.WriteByte(' ')
				continue
			}
			gi := min(len(eqGlyphs)-1, max(0, int(v*float64(len(eqGlyphs)))))
			ci := min(len(ramp)-1, max(0, int(v*float64(len(ramp)))))
			b.WriteString(ramp[ci])
			b.WriteRune(eqGlyphs[gi])
		}
		lines[y] = b.String()
	}
	return lines
}

func visualBand(ang float64, n int) int {
	t := (ang + math.Pi) / (2 * math.Pi)
	if t < 0 {
		t = 0
	} else if t >= 1 {
		t = 0.999999
	}
	return int(t*float64(n)) % n
}

func orbitRayGlyph(ang float64) rune {
	a := math.Mod(ang, math.Pi)
	if a < 0 {
		a += math.Pi
	}
	switch {
	case a < math.Pi/8 || a >= 7*math.Pi/8:
		return '─'
	case a >= 3*math.Pi/8 && a < 5*math.Pi/8:
		return '│'
	case a < 3*math.Pi/8:
		return '╲'
	default:
		return '╱'
	}
}

func (m *model) orbitRows(th Theme, bg string, w, h int) []string {
	const sectors = 32
	lines := make([]string, h)
	ramp := visualRamp(th)
	cx := (float64(w) - 1) / 2
	cy := (float64(h) - 1) / 2
	maxR := math.Min(float64(w)/2, float64(h))
	if maxR < 0.5 {
		maxR = 0.5
	}
	ring := maxR * 0.58
	ringBand := math.Max(0.45, maxR*0.07)
	core := math.Max(0.55, maxR*0.12)
	pulse := 0.5 + 0.5*math.Sin(float64(m.frame)*0.18)
	if m.paused {
		pulse = 0.5
	}
	var sectorLvl [sectors]float64
	var ringStyle [sectors]string
	for i := range sectorLvl {
		sectorLvl[i] = visualClamp(m.levels[i%len(m.levels)])
		ringStyle[i] = blendRGB(th.Accent2, th.Accent, 0.25+0.35*sectorLvl[i]).fg()
	}
	coreStyle := blendRGB(th.Accent, th.Accent2, pulse).fg()

	for y := 0; y < h; y++ {
		var b strings.Builder
		b.WriteString(bg)
		dy := (float64(y) - cy) * 2
		for x := 0; x < w; x++ {
			dx := float64(x) - cx
			dist := math.Hypot(dx, dy)
			ang := math.Atan2(dy, dx)
			bi := visualBand(ang, sectors)
			var glyph rune
			style := ""
			switch {
			case dist <= core:
				glyph = '●'
				style = coreStyle
			case math.Abs(dist-ring) <= ringBand:
				glyph = '○'
				style = ringStyle[bi]
			default:
				lvl := sectorLvl[bi]
				rayEnd := ring + (0.10+0.30*lvl)*maxR*(0.72+0.28*pulse)
				if dist > ring+ringBand && dist <= rayEnd {
					centerAng := -math.Pi + (float64(bi)+0.5)*(2*math.Pi/sectors)
					dev := math.Abs(math.Remainder(ang-centerAng, 2*math.Pi))
					perp := dist * math.Sin(math.Min(dev, math.Pi/2))
					if perp <= math.Max(0.5, dist*0.06) {
						glyph = orbitRayGlyph(ang)
						t := visualClamp((dist - ring) / (rayEnd - ring + 0.001))
						ci := min(len(ramp)-1, max(0, int((0.35+0.65*t)*float64(len(ramp)))))
						style = ramp[ci]
					}
				}
			}
			if glyph == 0 {
				b.WriteByte(' ')
				continue
			}
			b.WriteString(style)
			b.WriteRune(glyph)
		}
		lines[y] = b.String()
	}
	return lines
}

func (m *model) mirrorRows(th Theme, bg string, w, h int) []string {
	lines := make([]string, h)
	ramp := visualRamp(th)
	center := float64(h-1) / 2
	half := math.Max(0.5, float64(h)/2)
	for y := 0; y < (h+1)/2; y++ {
		var b strings.Builder
		b.WriteString(bg)
		dy := math.Abs(float64(y) - center)
		lastStyle := ""
		for x := 0; x < w; x++ {
			bi := x * len(m.levels) / w
			reach := visualClamp(m.levels[bi]) * half
			var glyph rune
			style := ""
			switch {
			case dy+0.5 <= reach:
				glyph = '█'
			case reach > 0 && dy-0.5 < reach:
				frac := reach - (dy - 0.5)
				gi := min(len(eqGlyphs)-1, max(0, int(frac*float64(len(eqGlyphs)))))
				glyph = eqGlyphs[gi]
			case h%2 == 1 && y == h/2:
				glyph = '─'
				style = th.Faint.fg()
			}
			if glyph == 0 {
				b.WriteByte(' ')
				continue
			}
			if style == "" {
				t := math.Min(1, dy/half)
				ci := min(len(ramp)-1, max(0, int((1-t*0.65)*float64(len(ramp)))))
				style = ramp[ci]
			}
			if lastStyle != style {
				b.WriteString(style)
				lastStyle = style
			}
			b.WriteRune(glyph)
		}
		lines[y] = b.String()
		lines[h-1-y] = lines[y]
	}
	return lines
}
