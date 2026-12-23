package player

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExportM3UExclusivePreservesExisting(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "Existing.m3u")
	const original = "#EXTM3U\nJazz/old.mp3\n"
	if err := os.WriteFile(existing, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exportM3U(root, "Existing", []string{"Jazz/new.mp3"}); err == nil {
		t.Fatal("expected exportM3U to refuse overwriting an existing playlist")
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("existing playlist was modified: %q", got)
	}
	if err := exportM3U(root, "Fresh", []string{"Jazz/new.mp3"}); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(root, "Fresh.m3u"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "#EXTM3U\nJazz/new.mp3\n" {
		t.Fatalf("unexpected exported playlist: %q", got)
	}
}

func TestScanCacheInvalidatesOnSizeMismatch(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Jazz")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "a.mp3")
	if err := os.WriteFile(p, []byte("1234567890"), 0644); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1700000000, 123)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // keep ffprobe out of the picture

	hit := scan(root, map[string]Track{
		"Jazz/a.mp3": {Path: "Jazz/a.mp3", Title: "Cached", Dir: "Jazz", Stamp: info.ModTime().UnixNano(), Size: info.Size()},
	})
	if got := hit.tracks["Jazz/a.mp3"]; got.Title != "Cached" {
		t.Fatalf("expected cache hit with matching size, got %+v", got)
	}

	miss := scan(root, map[string]Track{
		"Jazz/a.mp3": {Path: "Jazz/a.mp3", Title: "Stale", Dir: "Jazz", Stamp: info.ModTime().UnixNano(), Size: info.Size() - 1},
	})
	got := miss.tracks["Jazz/a.mp3"]
	if got.Title == "Stale" {
		t.Fatalf("expected size mismatch to invalidate cache entry: %+v", got)
	}
	if got.Size != info.Size() || got.Stamp != info.ModTime().UnixNano() {
		t.Fatalf("expected refreshed size and stamp, got %+v", got)
	}

	legacy := scan(root, map[string]Track{
		"Jazz/a.mp3": {Path: "Jazz/a.mp3", Title: "Legacy", Dir: "Jazz", Stamp: info.ModTime().UnixNano()},
	})
	if got := legacy.tracks["Jazz/a.mp3"]; got.Title == "Legacy" {
		t.Fatalf("expected legacy cache entry without size to be invalidated: %+v", got)
	}
}

func TestReadStateStageRangeAndAutoIdentify(t *testing.T) {
	for stage := 0; stage <= 7; stage++ {
		file := filepath.Join(t.TempDir(), "state.json")
		data, _ := json.Marshal(map[string]any{"Stage": stage})
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := readState(file)
		if err != nil {
			t.Fatal(err)
		}
		if got.Stage != stage {
			t.Fatalf("stage %d not preserved: got %d", stage, got.Stage)
		}
		if got.AutoIdentify {
			t.Fatalf("AutoIdentify should default to false")
		}
	}
	for _, tc := range []struct{ in, want int }{{-1, 0}, {8, 7}, {1000, 7}} {
		file := filepath.Join(t.TempDir(), "state.json")
		data, _ := json.Marshal(map[string]any{"Stage": tc.in})
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := readState(file)
		if err != nil {
			t.Fatal(err)
		}
		if got.Stage != tc.want {
			t.Fatalf("stage %d: got %d want %d", tc.in, got.Stage, tc.want)
		}
	}

	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte(`{"Stage":5,"AutoIdentify":true,"Cache":{"Jazz/a.mp3":{"Path":"Jazz/a.mp3","Title":"Old","Stamp":42}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readState(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != 5 || !got.AutoIdentify {
		t.Fatalf("expected stage and AutoIdentify preserved: %+v", got)
	}
	if tr := got.Cache["Jazz/a.mp3"]; tr.Title != "Old" || tr.Stamp != 42 || tr.Size != 0 {
		t.Fatalf("expected legacy cache entry compatible: %+v", tr)
	}

	bad := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(bad, []byte(`{"Stage":`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readState(bad); err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatal("expected malformed state to return an error")
	}
}
