package player

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func visualTestModel(stage int, theme string) *model {
	return &model{State: State{Stage: stage, Theme: theme}}
}

func visualVisibleCount(s string) int {
	n := 0
	for _, r := range ansi.Strip(s) {
		if r != ' ' && r != '\n' && r != '\t' && r != '\r' {
			n++
		}
	}
	return n
}

func TestVisualRowsShape(t *testing.T) {
	sizes := []struct{ w, h int }{
		{0, 0}, {0, 5}, {-1, 3}, {10, -2},
		{1, 1}, {2, 1}, {3, 2}, {4, 2}, {7, 3},
		{20, 5}, {40, 12}, {80, 24}, {120, 35},
	}
	for _, stage := range []int{5, 6, 7} {
		m := visualTestModel(stage, "Obsidian Studio")
		for i := range m.levels {
			m.levels[i] = 0.2 + float64(i)/40.0
		}
		for k := 0; k < 12; k++ {
			m.waterfall.push(m.levels)
		}
		for _, sz := range sizes {
			rows := m.visualRows(sz.w, sz.h)
			if len(rows) != max(0, sz.h) {
				t.Fatalf("stage %d %dx%d: got %d rows, want %d", stage, sz.w, sz.h, len(rows), max(0, sz.h))
			}
			for y, row := range rows {
				if strings.ContainsAny(row, "\n\r") {
					t.Fatalf("stage %d %dx%d row %d contains a newline", stage, sz.w, sz.h, y)
				}
				if sz.w <= 0 {
					if row != "" {
						t.Fatalf("stage %d %dx%d row %d: expected empty, got %q", stage, sz.w, sz.h, y, row)
					}
					continue
				}
				if got := ansi.StringWidth(row); got != sz.w {
					t.Fatalf("stage %d %dx%d row %d: width %d, want %d", stage, sz.w, sz.h, y, got, sz.w)
				}
			}
		}
	}
}

func TestVisualRowsDefaultStageShape(t *testing.T) {
	m := visualTestModel(0, "Tokyo Night")
	rows := m.visualRows(24, 6)
	if len(rows) != 6 {
		t.Fatalf("got %d rows, want 6", len(rows))
	}
	for y, row := range rows {
		if ansi.StringWidth(row) != 24 {
			t.Fatalf("row %d width %d, want 24", y, ansi.StringWidth(row))
		}
		if strings.TrimSpace(ansi.Strip(row)) != "" {
			t.Fatalf("default stage should render blank rows, row %d = %q", y, ansi.Strip(row))
		}
	}
}

func TestVisualRowsDeterministic(t *testing.T) {
	for _, stage := range []int{5, 6, 7} {
		m := visualTestModel(stage, "Gruvbox Warm")
		m.frame = 7
		for i := range m.levels {
			m.levels[i] = float64(i%8) / 8.0
		}
		for k := 0; k < 10; k++ {
			m.waterfall.push(m.levels)
		}
		first := strings.Join(m.visualRows(52, 18), "\n")
		second := strings.Join(m.visualRows(52, 18), "\n")
		if first != second {
			t.Fatalf("stage %d: repeated render changed output", stage)
		}
	}
}

func TestVisualRowsAudioResponsive(t *testing.T) {
	const w, h = 48, 16
	for _, stage := range []int{5, 6, 7} {
		quiet := visualTestModel(stage, "Tokyo Night")
		loud := visualTestModel(stage, "Tokyo Night")
		quiet.frame, loud.frame = 3, 3
		for i := range loud.levels {
			loud.levels[i] = 0.85
		}
		if stage == 5 {
			for k := 0; k < 8; k++ {
				quiet.waterfall.push(quiet.levels)
				loud.waterfall.push(loud.levels)
			}
		}
		q := strings.Join(quiet.visualRows(w, h), "\n")
		l := strings.Join(loud.visualRows(w, h), "\n")
		if q == l {
			t.Fatalf("stage %d: output did not respond to spectrum levels", stage)
		}
		if qv, lv := visualVisibleCount(q), visualVisibleCount(l); lv <= qv {
			t.Fatalf("stage %d: loud render has %d glyphs, quiet has %d", stage, lv, qv)
		}
	}
}

func TestVisualRowsThemeAware(t *testing.T) {
	for _, stage := range []int{5, 6, 7} {
		dark := visualTestModel(stage, "Obsidian Studio")
		light := visualTestModel(stage, "Vinyl Cream")
		for i := range dark.levels {
			dark.levels[i] = 0.6
			light.levels[i] = 0.6
		}
		for k := 0; k < 6; k++ {
			dark.waterfall.push(dark.levels)
			light.waterfall.push(light.levels)
		}
		dr := strings.Join(dark.visualRows(48, 16), "\n")
		lr := strings.Join(light.visualRows(48, 16), "\n")
		if dr == lr {
			t.Fatalf("stage %d: themes rendered identically", stage)
		}
		if !strings.Contains(dr, dark.theme().Panel.bg()) {
			t.Fatalf("stage %d: dark render lacks its panel background", stage)
		}
		if !strings.Contains(lr, light.theme().Panel.bg()) {
			t.Fatalf("stage %d: light render lacks its panel background", stage)
		}
	}
}

func TestVisualModesDistinct(t *testing.T) {
	rendered := map[string]int{}
	for _, stage := range []int{5, 6, 7} {
		m := visualTestModel(stage, "Obsidian Studio")
		for i := range m.levels {
			m.levels[i] = 0.55
		}
		for k := 0; k < 8; k++ {
			m.waterfall.push(m.levels)
		}
		out := strings.Join(m.visualRows(48, 16), "\n")
		if prev, ok := rendered[out]; ok {
			t.Fatalf("stage %d matches stage %d output", stage, prev)
		}
		rendered[out] = stage
	}
}

func TestWaterfallHistoryBoundedAndScrolls(t *testing.T) {
	var hist waterfallHistory
	for i := 0; i < waterfallDepth*3; i++ {
		var v [32]float64
		v[0] = float64(i)
		hist.push(v)
	}
	if hist.count != waterfallDepth {
		t.Fatalf("count %d, want %d", hist.count, waterfallDepth)
	}
	newest, ok := hist.row(0)
	if !ok || newest[0] != float64(waterfallDepth*3-1) {
		t.Fatalf("newest row = %v ok=%v", newest[0], ok)
	}
	oldest, ok := hist.row(waterfallDepth - 1)
	if !ok || oldest[0] != float64(waterfallDepth*3-waterfallDepth) {
		t.Fatalf("oldest row = %v ok=%v", oldest[0], ok)
	}
	if _, ok := hist.row(waterfallDepth); ok {
		t.Fatal("history returned a row past its bounded depth")
	}

	m := visualTestModel(5, "Obsidian Studio")
	var low, high [32]float64
	for i := range low {
		low[i] = 0.1
		high[i] = 0.9
	}
	m.waterfall.push(low)
	m.waterfall.push(high)
	rows := m.visualRows(32, 4)
	if ansi.Strip(rows[0]) == ansi.Strip(rows[1]) {
		t.Fatalf("waterfall rows should scroll newest-first, got %q and %q", ansi.Strip(rows[0]), ansi.Strip(rows[1]))
	}
	if strings.TrimSpace(ansi.Strip(rows[2])) != "" || strings.TrimSpace(ansi.Strip(rows[3])) != "" {
		t.Fatalf("unused history rows should be blank, got %q and %q", ansi.Strip(rows[2]), ansi.Strip(rows[3]))
	}
}
