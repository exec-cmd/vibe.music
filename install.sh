#!/bin/sh
# Install the latest vibe.music Linux amd64 release to ~/.local/bin.
set -eu

REPO="exec-cmd/vibe.music"
REPO_URL="https://github.com/$REPO"
API_URL="https://api.github.com/repos/$REPO/releases/latest"
ASSET="vibe.music-linux-amd64.tar.gz"

err() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

need_cmd() {
	if ! command -v "$1" >/dev/null 2>&1; then
		err "required command '$1' not found"
	fi
}

download() {
	url=$1
	out=$2
	if ! curl -fsSL "$url" -o "$out"; then
		err "failed to download $url"
	fi
}

verify_checksum() {
	sums_file=$1
	asset_file=$2
	asset_name=$3

	if ! expected=$(awk -v name="$asset_name" '
		($2 == name || $2 == ("*" name)) { print tolower($1); exit }
	' "$sums_file"); then
		err "could not read SHA256SUMS"
	fi
	case "$expected" in
	"" | *[!0-9a-f]*)
		err "missing or invalid SHA256 entry for $asset_name"
		;;
	esac
	if [ "${#expected}" -ne 64 ]; then
		err "missing or invalid SHA256 entry for $asset_name"
	fi

	if ! actual=$(sha256sum "$asset_file" | awk '{ print tolower($1) }'); then
		err "could not compute SHA256 for $asset_name"
	fi
	if [ "$actual" != "$expected" ]; then
		err "SHA256 mismatch for $asset_name (expected $expected, got $actual)"
	fi
	printf 'Verified SHA256 checksum for %s\n' "$asset_name"
}

validate_archive() {
	archive=$1
	listing=$2

	if ! tar -tzf "$archive" >"$listing" 2>/dev/null; then
		err "invalid release archive: $archive"
	fi
	found=0
	while IFS= read -r member; do
		case "$member" in
		vibe.music) found=1 ;;
		LICENSE) ;;
		*) err "unexpected archive member: $member" ;;
		esac
	done <"$listing"
	if [ "$found" -ne 1 ]; then
		err "archive does not contain vibe.music"
	fi
}

tmp=""
staged=""
cleanup() {
	if [ -n "${staged:-}" ]; then
		rm -f "$staged"
	fi
	if [ -n "${tmp:-}" ]; then
		rm -rf "$tmp"
	fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if [ -n "${VIBE_MUSIC_INSTALL_DIR:-}" ]; then
	install_dir=$VIBE_MUSIC_INSTALL_DIR
else
	[ -n "${HOME:-}" ] || err "HOME is not set"
	install_dir="$HOME/.local/bin"
fi

need_cmd uname
os=$(uname -s)
arch=$(uname -m)
if [ "$os" != "Linux" ]; then
	err "vibe.music prebuilt releases require Linux (detected: $os)"
fi
case "$arch" in
x86_64 | amd64) ;;
*) err "vibe.music prebuilt releases require Linux x86_64 (detected: $arch)" ;;
esac

for cmd in curl tar sha256sum mktemp awk sed mkdir cp chmod mv rm; do
	need_cmd "$cmd"
done

tmp=$(mktemp -d "${TMPDIR:-/tmp}/vibe.music.XXXXXX") || err "could not create temporary directory"

download "$API_URL" "$tmp/release.json"
tag=$(sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' "$tmp/release.json")
if [ -z "$tag" ]; then
	err "could not determine latest GitHub Release tag (check $REPO_URL/releases)"
fi
case "$tag" in
*[!A-Za-z0-9._-]*) err "invalid release tag: $tag" ;;
esac

base_url="$REPO_URL/releases/download/$tag"
asset_file="$tmp/$ASSET"
sums_file="$tmp/SHA256SUMS"

printf 'Downloading vibe.music %s (%s)...\n' "$tag" "$ASSET"
download "$base_url/SHA256SUMS" "$sums_file"
download "$base_url/$ASSET" "$asset_file"
verify_checksum "$sums_file" "$asset_file" "$ASSET"
validate_archive "$asset_file" "$tmp/members"

extract_dir="$tmp/extract"
mkdir "$extract_dir"
if ! tar -xzf "$asset_file" -C "$extract_dir" vibe.music; then
	err "could not extract vibe.music from $ASSET"
fi
if [ -L "$extract_dir/vibe.music" ] || [ ! -f "$extract_dir/vibe.music" ]; then
	err "extracted vibe.music is not a regular file"
fi

mkdir -p "$install_dir" || err "could not create $install_dir"
staged=$(mktemp "$install_dir/.vibe.music.XXXXXX") || err "could not create temporary file in $install_dir"
if ! cp "$extract_dir/vibe.music" "$staged"; then
	err "could not stage vibe.music in $install_dir"
fi
if ! chmod 755 "$staged"; then
	err "could not make staged vibe.music executable"
fi
if ! mv -f "$staged" "$install_dir/vibe.music"; then
	err "could not install vibe.music to $install_dir"
fi
staged=""

printf 'Installed vibe.music %s to %s/vibe.music\n' "$tag" "$install_dir"
case ":${PATH:-}:" in
*":$install_dir:"*) ;;
*)
	printf '\nNote: %s is not in your PATH.\n' "$install_dir"
	printf 'Add this line to your shell profile:\n'
	printf '  export PATH="%s:$PATH"\n' "$install_dir"
	;;
esac
