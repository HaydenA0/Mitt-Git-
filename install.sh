#!/bin/sh
# Install mitt from source: build it and link it onto your PATH.
#
#   ./install.sh                   build, and link mitt into ~/.local/bin
#   ./install.sh /usr/local/bin    link it into another folder instead
#   ./install.sh --uninstall [dir] remove the link
#
# Because mitt is linked rather than copied, a later `go build` in src/ (or
# running this again after `git pull`) updates the mitt you run.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
binary="$here/src/mitt"
dir="$HOME/.local/bin"
uninstall=false

say() { printf '%s\n' "$*"; }
fail() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

for arg in "$@"; do
	case "$arg" in
	--uninstall) uninstall=true ;;
	-h | --help) sed -n '2,10s/^# \{0,1\}//p' "$0"; exit 0 ;;
	-*) fail "unknown option $arg (see ./install.sh --help)" ;;
	*) dir=$arg ;;
	esac
done
target="$dir/mitt"

# is_ours: the target is a link to this checkout's mitt.
is_ours() { [ -L "$target" ] && [ "$(readlink "$target")" = "$binary" ]; }

if $uninstall; then
	if is_ours; then
		rm "$target"
		say "removed $target"
	elif [ -e "$target" ] || [ -L "$target" ]; then
		fail "$target isn't a link to this mitt, so it's left alone"
	else
		say "mitt isn't installed in $dir"
	fi
	exit 0
fi

# Requirements.
command -v git >/dev/null 2>&1 || fail "git is needed (2.40 or newer)"
version=$(git --version | sed 's/^[^0-9]*\([0-9][0-9]*\.[0-9][0-9]*\).*/\1/')
major=${version%%.*}
minor=${version#*.}
if [ "$major" -lt 2 ] || { [ "$major" -eq 2 ] && [ "$minor" -lt 40 ]; }; then
	fail "mitt needs git 2.40 or newer, you have $version"
fi
command -v go >/dev/null 2>&1 || fail "Go is needed to build mitt (1.27 or newer): https://go.dev/dl/"

if [ -e "$target" ] || [ -L "$target" ]; then
	is_ours || fail "$target already exists and isn't this mitt: remove it, or install somewhere else (./install.sh <folder>)"
fi

# Build.
say "building mitt…"
(cd "$here/src" && go build -o mitt .) || fail "the build failed (mitt needs Go 1.27 or newer)"

# Link.
mkdir -p "$dir"
if is_ours; then
	say "updated $target"
else
	ln -s "$binary" "$target"
	say "installed $target -> $binary"
fi
"$target" help >/dev/null 2>&1 || fail "the installed mitt doesn't run"

# mitt used to be called sg: remove an old sg link to this checkout.
legacy="$dir/sg"
if [ -L "$legacy" ] && [ "$(readlink "$legacy")" = "$here/src/sg" ]; then
	rm "$legacy"
	rm -f "$here/src/sg"
	say "removed the old sg command (sg is now mitt)"
fi

# Hints.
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
say "" && say "done: run mitt in any git repo. To update later: git pull && ./install.sh"
