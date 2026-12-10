#!/bin/sh
# Install mitt onto your PATH.
#
#   ./install.sh                   install into ~/.local/bin
#   ./install.sh /usr/local/bin    install into another folder
#   ./install.sh --download        use a prebuilt release, even with Go installed
#   ./install.sh --uninstall [dir] remove mitt
#
# In a checkout with Go installed, mitt is built from source and linked, so a
# later `go build` in src/ (or `git pull && ./install.sh`) updates it.
# Otherwise (no Go, or run as `curl -fsSL .../install.sh | sh`) the latest
# release for your system is downloaded and checked against its checksum.
set -eu

releases="${MITT_RELEASES:-https://github.com/HaydenA0/Mitt-Git-/releases/latest/download}"
here=$(cd "$(dirname "$0")" && pwd)
binary="$here/src/mitt"
dir="$HOME/.local/bin"
uninstall=false
download=false

say() { printf '%s\n' "$*"; }
fail() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

for arg in "$@"; do
	case "$arg" in
	--uninstall) uninstall=true ;;
	--download) download=true ;;
	-h | --help) sed -n '2,12s/^# \{0,1\}//p' "$0"; exit 0 ;;
	-*) fail "unknown option $arg (see ./install.sh --help)" ;;
	*) dir=$arg ;;
	esac
done
target="$dir/mitt"

# is_ours: the target is this installer's mitt: a link to this checkout's
# build, or a downloaded mitt.
is_ours() {
	if [ -L "$target" ] && [ "$(readlink "$target")" = "$binary" ]; then
		return 0
	fi
	[ -f "$target" ] && [ -x "$target" ] && "$target" version 2>/dev/null | grep -q '^mitt '
}

if $uninstall; then
	if is_ours; then
		rm "$target"
		say "removed $target"
	elif [ -e "$target" ] || [ -L "$target" ]; then
		fail "$target isn't mitt, so it's left alone"
	else
		say "mitt isn't installed in $dir"
	fi
	exit 0
fi

if [ -e "$target" ] || [ -L "$target" ]; then
	is_ours || fail "$target already exists and isn't mitt: remove it, or install somewhere else (./install.sh <folder>)"
fi
existed=false
[ -e "$target" ] && existed=true

# Build from source when this is a checkout with Go, else download.
if ! $download && { [ ! -f "$here/src/go.mod" ] || ! command -v go >/dev/null 2>&1; }; then
	download=true
	[ -f "$here/src/go.mod" ] && say "Go isn't installed, so installing a prebuilt release instead."
fi

mkdir -p "$dir"
if $download; then
	case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "there's no prebuilt mitt for $(uname -s): build it from source with Go (https://go.dev/dl/)" ;;
	esac
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "there's no prebuilt mitt for $(uname -m) processors: build it from source with Go (https://go.dev/dl/)" ;;
	esac
	name="mitt_${os}_${arch}"

	fetch() { # fetch <url> <file>
		if command -v curl >/dev/null 2>&1; then
			curl -fsSL "$1" -o "$2"
		elif command -v wget >/dev/null 2>&1; then
			wget -qO "$2" "$1"
		else
			fail "curl or wget is needed to download mitt"
		fi
	}
	sha256() {
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum "$1" | cut -d' ' -f1
		else
			shasum -a 256 "$1" | cut -d' ' -f1 # macOS
		fi
	}

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	say "downloading $name…"
	fetch "$releases/$name.tar.gz" "$tmp/$name.tar.gz" || fail "couldn't download $releases/$name.tar.gz"
	fetch "$releases/checksums.txt" "$tmp/checksums.txt" || fail "couldn't download the checksums"
	want=$(awk -v f="$name.tar.gz" '$2 == f { print $1 }' "$tmp/checksums.txt")
	[ -n "$want" ] || fail "the release has no checksum for $name.tar.gz"
	[ "$(sha256 "$tmp/$name.tar.gz")" = "$want" ] || fail "the download doesn't match its checksum, so it wasn't installed"
	tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
	cp "$tmp/$name/mitt" "$target.new"
	chmod 755 "$target.new"
	mv -f "$target.new" "$target"
else
	say "building mitt…"
	(cd "$here/src" && go build -o mitt .) || fail "the build failed (mitt needs Go 1.27 or newer)"
	if ! { [ -L "$target" ] && [ "$(readlink "$target")" = "$binary" ]; }; then
		rm -f "$target"
		ln -s "$binary" "$target"
	fi
fi
if ! "$target" version >/dev/null 2>&1; then
	$download && rm -f "$target" # don't leave a copy that doesn't run
	fail "the installed mitt doesn't run"
fi
if $existed; then
	say "updated $target ($("$target" version))"
else
	say "installed $target ($("$target" version))"
fi

# mitt used to be called sg: remove an old sg link to this checkout.
legacy="$dir/sg"
if [ -L "$legacy" ] && [ "$(readlink "$legacy")" = "$here/src/sg" ]; then
	rm "$legacy"
	rm -f "$here/src/sg"
	say "removed the old sg command (sg is now mitt)"
fi

# Hints.
if ! command -v git >/dev/null 2>&1; then
	say "" && say "note: mitt needs git 2.40 or newer, and git isn't installed."
else
	version=$(git --version | sed 's/^[^0-9]*\([0-9][0-9]*\.[0-9][0-9]*\).*/\1/')
	major=${version%%.*}
	minor=${version#*.}
	if [ "$major" -lt 2 ] || { [ "$major" -eq 2 ] && [ "$minor" -lt 40 ]; }; then
		say "" && say "note: mitt needs git 2.40 or newer, but your git is $version."
		[ "$(uname -s)" = Darwin ] && say "  On macOS: brew install git (Apple's git is too old), then open a new terminal."
	fi
fi
case ":$PATH:" in
*":$dir:"*) ;;
*) say "" && say "note: $dir isn't on your PATH. Add this to your shell config:" && say "  export PATH=\"$dir:\$PATH\"" ;;
esac
command -v fzf >/dev/null 2>&1 || say "note: fzf isn't installed, so Tab pickers won't work (everything else does): https://github.com/junegunn/fzf"
case "${SHELL:-}" in
*zsh)
	zshrc="${ZDOTDIR:-$HOME}/.zshrc"
	if grep -q 'sg completion zsh' "$zshrc" 2>/dev/null; then
		say "" && say "sg is now mitt: in $zshrc, replace the sg completion line with:"
		say "  command -v mitt >/dev/null && source <(mitt completion zsh)"
	elif ! grep -q 'mitt completion zsh' "$zshrc" 2>/dev/null; then
		say "" && say "For Tab completion, add this at the end of $zshrc:"
		say "  command -v mitt >/dev/null && source <(mitt completion zsh)"
	fi
	;;
esac
say "" && say "done: run mitt in any git repo."
