#!/bin/bash
set -euo pipefail

readonly BLOCK_START="# >>> claude-remote-control >>>"
readonly BLOCK_END="# <<< claude-remote-control <<<"
readonly PROGRAMS="claude-remote-control ai_hooks"

INSTALL_DIR="${CLAUDE_REMOTE_HOME:-$HOME/.claude-remote-control}"
BIN_DIR="$INSTALL_DIR/bin"
STATE_FILE="$INSTALL_DIR/installed-by-script.txt"
ZSHRC="${ZDOTDIR:-$HOME}/.zshrc"
REMOVE_TOOLS=0

usage() {
	cat <<EOF
Remove claude-remote-control from this Mac.

  ./uninstall.sh                 remove the programs, the claude() function and the Claude hooks
  ./uninstall.sh --remove-tools  also remove the Homebrew tools and the whisper model that install.sh added

Tools that were already on this Mac before install.sh ran are never removed.
Your Claude chats and their history are not touched.
EOF
}

say() {
	printf '==> %s\n' "$*"
}

done_step() {
	printf '    ok: %s\n' "$*"
}

warn() {
	printf 'warning: %s\n' "$*" >&2
}

fail() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

parse_arguments() {
	while [[ $# -gt 0 ]]; do
		case "$1" in
		-h | --help)
			usage
			exit 0
			;;
		--remove-tools)
			REMOVE_TOOLS=1
			shift
			;;
		*)
			fail "unknown option $1 (see --help)"
			;;
		esac
	done
}

require_normal_user() {
	if [[ "$(id -u)" == "0" ]]; then
		fail "Run uninstall.sh as yourself, without sudo."
	fi
}

resolved_zshrc() {
	local path="$ZSHRC"
	local link
	local hops=0
	while [[ -L "$path" ]]; do
		hops=$((hops + 1))
		[[ $hops -le 20 ]] || fail "$ZSHRC is a symlink loop"
		link="$(readlink "$path")"
		if [[ "$link" == /* ]]; then
			path="$link"
		else
			path="$(dirname "$path")/$link"
		fi
	done
	printf '%s\n' "$path"
}

count_lines() {
	local count
	count="$(grep -cxF -- "$1" "$2" || true)"
	printf '%s\n' "${count:-0}"
}

remove_claude_hooks() {
	say "Removing the Claude hooks"
	if [[ -x "$BIN_DIR/ai_hooks" ]]; then
		"$BIN_DIR/ai_hooks" uninstall-settings | sed 's/^/    ok: /'
	else
		warn "$BIN_DIR/ai_hooks is missing, so the hooks in ~/.claude/settings.json were left as they are"
	fi
}

remove_shell_function() {
	say "Removing the claude() function from $ZSHRC"
	local zshrc
	zshrc="$(resolved_zshrc)"
	if [[ ! -f "$zshrc" ]] || [[ "$(count_lines "$BLOCK_START" "$zshrc")" == "0" ]]; then
		done_step "nothing to remove"
		return
	fi
	if [[ "$(count_lines "$BLOCK_START" "$zshrc")" != "$(count_lines "$BLOCK_END" "$zshrc")" ]]; then
		fail "$ZSHRC has a \"$BLOCK_START\" line without its matching end line. Fix it by hand, then run uninstall.sh again."
	fi
	local mode pending backup
	mode="$(stat -f %Lp "$zshrc")"
	pending="$(mktemp "$zshrc.pending.XXXXXX")"
	awk -v start="$BLOCK_START" -v end="$BLOCK_END" '
		!skipping && $0 == start { skipping = 1; next }
		skipping && $0 == end { skipping = 0; next }
		!skipping { print }
	' "$zshrc" >"$pending"
	chmod "$mode" "$pending"
	backup="$zshrc.before-claude-remote-control-uninstall-$(date +%Y%m%d-%H%M%S)"
	cp -p -- "$zshrc" "$backup"
	chmod 600 "$backup"
	mv -f -- "$pending" "$zshrc"
	done_step "removed (old file backed up to $backup)"
}

remove_tools() {
	[[ -f "$STATE_FILE" ]] || return 0
	local kind value
	if [[ "$REMOVE_TOOLS" != "1" ]]; then
		if grep -q '^formula ' "$STATE_FILE"; then
			say "Keeping the Homebrew tools install.sh added: $(awk '$1 == "formula" {printf "%s ", $2}' "$STATE_FILE")(run with --remove-tools to remove them)"
		fi
		return 0
	fi
	say "Removing the tools install.sh added"
	while read -r kind value; do
		case "$kind" in
		formula)
			if command -v brew >/dev/null 2>&1 && brew list --formula "$value" >/dev/null 2>&1; then
				brew uninstall "$value"
				done_step "$value removed"
			fi
			;;
		model)
			if [[ -f "$value" ]]; then
				rm -f -- "$value"
				rmdir "$(dirname "$value")" 2>/dev/null || true
				done_step "removed the whisper model $value"
			fi
			;;
		esac
	done <"$STATE_FILE"
}

remove_programs() {
	say "Removing the programs"
	local program
	for program in $PROGRAMS; do
		rm -f -- "$BIN_DIR/$program"
	done
	rm -f -- "$STATE_FILE"
	rmdir "$BIN_DIR" 2>/dev/null || true
	rmdir "$INSTALL_DIR" 2>/dev/null || true
	if [[ -d "$INSTALL_DIR" ]]; then
		warn "$INSTALL_DIR still holds other files, so it was kept"
	else
		done_step "removed $INSTALL_DIR"
	fi
}

main() {
	parse_arguments "$@"
	require_normal_user
	remove_claude_hooks
	remove_shell_function
	remove_tools
	remove_programs
	say "Done. Open a new terminal tab so the claude() function is gone there too."
}

main "$@"
