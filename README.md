# Claude Remote Control

Use Claude Code on your Mac from your phone.

`claude --remoteControl` opens your Claude chats in tmux, serves a small phone-friendly web page on your Mac, and makes it reachable through a private Cloudflare link. The link is copied to your clipboard: open it on your phone and keep working.

## Installation

On an Apple Silicon (M-chip) Mac with [Homebrew](https://brew.sh) and [Claude Code](https://claude.com/claude-code):

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/thesahibnanda-cheq/claude-remote-control/main/install.sh)"
```

Then open a new terminal tab and run `claude --remoteControl`.

The whole script downloads before it runs, and it never uses sudo. To remove it, see [Uninstall](#uninstall).

### Updating

Run the same command again. What happens depends on what's installed:

- An older release gets updated, and it tells you "Updated claude-remote-control from v0.1.0 to v0.1.1".
- If you already have the latest release, nothing is downloaded. It only checks that the tools, the model, `~/.zshrc` and the Claude hooks are still in place.
- If remote control is running during an update, it reminds you to restart it with Ctrl+C.

`claude --remoteControl --version` shows the installed version.

## Requirements

- An Apple Silicon (M-chip) Mac running macOS. `install.sh` refuses anything else.
- [Homebrew](https://brew.sh). Installing Homebrew asks for your Mac password once, so `install.sh` never does it for you.
- [Claude Code](https://claude.com/claude-code), logged in.

`install.sh` installs everything else.

## What install.sh does

1. Stops unless this is an Apple Silicon Mac running macOS, or if it was started with sudo.
2. Installs whatever is missing of tmux, cloudflared, whisper.cpp and ffmpeg with Homebrew.
3. Downloads the English whisper model to `~/whisper/models/ggml-base.en.bin` if it is missing, and checks its SHA-256.
4. Compares the installed version with the latest release. If they differ, it downloads the release built by CI from GitHub (with `gh` as a fallback), checks it against `SHA256SUMS`, and installs `claude-remote-control` and `ai_hooks` into `~/.claude-remote-control/bin`.
5. Adds the `claude()` function to `~/.zshrc`, between `# >>> claude-remote-control >>>` markers. It gives you `claude --remoteControl`, `claude --oldSession`, and the "Continue from phone" line when Claude exits. An older `ai_hooks` block is replaced. If `~/.zshrc` already defines its own `claude()`, the script stops before changing anything.
6. Adds the SessionStart and SessionEnd hooks for `ai_hooks` to `~/.claude/settings.json`. Every other setting and hook is kept.

Before changing `~/.zshrc` or `settings.json`, it saves a copy next to it (`.before-claude-remote-control-<time>` and `.backup-<time>`).

Options:

- Add `install --version v1.2.3` after the install command to install one release:
  `bash -c "$(curl -fsSL https://raw.githubusercontent.com/thesahibnanda-cheq/claude-remote-control/main/install.sh)" install --version v1.2.3`
- `./install.sh --from-dir DIR`, run from a clone, installs from a folder holding the release files.
- `CLAUDE_REMOTE_HOME` changes the install folder.

Open a new terminal tab, or run `source ~/.zshrc`.

### Uninstall

This removes the programs, the `claude()` function and the Claude hooks:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/thesahibnanda-cheq/claude-remote-control/main/uninstall.sh)"
```

This also removes the Homebrew tools and the whisper model that `install.sh` added:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/thesahibnanda-cheq/claude-remote-control/main/uninstall.sh)" uninstall --remove-tools
```

Tools that were on the Mac before `install.sh` ran are never removed. Your chats and their history are not touched.

### Voice input settings

| Variable | Default | Meaning |
|---|---|---|
| `CLAUDE_REMOTE_WHISPER_MODEL` | `~/whisper/models/ggml-base.en.bin` | Path to the whisper.cpp model |
| `CLAUDE_REMOTE_WHISPER_LANGUAGE` | whisper-server's own default (`en`) | Spoken language, or `auto` with a multilingual model |

`ggml-base.en` understands English only. For other languages, download a multilingual model such as `ggml-base.bin` or `ggml-small.bin` and set both variables.

ffmpeg isn't needed for the phone's mic, because the page records WAV itself. It is installed so whisper.cpp can read other audio formats too.

## Use it

```sh
claude --remoteControl <session-id>   # open one chat
claude --remoteControl                # show all chats on the phone
claude --remoteControl --help
```

What happens:

1. The server starts on `127.0.0.1:7777`.
2. cloudflared creates a public `https://….trycloudflare.com` link. The program waits until the link really works, which takes 10 to 25 seconds.
3. The link, with its key, is copied to the clipboard. Send it to your phone and open it there.
4. With a session ID, the chat opens in tmux and this terminal shows it, so it looks like normal Claude. If the chat was open in another terminal, it is closed there first. If Claude was in the middle of something, you are asked before anything is lost.
5. Your Mac is kept awake with `caffeinate` while the program runs.
6. If whisper.cpp and the model are installed, `whisper-server` starts in the background on a private local port, for voice input. It stops with the program, and also within a second if the program is killed.

To stop, press Ctrl+C twice in the chat or type `/exit`. Everything stops: the server, the link and the chats the program opened. It prints what you need to continue:

```
Session ID: <id>
Resume with: claude --resume <id>
Continue from phone: claude --remoteControl <id>
```

Without a session ID, one Ctrl+C stops everything.

## On the phone

- **Chats:** running chats first, then earlier ones, with search by title or folder.
- **A chat:** the full conversation, a message box, and the status (Ready, Working, Needs you).
- **Plan first:** tick it before sending to ask Claude for a plan. The program uses plan mode through Shift+Tab, or `/plan` when your Claude has no plan mode in the Shift+Tab cycle.
- **Plan cards:** a plan you haven't answered shows as a card.
  - Tap any line to comment on it.
  - **Send comments** sends them all in one message, each quoting its line.
  - **Start** tells Claude to go ahead.
  - **Dismiss** hides the card. **Review** brings it back.
- **Questions:** permission prompts, plan approvals and choices show with buttons. Dialogs without numbered choices get arrow, Enter and Esc buttons.
- **Startup screens:** screens Claude shows while starting, such as "Do you trust this folder?" or a settings error, can be answered from the phone too.
- **Voice input:** tap the mic next to Send and allow the microphone once.
  - While recording you see a timer and a sound level. ✓ turns it into text, ✕ throws it away.
  - The text goes into the message box where your cursor is, so you can edit it before sending.
  - Recording stops by itself after 3 minutes, when you leave the page, or when Claude asks a question.
  - Silent recordings are not sent to Whisper, so it can't invent words.
- **Permission mode:** before each message the chat goes back to your default mode from Claude's settings (`permissions.defaultMode` in `~/.claude/settings.json`, or the project's `.claude/settings.json` or `settings.local.json`). For example, bypass stays on if that is your default.

## Security

Anyone with the link can use Claude on your Mac until you stop the program. Treat it like a password.

- The key is 256 random bits, new on every start, and sits after `#` in the link. Browsers never send that part, so link previews and server logs don't see it. The page swaps it for a login cookie and removes it from the address bar.
- The cookie is HttpOnly, Secure and SameSite. Requests that change something need a matching Origin, and unknown Host names are refused.
- The server listens on `127.0.0.1` only. The tunnel is the only way in from outside.
- Without the key you get an empty login page, with no titles and no chats.
- HTML that Claude writes is shown as text, so it can't run in the page.
- Prompts, replies and the key are never logged.
- Bypass mode can't be switched on from the phone. A chat stays in bypass only if bypass is already your default.

## Known limits

- The link changes on every start. A fixed address would need your own domain.
- Closing the lid can still sleep the Mac. Leave it open and plugged in.
- Chats and code pass through Cloudflare on a public address. Check that your company allows this before using it with work chats.
- There is no Stop button on the phone yet.
- Line comments and the buttons on Claude's own split-screen plan page on the Mac can't be used from the phone. The plan card does the same job with messages.
- Startup screens can be answered only in chats this program opened.
- Images and starting a brand new chat from the phone aren't supported.
- Voice input needs a browser with the Web Audio API (current Safari and Chrome on phones). The page records WAV itself, so whisper-server needs no ffmpeg.
- Only one recording is transcribed at a time. A second one waits for the first.

## Troubleshooting

- **Log:** `~/Library/Caches/claude-remote-control/log.txt`, cleared on each start. It records errors only. When the phone says "Claude is no longer asking this question", the log names the lines that changed, with letters masked.
- **"remote control is already running, or another program is using its port":** another copy is running, or something else uses port 7777. Stop it first.
- **The link doesn't open at first:** Cloudflare can be slow to publish it. The log then says "could not confirm that the link is reachable yet". Wait a few seconds and try again.
- **"This chat is not open for remote control":** tap **Open again**, or start the program with that chat's ID.
- **The link stopped working:** the program on the Mac stopped. Start it again and use the new link.

## For developers

```
main.go                     claude-remote-control: arguments, log file, signals
cmd/ai_hooks                ai_hooks: Claude session hooks, --oldSession, install-settings
package/hooks/claude        records started and ended chats, the exit note, the old-session picker, the settings editor
package/app                 starts everything, attaches tmux, cleans up on exit
package/server              HTTP routes, login, Markdown to HTML; page in server/web
package/services/provider   lists chats, reads replies and full chats
package/services/receiver   opens chats in tmux, sends prompts, reads and answers questions
package/services/tunnel     runs cloudflared and waits until the link resolves
package/services/whisper    runs whisper-server under a watchdog and waits until it answers
package/services/transcribe checks recordings, skips silence, one transcription at a time
package/client/whisper      HTTP client for whisper.cpp's /inference
package/utils/claude        reads Claude's session list, transcripts, plans and settings
package/utils/exec          runs commands and long-running processes
package/utils/json, yaml    the only JSON and YAML converters in the repo
package/utils/objects       helpers for string-keyed maps
```

Rules from `CLAUDE.md`:

- Convert JSON and YAML only through `package/utils/json` and `package/utils/yaml`. Never pass a pointer type to `yamlUtils.FromStringToObject`.
- No comments in code, tests included. Only compiler directives such as `//go:embed` are allowed.

`test/rules` checks both rules on every run.

Tests use real tmux, a fake `claude` program and a fake `whisper-server`. The page's WAV encoder is tested with Node, run from `go test` when `node` is installed. `test/install` runs `install.sh` and `uninstall.sh` in a throwaway home folder with stand-in `brew`, `gh` and `curl`, and the real programs built by `scripts/release.sh`.

```sh
gofmt -l .
go vet ./...
shellcheck install.sh uninstall.sh scripts/*.sh
go test -count=1 -race ./...
```

### CI and releases

Binaries are built only by GitHub Actions, on Apple Silicon macOS runners.

- `.github/workflows/ci.yml` runs on pushes to other branches and on pull requests: gofmt, vet, shellcheck, actionlint and the full race test suite.
- `.github/workflows/release.yml` runs on every push to `main` that changes code. Pushes that change only Markdown files, `docs/` or `.gitignore` don't trigger it. It does these steps:
  - runs the same checks;
  - picks the next version with `scripts/next-version.sh` (`v0.1.0`, then `v0.1.1`, `v0.1.2`, …);
  - builds both programs with `scripts/release.sh`;
  - publishes a GitHub release with the archive, `SHA256SUMS`, `install.sh` and `uninstall.sh`;
  - installs that release on a clean runner, checks the result, runs the installer again to confirm nothing changes, and uninstalls.
- Releases run one at a time, so two pushes never get the same version. Rerunning a release for a commit that already has a version reuses that version.

To start a new major or minor version, push a tag: `git tag v1.0.0 && git push origin v1.0.0`. The next pushes to `main` then become `v1.0.1`, `v1.0.2`, and so on.

How it works underneath: Claude Code has no public API for a running chat, so the program types into the chat's tmux pane (`paste-buffer`, `send-keys`), reads the screen with `capture-pane`, and reads replies from Claude's saved conversation in `~/.claude/projects`. That format is internal to Claude Code and can change between versions.
