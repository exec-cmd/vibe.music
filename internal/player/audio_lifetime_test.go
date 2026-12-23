package player

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStopKillsMpvIgnoringQuit(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "mpv.pid")
	fake := filepath.Join(dir, "mpv")
	script := "#!/bin/sh\nprintf '%s' \"$$\" > \"$FAKE_MPV_PIDFILE\"\nexec sleep 30\n"
	if err := os.WriteFile(fake, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_MPV_PIDFILE", pidFile)

	s, err := play(filepath.Join(dir, "track.mp3"), 0, 50)
	if err != nil {
		t.Fatal(err)
	}

	var pid int
	deadline := time.Now().Add(2 * time.Second)
	for pid == 0 {
		b, err := os.ReadFile(pidFile)
		if err == nil {
			p, convErr := strconv.Atoi(strings.TrimSpace(string(b)))
			if convErr == nil && p > 0 {
				pid = p
				break
			}
		}
		if time.Now().After(deadline) {
			s.stop()
			t.Fatal("fake mpv did not report its pid")
		}
		time.Sleep(10 * time.Millisecond)
	}

	start := time.Now()
	s.stop()
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("stop returned after %v; fake mpv should have ignored quit until killed", elapsed)
	}

	deadline = time.Now().Add(2 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if err == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mpv process %d still alive after stop (kill error: %v)", pid, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPlayMpvFlagsAndPaths(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "mpv.args")
	fake := filepath.Join(dir, "mpv")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_MPV_ARGS\"\n"
	if err := os.WriteFile(fake, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_MPV_ARGS", argsFile)

	trackPath := filepath.Join(dir, "track name.mp3")
	s, err := play(trackPath, 12.5, 75)
	if err != nil {
		t.Fatal(err)
	}
	defer s.stop()

	select {
	case <-s.exited:
	case <-time.After(2 * time.Second):
		t.Fatal("fake mpv did not exit")
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"--no-config",
		"--vo=null",
		"--no-video",
		"--no-terminal",
		"--audio-display=no",
		"--input-ipc-client=fd://3",
		"--volume=75",
		"--start=12.500",
		"--no-osc",
		"--no-ytdl",
		"--no-load-stats-overlay",
		"--sub-auto=no",
		"--sid=no",
		"--",
		trackPath,
	}
	if got := string(raw); got != strings.Join(want, "\n")+"\n" {
		t.Fatalf("mpv args = %q, want %q", got, want)
	}
}

func TestLoadArtCanceledDoesNotLaunchTools(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "launched")
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		script := "#!/bin/sh\necho \"$0\" >> \"$FAKE_TOOL_MARKER\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TOOL_MARKER", marker)

	trackPath := filepath.Join(dir, "track.mp3")
	if err := os.WriteFile(trackPath, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cmd := loadArt(ctx, dir, "track.mp3", Track{Title: "Track"})
	if cmd == nil {
		t.Fatal("loadArt returned nil command for non-empty path")
	}
	cmd()
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("canceled loadArt launched tools: %s", b)
	}
}
