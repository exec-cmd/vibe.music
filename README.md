<div align="center">
  <h1>vibe.music</h1>
  <p>A Linux terminal music player with synced lyrics and audio visualizations.</p>

  <p>
    <img src="https://img.shields.io/badge/go-1.27.4%2B-blue.svg" alt="Go 1.27.4+" />
    <img src="https://img.shields.io/badge/platform-Linux%20x86_64-lightgrey.svg" alt="Platform: Linux x86_64" />
    <a href="https://github.com/exec-cmd/vibe.music/releases"><img src="https://img.shields.io/badge/version-v0.1.0-blue.svg" alt="Version v0.1.0" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT" /></a>
  </p>

  <p>
    <strong>English</strong> · <a href="README.RU.md">Русский</a>
    &nbsp;|&nbsp;
    <a href="#install">Install</a> · <a href="#usage">Usage</a> · <a href="#configuration">Configuration</a> · <a href="#optional-ai-and-network">AI &amp; network</a> · <a href="https://github.com/exec-cmd/vibe.music/releases">Releases</a>
  </p>
</div>

## About

`vibe.music` is a keyboard-first terminal music player for Linux. Pick directories and playlists into one active collection, then listen with cover art, karaoke lyrics, and audio-reactive views.

- **Local listening room** — sources sync live, favorites stay pinned at the top and shuffle separately, and playback runs through `mpv` with `ffmpeg`/`ffprobe` metadata and analysis.
- **Stage views** — `v` cycles Cover, Lyrics, Wave, Spectrum, Minimal, Waterfall, Orbit, and Mirror; `V` toggles fullscreen. Native Kitty cover art falls back to true-color half-blocks, and automatically to half-blocks inside `tmux`.
- **Themes & styles** — 14 themes including Adaptive cover colors, 4 transparency modes, 4 frame styles, 4 progress bars, and a live Settings panel.
- **Direct tools & optional AI** — download from YouTube, fetch covers and lyrics, or use an installed OpenCode, Codex, or Pi CLI for chat, identification, curation, and organization.

## Screenshots

<p align="center">
  <img src="docs/img/player.png" alt="vibe.music player" width="820" />
</p>

<p align="center">
  <img src="docs/img/orbit.png" alt="vibe.music Orbit stage" width="820" />
</p>

## Install

### Linux x86_64

```sh
curl -fsSL https://raw.githubusercontent.com/exec-cmd/vibe.music/main/install.sh | sh
```

The installer downloads the latest release and `SHA256SUMS`, verifies the checksum, and installs `vibe.music` to `~/.local/bin/vibe.music`. It does not use `sudo`. Run it with `bash` or `sh`; a checked-out copy can be installed with `sh install.sh`.

**GitHub Releases:** download `vibe.music-linux-amd64.tar.gz` and `SHA256SUMS` from [Releases](https://github.com/exec-cmd/vibe.music/releases).

**Build from source** (requires Go 1.27.4+):

```sh
git clone https://github.com/exec-cmd/vibe.music.git
cd vibe.music
go build -o vibe.music ./cmd/vibe.music
./vibe.music
```

## Requirements

Local playback, scanning, and analysis need `mpv`, `ffmpeg`, and `ffprobe` on `PATH`. `yt-dlp` is needed only for YouTube downloads. Optional AI features use an installed and authenticated `opencode`, `codex`, or `pi` CLI.

## Usage

```sh
vibe.music
```

The app opens in Sources. Toggle folders and playlists with `Space` (or `A` for all), then press `Enter` to open the active collection and play. Press `?` for the full keyboard cheat sheet.

| Key | Action |
| --- | --- |
| `Space` | Toggle a source in Sources; play or pause in Player |
| `Enter` | Open the active collection and play; confirm |
| `o` | Toggle Sources and Player |
| `/` | Filter sources or tracks |
| `n` / `N` | Next / previous track |
| `←` `→` or `[` `]` | Seek 5 seconds |
| `+` / `-` | Volume ±5% |
| `f` | Pin or unpin favorite |
| `s` / `u` | Shuffle zones / restore order |
| `r` | Cycle repeat: Off, Track, Collection |
| `v` / `V` | Cycle stage view / toggle fullscreen |
| `t` / `T` | Show karaoke lyrics / fetch lyrics from LRCLIB |
| `a` | Features panel (Direct Tools + AI) |
| `,` | Settings |
| `?` | Help |
| `q` | Back or quit |
| `Ctrl+X` | Cancel active AI or download job |

## Configuration

Settings live in `~/.config/vibe.music/state.json` (or `$XDG_CONFIG_HOME/vibe.music/state.json`). Preferences, saved playlists, favorites, and the metadata cache persist there; the active collection and current track reset on every launch. The default music folder is your XDG Music directory (falling back to `~/Music`); change it in `,` → **Music Folder**.

Press `,` for Settings: theme (13 palettes plus Adaptive), transparency, surface contrast, frame style, progress bar, cover render (`Auto`, `Kitty`, `Blocks`), stage view, repeat, music folder, rescan, AI agent, and Auto AI lookup.

## Optional AI and network

Local playback, library scanning, lyrics sidecars, and cover extraction stay on your machine. Network access starts only when you run an online feature:

- **Direct tools** (`a` → Direct Tools) send the track or folder metadata needed to iTunes or Deezer for covers, LRCLIB for lyrics, or `yt-dlp` for YouTube downloads (which may also fetch a cover and LRCLIB lyrics). Existing files are not overwritten.
- **AI agents** use the selected OpenCode, Codex, or Pi CLI when it is installed and authenticated. Agent Chat, identification, curation, and organization send track, collection, or library metadata to that CLI; proposed file moves, renames, and downloads require review before they are applied.
- **Auto AI lookup** in Settings is **off by default**, including for existing users. When enabled, direct cover or lyrics lookups that are uncertain or miss send track metadata to the selected AI agent for identification before retrying the direct provider.

When moving tracks, the player moves matching cover and lyric files with the same base name. Files matched only by similar names stay in the original folder.

## License

MIT · Copyright (c) 2026 exec-cmd. See [LICENSE](LICENSE).
