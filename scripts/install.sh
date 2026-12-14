#!/usr/bin/env bash
# Installs the already-built bin/grimoire. Called by `make install`, `make link`
# and `make uninstall`; run those instead of this script.
#
#   install.sh install     copy bin/grimoire to $BINDIR (atomic replace)
#   install.sh link        symlink $BINDIR/grimoire -> <repo>/bin/grimoire
#   install.sh uninstall   remove $BINDIR/grimoire
#
# Environment:
#   BINDIR        target directory (default: $HOME/.local/bin)
#   ADD_TO_PATH   1 = add BINDIR to your shell startup file if it isn't on PATH,
#                 0 = never, empty = ask when interactive
#
# Written for the bash 3.2 that ships with macOS.
set -euo pipefail

mode="${1:-install}"
repo="$(cd "$(dirname "$0")/.." && pwd)"
src="$repo/bin/grimoire"
bindir="${BINDIR:-$HOME/.local/bin}"
dest="$bindir/grimoire"
marker="# Added by grimoire's installer"

say()  { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit 1; }

# Show $HOME as ~ in messages, and as $HOME in startup-file lines.
tilde() { case "$1" in "$HOME"/*) printf '~/%s' "${1#"$HOME"/}" ;; *) printf '%s' "$1" ;; esac; }
home_var() { case "$1" in "$HOME"/*) printf '$HOME/%s' "${1#"$HOME"/}" ;; *) printf '%s' "$1" ;; esac; }

on_path() {
	case ":$PATH:" in *":$1:"*|*":$1/:"*) return 0 ;; esac
	return 1
}

# Prints the startup file for the user's login shell, or nothing if unsupported.
rc_file() {
	case "$(basename "${SHELL:-}")" in
		zsh)  printf '%s' "${ZDOTDIR:-$HOME}/.zshrc" ;;
		bash) printf '%s' "$HOME/.bash_profile" ;;  # macOS terminals start login shells
		fish) printf '%s' "${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/grimoire.fish" ;;
	esac
}

path_line() {
	local dir
	dir="$(home_var "$1")"
	case "$(basename "${SHELL:-}")" in
		fish) printf 'fish_add_path --path "%s"' "$dir" ;;
		*)    printf 'export PATH="%s:$PATH"' "$dir" ;;
	esac
}

add_to_path() {
	local rc line
	rc="$(rc_file)"
	line="$(path_line "$bindir")"
	if [ -z "$rc" ]; then
		say "Your shell (${SHELL:-unknown}) isn't supported for automatic setup. Add $(tilde "$bindir") to PATH in its startup file."
		return
	fi
	if [ -f "$rc" ] && grep -qF "$line" "$rc"; then
		say "$(tilde "$rc") already adds $(tilde "$bindir") to PATH. Open a new terminal to pick it up."
		return
	fi
	mkdir -p "$(dirname "$rc")"
	printf '\n%s\n%s\n' "$marker" "$line" >>"$rc"
	say "Added $(tilde "$bindir") to PATH in $(tilde "$rc"). Open a new terminal, or run:"
	say "  source $(tilde "$rc")"
}

check_path() {
	if on_path "$bindir"; then
		local found
		found="$(command -v grimoire || true)"
		if [ -n "$found" ] && [ "$found" != "$dest" ]; then
			warn "$(tilde "$found") comes first on PATH and shadows $(tilde "$dest")."
		fi
		return
	fi
	say ""
	local rc
	rc="$(rc_file)"
	if [ -n "$rc" ] && [ -f "$rc" ] && grep -qF "$(path_line "$bindir")" "$rc"; then
		say "$(tilde "$rc") adds $(tilde "$bindir") to PATH, but this shell hasn't loaded it yet. Open a new terminal."
		return
	fi
	say "$(tilde "$bindir") is not on your PATH."
	case "${ADD_TO_PATH:-}" in
		1|y|yes|true) add_to_path; return ;;
		0|n|no|false) ;;
		*)
			if [ -t 0 ] && [ -n "$(rc_file)" ]; then
				printf 'Add it to %s? [y/N] ' "$(tilde "$(rc_file)")"
				local answer=""
				read -r answer || true
				case "$answer" in [yY]|[yY][eE][sS]) add_to_path; return ;; esac
			fi
			;;
	esac
	say "To add it later: make path   (or add this to your shell startup file: $(path_line "$bindir"))"
}

require_build() {
	[ -x "$src" ] || die "$(tilde "$src") not found. Run 'make build' first."
}

# Refuse to replace something that isn't a grimoire install of ours.
check_dest() {
	if [ -d "$dest" ] && [ ! -L "$dest" ]; then
		die "$(tilde "$dest") is a directory."
	fi
}

case "$mode" in
	install)
		require_build
		check_dest
		mkdir -p "$bindir"
		# Copy to a temp file, then rename: a running grimoire (and macOS's code
		# signature cache) keeps the old inode instead of seeing a half-written file.
		tmp="$(mktemp "$bindir/.grimoire.XXXXXX")"
		trap 'rm -f "$tmp"' EXIT
		cp "$src" "$tmp"
		chmod 0755 "$tmp"
		mv -f "$tmp" "$dest"
		trap - EXIT
		say "Installed $("$dest" --version) to $(tilde "$dest")"
		check_path
		;;
	link)
		require_build
		check_dest
		mkdir -p "$bindir"
		ln -sfn "$src" "$dest"
		say "Linked $(tilde "$dest") -> $(tilde "$src") (each 'make build' updates it)"
		say "Sessions' hooks call $(tilde "$src") directly, so don't delete bin/ while sessions run."
		check_path
		;;
	path)
		if on_path "$bindir"; then
			say "$(tilde "$bindir") is already on your PATH."
		else
			add_to_path
		fi
		;;
	uninstall)
		if [ -e "$dest" ] || [ -L "$dest" ]; then
			check_dest
			rm -f "$dest"
			say "Removed $(tilde "$dest")"
			rc="$(rc_file)"
			if [ -n "$rc" ] && [ -f "$rc" ] && grep -qF "$marker" "$rc"; then
				say "The PATH line in $(tilde "$rc") (after \"$marker\") was left in place; remove it by hand if you no longer need it."
			fi
		else
			say "Nothing to remove at $(tilde "$dest")"
		fi
		;;
	*)
		die "unknown mode '$mode' (expected install, link, path or uninstall)"
		;;
esac
