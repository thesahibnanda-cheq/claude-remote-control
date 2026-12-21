#!/bin/bash
set -euo pipefail

readonly REPOSITORY="thesahibnanda-cheq/claude-remote-control"
readonly REPOSITORY_OWNER="${REPOSITORY%%/*}"
readonly ARCHIVE_NAME="claude-remote-control-darwin-arm64.tar.gz"
readonly CHECKSUMS_NAME="SHA256SUMS"
readonly PROGRAMS="claude-remote-control ai_hooks"
readonly MODEL_URL="https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.en.bin"
readonly MODEL_SHA256="a03779c86df3323075f5e796cb2ce5029f00ec8869eee3fdfb897afe36c6d002"
readonly DEFAULT_MODEL_PATH="$HOME/whisper/models/ggml-base.en.bin"
readonly BLOCK_START="# >>> claude-remote-control >>>"
readonly BLOCK_END="# <<< claude-remote-control <<<"
readonly OLD_BLOCK_START="# >>> ai_hooks claude --oldSession >>>"
readonly OLD_BLOCK_END="# <<< ai_hooks claude --oldSession <<<"
readonly ONLY_APPLE_SILICON="claude-remote-control only works on Apple Silicon (M-chip) Macs running macOS."
readonly VERSION_PATTERN='^v[0-9]+\.[0-9]+\.[0-9]+$'
readonly UNKNOWN_VERSION="unknown"

INSTALL_DIR="${CLAUDE_REMOTE_HOME:-$HOME/.claude-remote-control}"
BIN_DIR="$INSTALL_DIR/bin"
STATE_FILE="$INSTALL_DIR/installed-by-script.txt"
ZSHRC="${ZDOTDIR:-$HOME}/.zshrc"
VERSION=""
DOWNLOAD_TAG=""
FROM_DIR=""
WORK_DIR=""

usage() {
	cat <<EOF
Install claude-remote-control on this Mac.

  ./install.sh                   install the latest release
  ./install.sh --version v1.2.3  install one release
  ./install.sh --from-dir DIR    install from a folder holding $ARCHIVE_NAME and $CHECKSUMS_NAME

Installs tmux, cloudflared, whisper.cpp and ffmpeg with Homebrew when they are missing,
the whisper model, both programs into $BIN_DIR,
the claude() function in $ZSHRC and the Claude hooks in ~/.claude/settings.json.
Never uses sudo. Running it again is safe: it updates to the latest release, or does nothing if you have it.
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

cleanup() {
	if [[ -n "$WORK_DIR" && -d "$WORK_DIR" ]]; then
		rm -rf -- "$WORK_DIR"
	fi
}

parse_arguments() {
	while [[ $# -gt 0 ]]; do
		case "$1" in
		-h | --help)
			usage
			exit 0
			;;
		--version)
			[[ $# -ge 2 && "$2" =~ $VERSION_PATTERN ]] || fail "--version needs a release tag, for example v1.0.0"
			VERSION="$2"
			shift 2
			;;
		--from-dir)
			[[ $# -ge 2 && -d "$2" ]] || fail "--from-dir needs an existing folder"
			FROM_DIR="$(cd "$2" && pwd)"
			shift 2
			;;
		*)
			fail "unknown option $1 (see --help)"
			;;
		esac
	done
	if [[ -n "$VERSION" && -n "$FROM_DIR" ]]; then
		fail "use either --version or --from-dir, not both"
	fi
}

require_apple_silicon() {
	say "Checking this Mac"
	if [[ "$(uname -s)" != "Darwin" ]]; then
		fail "$ONLY_APPLE_SILICON"
	fi
	if [[ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" != "1" ]]; then
		fail "$ONLY_APPLE_SILICON"
	fi
	if [[ "$(uname -m)" != "arm64" ]]; then
		fail "This terminal runs under Rosetta. Open a terminal that is not set to \"Open using Rosetta\" and run install.sh again."
	fi
	done_step "Apple Silicon Mac running macOS"
}

require_normal_user() {
	if [[ "$(id -u)" == "0" ]]; then
		fail "Run install.sh as yourself, without sudo. It installs everything into your home folder."
	fi
}

find_brew() {
	local brew=""
	if command -v brew >/dev/null 2>&1; then
		brew="$(command -v brew)"
	elif [[ -x "${HOMEBREW_PREFIX:-/opt/homebrew}/bin/brew" ]]; then
		brew="${HOMEBREW_PREFIX:-/opt/homebrew}/bin/brew"
	else
		fail "Homebrew is needed and is not installed. Installing Homebrew asks for your Mac password once, which this script never does, so install it yourself first:
  /bin/bash -c \"\$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)\"
Then run install.sh again."
	fi
	eval "$("$brew" shellenv)"
}

remember() {
	mkdir -p "$INSTALL_DIR"
	touch "$STATE_FILE"
	if ! grep -qxF -- "$1" "$STATE_FILE"; then
		printf '%s\n' "$1" >>"$STATE_FILE"
	fi
}

install_tool() {
	local command_name="$1"
	local formula="$2"
	if command -v "$command_name" >/dev/null 2>&1; then
		done_step "$formula is already installed"
		return
	fi
	say "Installing $formula with Homebrew"
	brew install "$formula"
	command -v "$command_name" >/dev/null 2>&1 || fail "$formula was installed but $command_name is still not found"
	remember "formula $formula"
	done_step "$formula installed"
}

install_tools() {
	say "Checking tools"
	install_tool tmux tmux
	install_tool cloudflared cloudflared
	install_tool whisper-server whisper.cpp
	install_tool ffmpeg ffmpeg
}

sha256_of() {
	shasum -a 256 "$1" | awk '{print $1}'
}

install_model() {
	say "Checking the whisper model"
	if [[ -n "${CLAUDE_REMOTE_WHISPER_MODEL:-}" ]]; then
		if [[ -f "$CLAUDE_REMOTE_WHISPER_MODEL" ]]; then
			done_step "using CLAUDE_REMOTE_WHISPER_MODEL ($CLAUDE_REMOTE_WHISPER_MODEL)"
		else
			warn "CLAUDE_REMOTE_WHISPER_MODEL points to $CLAUDE_REMOTE_WHISPER_MODEL, which does not exist. Voice input stays off until it does."
		fi
		return
	fi
	if [[ -f "$DEFAULT_MODEL_PATH" ]]; then
		done_step "model already at $DEFAULT_MODEL_PATH"
		return
	fi
	say "Downloading the whisper model (about 150 MB)"
	mkdir -p "$(dirname "$DEFAULT_MODEL_PATH")"
	local pending="$DEFAULT_MODEL_PATH.download"
	rm -f -- "$pending"
	if ! curl -fL --retry 3 --progress-bar -o "$pending" "$MODEL_URL"; then
		rm -f -- "$pending"
		fail "could not download the whisper model from $MODEL_URL"
	fi
	if [[ "$(sha256_of "$pending")" != "$MODEL_SHA256" ]]; then
		rm -f -- "$pending"
		fail "the downloaded whisper model has the wrong checksum, so it was deleted. Run install.sh again."
	fi
	mv -f -- "$pending" "$DEFAULT_MODEL_PATH"
	remember "model $DEFAULT_MODEL_PATH"
	done_step "model saved to $DEFAULT_MODEL_PATH"
}

download_with_gh() {
	local target="$1"
	local log="$WORK_DIR/gh.log"
	command -v gh >/dev/null 2>&1 || return 1
	if [[ -n "$DOWNLOAD_TAG" ]]; then
		set -- release download "$DOWNLOAD_TAG"
	else
		set -- release download
	fi
	set -- "$@" --repo "$REPOSITORY" --pattern "$ARCHIVE_NAME" --pattern "$CHECKSUMS_NAME" --dir "$target" --clobber
	if gh "$@" >"$log" 2>&1; then
		return 0
	fi
	local token=""
	token="$(gh auth token --hostname github.com --user "$REPOSITORY_OWNER" 2>/dev/null || true)"
	if [[ -n "$token" ]] && GH_TOKEN="$token" gh "$@" >>"$log" 2>&1; then
		return 0
	fi
	return 1
}

download_with_curl() {
	local target="$1"
	local base="https://github.com/$REPOSITORY/releases/latest/download"
	if [[ -n "$DOWNLOAD_TAG" ]]; then
		base="https://github.com/$REPOSITORY/releases/download/$DOWNLOAD_TAG"
	fi
	curl -fsSL --retry 3 -o "$target/$ARCHIVE_NAME" "$base/$ARCHIVE_NAME" 2>/dev/null &&
		curl -fsSL --retry 3 -o "$target/$CHECKSUMS_NAME" "$base/$CHECKSUMS_NAME" 2>/dev/null
}

download_release() {
	local target="$1"
	if [[ -n "$FROM_DIR" ]]; then
		say "Using the release files in $FROM_DIR"
		cp -- "$FROM_DIR/$ARCHIVE_NAME" "$FROM_DIR/$CHECKSUMS_NAME" "$target/" 2>/dev/null ||
			fail "$FROM_DIR must hold $ARCHIVE_NAME and $CHECKSUMS_NAME"
		return
	fi
	say "Downloading ${DOWNLOAD_TAG:-the latest release} from $REPOSITORY"
	if download_with_curl "$target" || download_with_gh "$target"; then
		return
	fi
	if [[ -s "$WORK_DIR/gh.log" ]]; then
		sed 's/^/    gh: /' "$WORK_DIR/gh.log" >&2
	fi
	fail "could not download the release from https://github.com/$REPOSITORY/releases. Check your internet connection and that a release exists, then run install.sh again."
}

verify_and_extract() {
	local downloads="$1"
	local extracted="$2"
	local expected actual members
	expected="$(awk -v name="$ARCHIVE_NAME" '$2 == name || $2 == "*" name {print $1; exit}' "$downloads/$CHECKSUMS_NAME")"
	[[ -n "$expected" ]] || fail "$CHECKSUMS_NAME has no line for $ARCHIVE_NAME"
	actual="$(sha256_of "$downloads/$ARCHIVE_NAME")"
	[[ "$actual" == "$expected" ]] || fail "$ARCHIVE_NAME does not match its checksum, so nothing was installed"
	done_step "checksum verified"
	members="$(tar -tzf "$downloads/$ARCHIVE_NAME" | sort | tr '\n' ' ')"
	[[ "$members" == "ai_hooks claude-remote-control " ]] || fail "$ARCHIVE_NAME holds unexpected files ($members), so nothing was installed"
	tar -xzf "$downloads/$ARCHIVE_NAME" -C "$extracted"
	local program
	for program in $PROGRAMS; do
		[[ -f "$extracted/$program" && ! -L "$extracted/$program" ]] || fail "$program is missing from $ARCHIVE_NAME"
	done
}

installed_version() {
	[[ -e "$BIN_DIR/claude-remote-control" ]] || return 0
	local output
	output="$("$BIN_DIR/claude-remote-control" --version 2>/dev/null || true)"
	case "$output" in
	"claude-remote-control "?*) printf '%s\n' "${output#claude-remote-control }" ;;
	*) printf '%s\n' "$UNKNOWN_VERSION" ;;
	esac
}

latest_release() {
	local tag=""
	local url
	url="$(curl -fsSLI --retry 2 -o /dev/null -w '%{url_effective}' "https://github.com/$REPOSITORY/releases/latest" 2>/dev/null || true)"
	case "$url" in
	*/releases/tag/*) tag="${url##*/}" ;;
	esac
	if [[ ! "$tag" =~ $VERSION_PATTERN ]] && command -v gh >/dev/null 2>&1; then
		tag="$(gh release view --repo "$REPOSITORY" --json tagName --jq .tagName 2>/dev/null || true)"
	fi
	if [[ "$tag" =~ $VERSION_PATTERN ]]; then
		printf '%s\n' "$tag"
	fi
}

report_install() {
	local before="$1"
	local after="$2"
	if [[ -z "$before" ]]; then
		done_step "Installed claude-remote-control $after"
	elif [[ "$before" == "$UNKNOWN_VERSION" ]]; then
		done_step "Updated claude-remote-control from an older version to $after"
	elif [[ "$before" == "$after" ]]; then
		done_step "Reinstalled claude-remote-control $after"
	else
		done_step "Updated claude-remote-control from $before to $after"
	fi
	if [[ -n "$before" && "$before" != "$after" ]] && pgrep -x claude-remote-control >/dev/null 2>&1; then
		warn "Remote control is running the old version. Stop it with Ctrl+C and start it again to use $after."
	fi
}

install_programs() {
	say "Checking claude-remote-control"
	local before
	before="$(installed_version)"
	if [[ -n "$VERSION" ]]; then
		DOWNLOAD_TAG="$VERSION"
	elif [[ -z "$FROM_DIR" ]]; then
		DOWNLOAD_TAG="$(latest_release)"
	fi
	if [[ -n "$DOWNLOAD_TAG" && "$before" == "$DOWNLOAD_TAG" ]]; then
		if [[ -n "$VERSION" ]]; then
			done_step "$DOWNLOAD_TAG is already installed"
		else
			done_step "$DOWNLOAD_TAG is already the latest release"
		fi
		return
	fi
	local downloads="$WORK_DIR/downloads"
	local extracted="$WORK_DIR/extracted"
	mkdir -p "$downloads" "$extracted"
	download_release "$downloads"
	verify_and_extract "$downloads" "$extracted"
	mkdir -p "$BIN_DIR"
	local program
	for program in $PROGRAMS; do
		cp -- "$extracted/$program" "$BIN_DIR/.$program.new"
		chmod 755 "$BIN_DIR/.$program.new"
		mv -f -- "$BIN_DIR/.$program.new" "$BIN_DIR/$program"
	done
	"$BIN_DIR/claude-remote-control" --help >/dev/null || fail "the installed claude-remote-control does not start"
	"$BIN_DIR/ai_hooks" -h >/dev/null 2>&1 || fail "the installed ai_hooks does not start"
	done_step "programs installed in $BIN_DIR"
	report_install "$before" "$(installed_version)"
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

check_zshrc() {
	local zshrc="$1"
	[[ -f "$zshrc" ]] || return 0
	local start end
	for start in "$BLOCK_START" "$OLD_BLOCK_START"; do
		if [[ "$start" == "$BLOCK_START" ]]; then end="$BLOCK_END"; else end="$OLD_BLOCK_END"; fi
		if [[ "$(count_lines "$start" "$zshrc")" != "$(count_lines "$end" "$zshrc")" ]]; then
			fail "$ZSHRC has a \"$start\" line without its matching end line. Fix it by hand, then run install.sh again."
		fi
	done
	local others
	others="$(without_blocks "$zshrc" | grep -nE '^[[:space:]]*(function[[:space:]]+claude([[:space:]]*\(\))?|claude[[:space:]]*\(\))[[:space:]]*(\{.*)?$' || true)"
	if [[ -n "$others" ]]; then
		fail "$ZSHRC already defines its own claude() function outside the install block:
$others
A second definition would replace this one. Remove it, then run install.sh again."
	fi
}

without_blocks() {
	awk -v s1="$BLOCK_START" -v e1="$BLOCK_END" -v s2="$OLD_BLOCK_START" -v e2="$OLD_BLOCK_END" '
		!skipping && ($0 == s1 || $0 == s2) { skipping = 1; next }
		skipping && ($0 == e1 || $0 == e2) { skipping = 0; next }
		!skipping { print }
	' "$1"
}

shell_function() {
	local bin template
	bin="$(printf '%q' "$BIN_DIR")"
	IFS= read -r -d '' template <<'EOF' || true
claude() {
  local -a launch
  if [[ "$1" == "--remoteControl" ]]; then
    shift
    @BIN@/claude-remote-control "$@"
    return
  elif [[ "$1" == "--oldSession" ]]; then
    shift
    launch=(@BIN@/ai_hooks -agent claude --oldSession)
  else
    launch=(command claude)
  fi
  if (( ${@[(Ie)-p]} || ${@[(Ie)--print]} || ${@[(Ie)--json]} )) || [[ ! -t 2 ]]; then
    "${launch[@]}" "$@"
  else
    local exit_note exit_code session_id
    exit_note=$(mktemp "${TMPDIR:-/tmp}/claude-exit.XXXXXX") || { "${launch[@]}" "$@"; return; }
    {
      CLAUDE_EXIT_NOTE_FILE="$exit_note" "${launch[@]}" "$@"
      exit_code=$?
      session_id=$(<"$exit_note")
      if [[ "$session_id" =~ '^[0-9A-Za-z_-]+$' ]]; then
        print -u2 -- "Continue from phone: claude --remoteControl $session_id"
      fi
    } always {
      rm -f -- "$exit_note"
    }
    return $exit_code
  fi
}
EOF
	printf '%s\n%s%s\n' "$BLOCK_START" "${template//@BIN@/$bin}" "$BLOCK_END"
}

install_shell_function() {
	say "Setting up the claude() function in $ZSHRC"
	local zshrc mode pending
	zshrc="$(resolved_zshrc)"
	mode="644"
	if [[ -f "$zshrc" ]]; then
		mode="$(stat -f %Lp "$zshrc")"
	fi
	mkdir -p "$(dirname "$zshrc")"
	pending="$(mktemp "$zshrc.pending.XXXXXX")"
	{
		if [[ -f "$zshrc" ]]; then
			without_blocks "$zshrc"
		fi
		shell_function
	} >"$pending"
	chmod "$mode" "$pending"
	if [[ -f "$zshrc" ]] && cmp -s "$pending" "$zshrc"; then
		rm -f -- "$pending"
		done_step "already set up"
		return
	fi
	if [[ -f "$zshrc" ]]; then
		local backup
		backup="$zshrc.before-claude-remote-control-$(date +%Y%m%d-%H%M%S)"
		cp -p -- "$zshrc" "$backup"
		chmod 600 "$backup"
		done_step "backed up the old file to $backup"
	fi
	mv -f -- "$pending" "$zshrc"
	done_step "claude --remoteControl, claude --oldSession and the exit line are set up"
}

install_claude_hooks() {
	say "Setting up the Claude hooks"
	"$BIN_DIR/ai_hooks" install-settings | sed 's/^/    ok: /'
}

check_claude() {
	if ! command -v claude >/dev/null 2>&1; then
		warn "Claude Code is not installed. Install it from https://claude.com/claude-code before using claude --remoteControl."
	fi
	case "${SHELL:-}" in
	*/zsh) ;;
	*) warn "Your login shell is ${SHELL:-unknown}, not zsh. The claude() function was added to $ZSHRC only." ;;
	esac
}

main() {
	parse_arguments "$@"
	require_apple_silicon
	require_normal_user
	check_zshrc "$(resolved_zshrc)"
	WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/claude-remote-control-install.XXXXXX")"
	trap cleanup EXIT
	find_brew
	install_tools
	install_model
	install_programs
	install_shell_function
	install_claude_hooks
	check_claude
	say "Done"
	cat <<EOF

Open a new terminal tab (or run: source $ZSHRC), then:
  claude --remoteControl <session-id>   use a chat from your phone
  claude --remoteControl                show all chats on your phone
  claude --oldSession                   resume a chat that has ended
EOF
}

main "$@"
