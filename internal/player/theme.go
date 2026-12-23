package player

import (
	"math"
	"strconv"
)

type RGB struct {
	R, G, B uint8
}

func (c RGB) fg() string {
	return c.escape("\033[38;2;")
}

func (c RGB) bg() string {
	return c.escape("\033[48;2;")
}

func (c RGB) escape(prefix string) string {
	var buf [20]byte
	b := append(buf[:0], prefix...)
	b = strconv.AppendUint(b, uint64(c.R), 10)
	b = strconv.AppendUint(append(b, ';'), uint64(c.G), 10)
	b = strconv.AppendUint(append(b, ';'), uint64(c.B), 10)
	return string(append(b, 'm'))
}

func blendRGB(a, b RGB, t float64) RGB {
	t = max(0, min(1, t))
	return RGB{
		R: uint8(math.Round(float64(a.R)*(1-t) + float64(b.R)*t)),
		G: uint8(math.Round(float64(a.G)*(1-t) + float64(b.G)*t)),
		B: uint8(math.Round(float64(a.B)*(1-t) + float64(b.B)*t)),
	}
}

func relLum(c RGB) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(a, b RGB) float64 {
	l1, l2 := relLum(a), relLum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func readableOn(bg RGB) RGB {
	dark := RGB{20, 22, 26}
	light := RGB{245, 242, 235}
	if contrastRatio(bg, dark) >= contrastRatio(bg, light) {
		return dark
	}
	return light
}

func ensureContrast(fg, bg RGB, minRatio float64) RGB {
	if contrastRatio(fg, bg) >= minRatio {
		return fg
	}
	target := readableOn(bg)
	for step := 1; step <= 10; step++ {
		cand := blendRGB(fg, target, float64(step)/10.0)
		if contrastRatio(cand, bg) >= minRatio {
			return cand
		}
	}
	return target
}

type Theme struct {
	Name     string
	Light    bool
	Canvas   RGB
	Panel    RGB
	Surface  RGB
	Border   RGB
	Text     RGB
	Muted    RGB
	Faint    RGB
	Accent   RGB
	Accent2  RGB
	SelectBg RGB
	SelectFg RGB
	Good     RGB
	Warn     RGB
	Err      RGB
}

var themeNames = []string{
	"Obsidian Studio",
	"Vinyl Cream",
	"Matcha Tape",
	"Midnight Indigo",
	"Sakura Dusk",
	"Nordic Slate",
	"Catppuccin Mocha",
	"Catppuccin Latte",
	"Tokyo Night",
	"Gruvbox Warm",
	"Rosé Pine",
	"Kanagawa",
	"Monochrome Noir",
	"Adaptive",
}

var transparencyNames = []string{"Opaque", "Semi", "Soft", "Full"}
var surfaceTintNames = []string{"Low", "Soft", "Medium", "Deep", "High"}
var frameStyleNames = []string{"Rounded", "Sharp", "Double", "Minimal"}
var barStyleNames = []string{"Classic", "Blocks", "Dots", "Sleek"}
var coverModeNames = []string{"Auto", "Kitty", "Blocks"}

func frameGlyphs(style int) (tl, tr, bl, br, h, v string, minimal bool) {
	switch style {
	case 1:
		return "┌", "┐", "└", "┘", "─", "│", false
	case 2:
		return "╔", "╗", "╚", "╝", "═", "║", false
	case 3:
		return "", "", "", "", "─", "│", true
	default:
		return "╭", "╮", "╰", "╯", "─", "│", false
	}
}

func barGlyphs(style int) (played, needle, rem, stoppedNeedle string) {
	switch style {
	case 1:
		return "▓", "█", "░", "░"
	case 2:
		return "━", "◈", "·", "·"
	case 3:
		return "═", "◉", "─", "─"
	default:
		return "━", "●", "─", "─"
	}
}

var baseThemes = map[string]Theme{
	"Obsidian Studio": {
		Name:     "Obsidian Studio",
		Canvas:   RGB{20, 22, 26},
		Panel:    RGB{27, 30, 36},
		Surface:  RGB{35, 39, 47},
		Border:   RGB{54, 60, 72},
		Text:     RGB{240, 236, 225},
		Muted:    RGB{156, 162, 174},
		Faint:    RGB{82, 88, 102},
		Accent:   RGB{232, 168, 90},
		Accent2:  RGB{126, 200, 165},
		SelectBg: RGB{232, 168, 90},
		SelectFg: RGB{20, 22, 26},
		Good:     RGB{126, 200, 165},
		Warn:     RGB{232, 184, 90},
		Err:      RGB{224, 108, 117},
	},
	"Vinyl Cream": {
		Name:     "Vinyl Cream",
		Light:    true,
		Canvas:   RGB{244, 239, 230},
		Panel:    RGB{234, 227, 214},
		Surface:  RGB{224, 215, 198},
		Border:   RGB{189, 178, 160},
		Text:     RGB{35, 32, 27},
		Muted:    RGB{94, 86, 74},
		Faint:    RGB{158, 148, 132},
		Accent:   RGB{178, 62, 36},
		Accent2:  RGB{42, 112, 82},
		SelectBg: RGB{178, 62, 36},
		SelectFg: RGB{252, 249, 244},
		Good:     RGB{46, 125, 88},
		Warn:     RGB{178, 112, 24},
		Err:      RGB{186, 54, 48},
	},
	"Matcha Tape": {
		Name:     "Matcha Tape",
		Canvas:   RGB{18, 25, 22},
		Panel:    RGB{25, 35, 30},
		Surface:  RGB{33, 46, 40},
		Border:   RGB{52, 72, 62},
		Text:     RGB{230, 237, 229},
		Muted:    RGB{146, 168, 156},
		Faint:    RGB{76, 98, 87},
		Accent:   RGB{149, 213, 140},
		Accent2:  RGB{226, 190, 121},
		SelectBg: RGB{149, 213, 140},
		SelectFg: RGB{18, 25, 22},
		Good:     RGB{149, 213, 140},
		Warn:     RGB{226, 190, 121},
		Err:      RGB{224, 118, 112},
	},
	"Midnight Indigo": {
		Name:     "Midnight Indigo",
		Canvas:   RGB{17, 21, 36},
		Panel:    RGB{24, 30, 50},
		Surface:  RGB{33, 41, 66},
		Border:   RGB{54, 65, 102},
		Text:     RGB{232, 236, 248},
		Muted:    RGB{144, 156, 192},
		Faint:    RGB{76, 86, 122},
		Accent:   RGB{122, 162, 247},
		Accent2:  RGB{247, 118, 142},
		SelectBg: RGB{122, 162, 247},
		SelectFg: RGB{17, 21, 36},
		Good:     RGB{115, 218, 202},
		Warn:     RGB{224, 175, 104},
		Err:      RGB{247, 118, 142},
	},
	"Sakura Dusk": {
		Name:     "Sakura Dusk",
		Canvas:   RGB{26, 20, 28},
		Panel:    RGB{36, 28, 39},
		Surface:  RGB{48, 37, 52},
		Border:   RGB{74, 58, 82},
		Text:     RGB{245, 234, 240},
		Muted:    RGB{178, 154, 170},
		Faint:    RGB{98, 80, 94},
		Accent:   RGB{242, 156, 184},
		Accent2:  RGB{242, 188, 128},
		SelectBg: RGB{242, 156, 184},
		SelectFg: RGB{26, 20, 28},
		Good:     RGB{152, 214, 172},
		Warn:     RGB{242, 188, 128},
		Err:      RGB{235, 111, 130},
	},
	"Nordic Slate": {
		Name:     "Nordic Slate",
		Canvas:   RGB{28, 33, 40},
		Panel:    RGB{36, 43, 52},
		Surface:  RGB{45, 54, 66},
		Border:   RGB{67, 79, 96},
		Text:     RGB{232, 238, 244},
		Muted:    RGB{144, 158, 176},
		Faint:    RGB{82, 94, 110},
		Accent:   RGB{114, 196, 212},
		Accent2:  RGB{224, 175, 104},
		SelectBg: RGB{114, 196, 212},
		SelectFg: RGB{22, 27, 34},
		Good:     RGB{143, 198, 148},
		Warn:     RGB{224, 175, 104},
		Err:      RGB{218, 112, 122},
	},
	"Catppuccin Mocha": {
		Name:     "Catppuccin Mocha",
		Canvas:   RGB{30, 30, 46},
		Panel:    RGB{39, 39, 58},
		Surface:  RGB{49, 50, 68},
		Border:   RGB{69, 71, 90},
		Text:     RGB{205, 214, 244},
		Muted:    RGB{166, 173, 200},
		Faint:    RGB{88, 91, 112},
		Accent:   RGB{203, 166, 247},
		Accent2:  RGB{148, 226, 213},
		SelectBg: RGB{203, 166, 247},
		SelectFg: RGB{24, 24, 37},
		Good:     RGB{166, 227, 161},
		Warn:     RGB{249, 226, 175},
		Err:      RGB{243, 139, 168},
	},
	"Catppuccin Latte": {
		Name:     "Catppuccin Latte",
		Light:    true,
		Canvas:   RGB{239, 241, 245},
		Panel:    RGB{230, 233, 239},
		Surface:  RGB{220, 224, 232},
		Border:   RGB{188, 192, 204},
		Text:     RGB{76, 79, 105},
		Muted:    RGB{108, 111, 133},
		Faint:    RGB{156, 160, 176},
		Accent:   RGB{136, 57, 239},
		Accent2:  RGB{23, 146, 153},
		SelectBg: RGB{136, 57, 239},
		SelectFg: RGB{250, 250, 252},
		Good:     RGB{64, 160, 43},
		Warn:     RGB{223, 142, 29},
		Err:      RGB{210, 15, 57},
	},
	"Tokyo Night": {
		Name:     "Tokyo Night",
		Canvas:   RGB{26, 27, 38},
		Panel:    RGB{36, 40, 59},
		Surface:  RGB{47, 53, 73},
		Border:   RGB{65, 72, 104},
		Text:     RGB{192, 202, 245},
		Muted:    RGB{154, 165, 206},
		Faint:    RGB{86, 95, 137},
		Accent:   RGB{122, 162, 247},
		Accent2:  RGB{125, 207, 255},
		SelectBg: RGB{122, 162, 247},
		SelectFg: RGB{22, 22, 30},
		Good:     RGB{158, 206, 106},
		Warn:     RGB{224, 175, 104},
		Err:      RGB{247, 118, 142},
	},
	"Gruvbox Warm": {
		Name:     "Gruvbox Warm",
		Canvas:   RGB{40, 40, 40},
		Panel:    RGB{50, 48, 47},
		Surface:  RGB{60, 56, 54},
		Border:   RGB{80, 73, 69},
		Text:     RGB{235, 219, 178},
		Muted:    RGB{189, 174, 147},
		Faint:    RGB{124, 111, 100},
		Accent:   RGB{254, 128, 25},
		Accent2:  RGB{142, 192, 124},
		SelectBg: RGB{254, 128, 25},
		SelectFg: RGB{29, 32, 33},
		Good:     RGB{184, 187, 38},
		Warn:     RGB{250, 189, 47},
		Err:      RGB{251, 73, 52},
	},
	"Rosé Pine": {
		Name:     "Rosé Pine",
		Canvas:   RGB{25, 23, 36},
		Panel:    RGB{31, 29, 46},
		Surface:  RGB{38, 35, 58},
		Border:   RGB{64, 61, 82},
		Text:     RGB{224, 222, 244},
		Muted:    RGB{144, 140, 170},
		Faint:    RGB{110, 106, 134},
		Accent:   RGB{235, 188, 186},
		Accent2:  RGB{156, 207, 216},
		SelectBg: RGB{235, 188, 186},
		SelectFg: RGB{25, 23, 36},
		Good:     RGB{156, 207, 216},
		Warn:     RGB{246, 193, 119},
		Err:      RGB{235, 111, 146},
	},
	"Kanagawa": {
		Name:     "Kanagawa",
		Canvas:   RGB{31, 31, 40},
		Panel:    RGB{42, 42, 55},
		Surface:  RGB{54, 54, 70},
		Border:   RGB{84, 84, 109},
		Text:     RGB{220, 215, 186},
		Muted:    RGB{166, 166, 156},
		Faint:    RGB{114, 113, 105},
		Accent:   RGB{126, 156, 216},
		Accent2:  RGB{230, 195, 132},
		SelectBg: RGB{126, 156, 216},
		SelectFg: RGB{22, 22, 29},
		Good:     RGB{152, 187, 108},
		Warn:     RGB{230, 195, 132},
		Err:      RGB{228, 104, 118},
	},
	"Monochrome Noir": {
		Name:     "Monochrome Noir",
		Canvas:   RGB{18, 18, 20},
		Panel:    RGB{26, 26, 30},
		Surface:  RGB{36, 36, 41},
		Border:   RGB{61, 61, 69},
		Text:     RGB{242, 242, 240},
		Muted:    RGB{160, 160, 168},
		Faint:    RGB{94, 94, 102},
		Accent:   RGB{228, 228, 224},
		Accent2:  RGB{158, 196, 176},
		SelectBg: RGB{228, 228, 224},
		SelectFg: RGB{18, 18, 20},
		Good:     RGB{158, 196, 176},
		Warn:     RGB{220, 196, 140},
		Err:      RGB{224, 128, 132},
	},
}

func resolveTheme(name string, a art, tint int) Theme {
	if name == "Adaptive" {
		base := baseThemes["Obsidian Studio"]
		base.Name = "Adaptive"
		if a.HasColor {
			base.Canvas = blendRGB(RGB{16, 18, 22}, a.Accent, 0.12)
			base.Panel = blendRGB(RGB{22, 25, 31}, a.Accent, 0.16)
			base.Surface = blendRGB(RGB{30, 34, 42}, a.Accent, 0.22)
			base.Border = blendRGB(RGB{64, 70, 82}, a.Accent, 0.34)
			base.Text = ensureContrast(blendRGB(RGB{240, 238, 234}, a.Accent, 0.06), base.Panel, 7.0)
			base.Muted = ensureContrast(blendRGB(RGB{166, 172, 184}, a.Accent, 0.18), base.Panel, 4.8)
			base.Faint = blendRGB(RGB{92, 98, 112}, a.Accent, 0.24)
			base.Accent = ensureContrast(a.Accent, base.Panel, 4.8)
			base.Accent2 = ensureContrast(a.Accent2, base.Panel, 4.5)
			base.SelectBg = base.Accent
			base.SelectFg = readableOn(base.SelectBg)
		}
		return applyTint(base, tint)
	}
	t, ok := baseThemes[name]
	if !ok {
		t = baseThemes["Obsidian Studio"]
	}
	t = applyTint(t, tint)
	t.Text = ensureContrast(t.Text, t.Panel, 4.5)
	t.Muted = ensureContrast(t.Muted, t.Panel, 4.7)
	t.Accent = ensureContrast(t.Accent, t.Panel, 4.5)
	t.SelectFg = ensureContrast(t.SelectFg, t.SelectBg, 4.5)
	return t
}

func applyTint(t Theme, tint int) Theme {
	tint = max(0, min(4, tint))
	if tint == 2 {
		return t
	}
	delta := float64(tint-2) * 0.12
	if delta < 0 {
		factor := -delta
		t.Panel = blendRGB(t.Panel, t.Canvas, factor*1.5)
		t.Surface = blendRGB(t.Surface, t.Panel, factor*1.2)
		t.Border = blendRGB(t.Border, t.Canvas, factor*1.1)
	} else {
		target := RGB{255, 255, 255}
		if t.Light {
			target = RGB{20, 18, 15}
		}
		t.Panel = blendRGB(t.Panel, target, delta*0.32)
		t.Surface = blendRGB(t.Surface, target, delta*0.42)
		t.Border = blendRGB(t.Border, t.Accent, delta*0.55)
	}
	return t
}

func (t Theme) canvasBG(transparency int) string {
	if transparency >= 1 {
		return "\033[49m"
	}
	return t.Canvas.bg()
}

func (t Theme) panelBG(transparency int) string {
	if transparency >= 2 {
		return "\033[49m"
	}
	return t.Panel.bg()
}

func (t Theme) chromeBG(transparency int) string {
	switch transparency {
	case 0:
		return t.Canvas.bg()
	case 2: // Soft overall transparency: cohesive panel-tinted deck/bars over transparent workspace
		return t.Panel.bg()
	default: // Semi (1) and Full (3): transparent outer chrome
		return "\033[49m"
	}
}

func (t Theme) modalBG(transparency int) string {
	if transparency >= 3 {
		return "\033[49m"
	}
	return t.Panel.bg()
}

func (t Theme) surfaceBG(transparency int) string {
	if transparency >= 3 {
		return "\033[49m"
	}
	return t.Surface.bg()
}

func extractDominantColors(rgb []byte) (RGB, RGB, bool) {
	if len(rgb) < 3 {
		return RGB{}, RGB{}, false
	}
	type bucket struct {
		weight  float64
		r, g, b float64
	}
	var buckets [12]bucket
	for i := 0; i+2 < len(rgb); i += 3 {
		r, g, b := float64(rgb[i])/255.0, float64(rgb[i+1])/255.0, float64(rgb[i+2])/255.0
		mx := max(r, max(g, b))
		mn := min(r, min(g, b))
		delta := mx - mn
		if mx < 0.18 || mx > 0.96 || delta < 0.12 {
			continue
		}
		sat := delta / mx
		if sat < 0.20 {
			continue
		}
		var hue float64
		switch mx {
		case r:
			hue = math.Mod((g-b)/delta, 6)
		case g:
			hue = (b-r)/delta + 2
		default:
			hue = (r-g)/delta + 4
		}
		if hue < 0 {
			hue += 6
		}
		idx := int(hue*2) % 12
		w := sat * sat * (0.4 + 0.6*mx)
		buckets[idx].weight += w
		buckets[idx].r += float64(rgb[i]) * w
		buckets[idx].g += float64(rgb[i+1]) * w
		buckets[idx].b += float64(rgb[i+2]) * w
	}
	best1, best2 := -1, -1
	for i := range buckets {
		if buckets[i].weight == 0 {
			continue
		}
		if best1 < 0 || buckets[i].weight > buckets[best1].weight {
			best1 = i
		}
	}
	if best1 < 0 {
		return RGB{}, RGB{}, false
	}
	for i := range buckets {
		if buckets[i].weight == 0 || i == best1 {
			continue
		}
		dist := min((i-best1+12)%12, (best1-i+12)%12)
		if dist < 2 {
			continue
		}
		if best2 < 0 || buckets[i].weight > buckets[best2].weight {
			best2 = i
		}
	}
	toRGB := func(b bucket) RGB {
		return RGB{
			R: uint8(max(0, min(255, math.Round(b.r/b.weight)))),
			G: uint8(max(0, min(255, math.Round(b.g/b.weight)))),
			B: uint8(max(0, min(255, math.Round(b.b/b.weight)))),
		}
	}
	c1 := toRGB(buckets[best1])
	c2 := RGB{126, 200, 165}
	if best2 >= 0 {
		c2 = toRGB(buckets[best2])
	} else {
		c2 = blendRGB(c1, RGB{240, 236, 225}, 0.35)
	}
	return c1, c2, true
}
