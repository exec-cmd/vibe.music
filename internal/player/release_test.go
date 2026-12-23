package player

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestInvalidPlaybackSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte(`{"Repeat":-1,"Volume":999}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := readState(file)
	if err != nil || s.Repeat != 0 || s.Volume != 100 {
		t.Fatalf("repeat=%d volume=%d err=%v", s.Repeat, s.Volume, err)
	}
}

func TestStageCycle(t *testing.T) {
	m := &model{}
	for _, name := range []string{"Lyrics", "Wave", "Spectrum", "Minimal", "Waterfall", "Orbit", "Mirror", "Cover"} {
		m.transportKey("v")
		if got := m.settingsValue("stage"); got != name {
			t.Fatalf("got %s, want %s", got, name)
		}
	}
}

func TestAutoIdentifySetting(t *testing.T) {
	m := &model{mode: "settings"}
	m.Agent = "OpenCode"
	if got := m.settingsValue("autoIdentify"); got != "Off" || m.lookupAgent() != "" {
		t.Fatalf("expected opt-in, got %q", got)
	}
	for i, def := range settingsDefs {
		if def.Key == "autoIdentify" {
			m.menu = i
			m.key(tea.KeyMsg{Type: tea.KeyRight})
		}
	}
	if m.settingsValue("autoIdentify") != "On" || m.lookupAgent() != "OpenCode" {
		t.Fatal("cannot enable automatic identification")
	}
}

func TestStaleLyrics(t *testing.T) {
	m := &model{}
	m.Current = "b.mp3"
	m.art = art{Path: "a.mp3", Lines: []lyric{{0, "previous song"}}}
	rows := m.renderKaraokeLyrics(m.theme(), "", 60, 10)
	if strings.Contains(strings.Join(rows, "\n"), "previous song") {
		t.Fatal("displayed another song's lyrics")
	}
}

func TestMoveErrorAfterPartialSuccess(t *testing.T) {
	m := &model{}
	m.Root = t.TempDir()
	for _, file := range []string{"a.mp3", "b.mp3", "taken.mp3"} {
		if err := os.WriteFile(filepath.Join(m.Root, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.plan = []change{{From: "a.mp3", To: "moved.mp3"}, {From: "b.mp3", To: "taken.mp3"}}
	m.applyPlan()
	if m.statusKind != "err" || !strings.Contains(m.status, "1") {
		t.Fatalf("partial failure masked: %s", m.status)
	}
}

func BenchmarkSpectrum(b *testing.B) {
	m := &model{w: 120, h: 35}
	m.Stage = 3
	b.ReportAllocs()
	for b.Loop() {
		m.View()
	}
}

func TestKittyHideAndRestore(t *testing.T) {
	t.Setenv("VIBE_COVER_MODE", "kitty")
	m := &model{w: 120, h: 35}
	m.Current = "a.mp3"
	m.art = art{Path: m.Current, PNG: []byte("image")}
	m.syncKittyCover()
	first := m.kittyImgID
	m.Stage = 1
	m.syncKittyCover()
	if first == 0 || m.kittyTx != kittyDeleteSeq(first) {
		t.Fatal("hiding the cover should release only its own image")
	}
	m.Stage = 0
	m.syncKittyCover()
	if first == m.kittyImgID {
		t.Fatal("restored cover did not get a fresh image")
	}
}
