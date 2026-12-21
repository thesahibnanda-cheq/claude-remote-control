package installScripts

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	archiveName    = "claude-remote-control-darwin-arm64.tar.gz"
	checksumsName  = "SHA256SUMS"
	blockStart     = "# >>> claude-remote-control >>>"
	blockEnd       = "# <<< claude-remote-control <<<"
	oldBlockStart  = "# >>> ai_hooks claude --oldSession >>>"
	oldBlockEnd    = "# <<< ai_hooks claude --oldSession <<<"
	onlyAppleText  = "only works on Apple Silicon (M-chip) Macs running macOS"
	fakeToken      = "token-for-owner"
	releaseVersion = "v9.9.9"
)

var (
	repositoryRoot string
	releaseDir     string
)

func TestMain(m *testing.M) {
	if runtime.GOOS != "darwin" {
		fmt.Println("install script tests need macOS")
		os.Exit(0)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		panic(err)
	}
	repositoryRoot = root
	dir, err := os.MkdirTemp("", "install-release")
	if err != nil {
		panic(err)
	}
	releaseDir = dir
	build := exec.Command("/bin/bash", filepath.Join(root, "scripts", "release.sh"), dir, releaseVersion)
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("release build failed: %v\n%s", err, output))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type sandbox struct {
	t     *testing.T
	home  string
	shims string
	tools string
	log   string
	env   map[string]string
}

type result struct {
	code   int
	stdout string
	stderr string
}

func (r result) output() string {
	return r.stdout + r.stderr
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &sandbox{
		t:     t,
		home:  filepath.Join(base, "home"),
		shims: filepath.Join(base, "shims"),
		tools: filepath.Join(base, "tools"),
		log:   filepath.Join(base, "calls.log"),
	}
	for _, dir := range []string{s.home, s.shims, s.tools, filepath.Join(base, "tmp")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.env = map[string]string{
		"HOME":            s.home,
		"PATH":            strings.Join([]string{s.shims, s.tools, "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, ":"),
		"TMPDIR":          filepath.Join(base, "tmp"),
		"SHELL":           "/bin/zsh",
		"HOMEBREW_PREFIX": filepath.Join(base, "no-homebrew"),
		"FAKE_LOG":        s.log,
		"FAKE_TOOLS":      s.tools,
		"FAKE_RELEASE":    releaseDir,
	}
	s.writeShim("uname", `case "$1" in -s) echo "${FAKE_KERNEL:-Darwin}" ;; -m) echo "${FAKE_MACHINE:-arm64}" ;; *) echo Darwin ;; esac`)
	s.writeShim("sysctl", `[ "$2" = hw.optional.arm64 ] && echo "${FAKE_ARM64:-1}"`)
	s.writeShim("pgrep", `[ "${FAKE_RUNNING:-}" = 1 ]`)
	s.writeShim("id", `[ "$1" = -u ] && echo "${FAKE_UID:-501}"`)
	s.writeShim("brew", `echo "brew $*" >>"$FAKE_LOG"
case "$1" in
shellenv) exit 0 ;;
install)
	command_name="$2"
	[ "$2" = whisper.cpp ] && command_name=whisper-server
	printf '#!/bin/sh\nexit 0\n' >"$FAKE_TOOLS/$command_name"
	chmod +x "$FAKE_TOOLS/$command_name"
	;;
list) [ -e "$FAKE_TOOLS/$3" ] || [ "$3" = whisper.cpp -a -e "$FAKE_TOOLS/whisper-server" ] ;;
uninstall)
	command_name="$2"
	[ "$2" = whisper.cpp ] && command_name=whisper-server
	rm -f "$FAKE_TOOLS/$command_name"
	;;
esac`)
	s.writeShim("curl", `echo "curl $*" >>"$FAKE_LOG"
output=""
url=""
write=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) output="$2"; shift ;;
	-w) write="$2"; shift ;;
	https:*) url="$1" ;;
	esac
	shift
done
if [ "$write" = "%{url_effective}" ]; then
	[ -n "${FAKE_LATEST:-}" ] || exit 22
	echo "https://github.com/thesahibnanda-cheq/claude-remote-control/releases/tag/$FAKE_LATEST"
	exit 0
fi
case "${FAKE_CURL:-fail}:$url" in
junk:*huggingface*) echo "not a model" >"$output" ;;
release:*/releases/*) cp "$FAKE_RELEASE/${url##*/}" "$output" ;;
*) exit 22 ;;
esac`)
	s.writeShim("gh", `echo "gh $* GH_TOKEN=${GH_TOKEN:-}" >>"$FAKE_LOG"
if [ "$1 $2" = "release view" ]; then
	[ "${FAKE_GH:-}" = ok ] && [ -n "${FAKE_GH_LATEST:-}" ] && echo "$FAKE_GH_LATEST" && exit 0
	exit 1
fi
if [ "$1 $2" = "auth token" ]; then
	[ "${FAKE_GH:-}" = needs-token ] && echo "`+fakeToken+`" && exit 0
	exit 1
fi
case "${FAKE_GH:-fail}" in
ok) ;;
needs-token) [ "${GH_TOKEN:-}" = "`+fakeToken+`" ] || { echo "HTTP 404: Not Found" >&2; exit 1; } ;;
*) echo "HTTP 404: Not Found" >&2; exit 1 ;;
esac
while [ $# -gt 0 ]; do
	[ "$1" = --dir ] && target="$2"
	shift
done
cp "$FAKE_RELEASE"/* "$target/"`)
	return s
}

func (s *sandbox) writeShim(name, body string) {
	s.t.Helper()
	path := filepath.Join(s.shims, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) removeShim(name string) {
	s.t.Helper()
	if err := os.Remove(filepath.Join(s.shims, name)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) addTool(name, body string) {
	s.t.Helper()
	path := filepath.Join(s.tools, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) addAllTools() {
	for _, name := range []string{"tmux", "cloudflared", "whisper-server", "ffmpeg"} {
		s.addTool(name, "exit 0")
	}
}

func (s *sandbox) addModel() string {
	s.t.Helper()
	path := filepath.Join(s.home, "whisper", "models", "ggml-base.en.bin")
	s.writeFile(path, "existing model", 0o644)
	return path
}

func (s *sandbox) writeFile(path, content string, mode fs.FileMode) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) readFile(path string) string {
	s.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s *sandbox) calls() string {
	data, _ := os.ReadFile(s.log)
	return string(data)
}

func (s *sandbox) clearCalls() {
	_ = os.Remove(s.log)
}

func (s *sandbox) zshrc() string {
	return filepath.Join(s.home, ".zshrc")
}

func (s *sandbox) binDir() string {
	return filepath.Join(s.home, ".claude-remote-control", "bin")
}

func (s *sandbox) settingsPath() string {
	return filepath.Join(s.home, ".claude", "settings.json")
}

func (s *sandbox) run(script string, args ...string) result {
	s.t.Helper()
	command := exec.Command("/bin/bash", append([]string{filepath.Join(repositoryRoot, script)}, args...)...)
	command.Dir = s.home
	for name, value := range s.env {
		command.Env = append(command.Env, name+"="+value)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	code := 0
	if exitError, ok := err.(*exec.ExitError); ok {
		code = exitError.ExitCode()
	} else if err != nil {
		s.t.Fatalf("run %s: %v", script, err)
	}
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func (s *sandbox) install(args ...string) result {
	s.t.Helper()
	return s.run("install.sh", append([]string{"--from-dir", releaseDir}, args...)...)
}

func (s *sandbox) zsh(command string) string {
	s.t.Helper()
	script := exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/zsh", "-c", "source ~/.zshrc; "+command)
	for name, value := range s.env {
		script.Env = append(script.Env, name+"="+value)
	}
	script.Stdin = strings.NewReader("")
	output, err := script.CombinedOutput()
	if err != nil {
		s.t.Fatalf("zsh %q: %v\n%s", command, err, output)
	}
	return strings.ReplaceAll(string(output), "\r", "")
}

func mustSucceed(t *testing.T, r result) {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit code %d\nstdout:\n%s\nstderr:\n%s", r.code, r.stdout, r.stderr)
	}
}

func mustFail(t *testing.T, r result, want string) {
	t.Helper()
	if r.code == 0 {
		t.Fatalf("expected a failure, got success\n%s", r.output())
	}
	if !strings.Contains(r.stderr, want) {
		t.Fatalf("stderr does not mention %q:\n%s", want, r.stderr)
	}
}

func assertNothingInstalled(t *testing.T, s *sandbox) {
	t.Helper()
	for _, path := range []string{s.binDir(), s.zshrc(), s.settingsPath()} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s was created", path)
		}
	}
	if strings.Contains(s.calls(), "brew install") {
		t.Errorf("brew was asked to install something:\n%s", s.calls())
	}
}

func TestRefusesAnythingButAppleSilicon(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"linux":   {map[string]string{"FAKE_KERNEL": "Linux", "FAKE_MACHINE": "x86_64", "FAKE_ARM64": ""}, onlyAppleText},
		"intel":   {map[string]string{"FAKE_MACHINE": "x86_64", "FAKE_ARM64": "0"}, onlyAppleText},
		"rosetta": {map[string]string{"FAKE_MACHINE": "x86_64", "FAKE_ARM64": "1"}, "Rosetta"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			for key, value := range tc.env {
				s.env[key] = value
			}
			mustFail(t, s.install(), tc.want)
			assertNothingInstalled(t, s)
		})
	}
}

func TestRefusesRoot(t *testing.T) {
	s := newSandbox(t)
	s.env["FAKE_UID"] = "0"
	mustFail(t, s.install(), "without sudo")
	assertNothingInstalled(t, s)
}

func TestScriptsNeverRunSudo(t *testing.T) {
	for _, script := range []string{"install.sh", "uninstall.sh", "scripts/release.sh"} {
		data, err := os.ReadFile(filepath.Join(repositoryRoot, script))
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "sudo ") || strings.Contains(line, "| sudo") || strings.Contains(line, "&& sudo") || strings.Contains(line, "$(sudo") {
				t.Errorf("%s:%d runs sudo: %s", script, number+1, line)
			}
		}
	}
}

func TestNeedsHomebrew(t *testing.T) {
	s := newSandbox(t)
	s.removeShim("brew")
	mustFail(t, s.install(), "Homebrew is needed")
	if _, err := os.Stat(s.binDir()); err == nil {
		t.Error("programs were installed without Homebrew")
	}
}

func TestFreshInstall(t *testing.T) {
	s := newSandbox(t)
	s.addModel()
	r := s.install()
	mustSucceed(t, r)

	calls := s.calls()
	for _, formula := range []string{"tmux", "cloudflared", "whisper.cpp", "ffmpeg"} {
		if !strings.Contains(calls, "brew install "+formula+"\n") {
			t.Errorf("brew install %s was not run:\n%s", formula, calls)
		}
	}
	for _, program := range []string{"claude-remote-control", "ai_hooks"} {
		info, err := os.Stat(filepath.Join(s.binDir(), program))
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("%s: %v %v", program, info, err)
		}
	}
	zshrc := s.readFile(s.zshrc())
	if !strings.HasPrefix(zshrc, blockStart+"\n") || !strings.HasSuffix(zshrc, blockEnd+"\n") {
		t.Errorf("zshrc:\n%s", zshrc)
	}
	if !strings.Contains(zshrc, s.binDir()+"/claude-remote-control") || !strings.Contains(zshrc, s.binDir()+"/ai_hooks -agent claude --oldSession") {
		t.Errorf("zshrc does not point at the installed programs:\n%s", zshrc)
	}
	settings := s.readFile(s.settingsPath())
	if strings.Count(settings, filepath.Join(s.binDir(), "ai_hooks")+" -agent claude") != 2 {
		t.Errorf("settings:\n%s", settings)
	}
	state := s.readFile(filepath.Join(s.home, ".claude-remote-control", "installed-by-script.txt"))
	if state != "formula tmux\nformula cloudflared\nformula whisper.cpp\nformula ffmpeg\n" {
		t.Errorf("state file:\n%s", state)
	}
	if !strings.Contains(r.stderr, "Claude Code is not installed") {
		t.Errorf("missing Claude Code was not reported:\n%s", r.stderr)
	}
	if backups, _ := filepath.Glob(s.zshrc() + ".before-*"); len(backups) != 0 {
		t.Errorf("a new zshrc needs no backup: %v", backups)
	}
}

func TestSecondInstallChangesNothing(t *testing.T) {
	s := newSandbox(t)
	s.addModel()
	mustSucceed(t, s.install())
	zshrc := s.readFile(s.zshrc())
	settings := s.readFile(s.settingsPath())
	s.clearCalls()

	r := s.install()
	mustSucceed(t, r)
	if strings.Contains(s.calls(), "brew install") {
		t.Errorf("brew installed something again:\n%s", s.calls())
	}
	if s.readFile(s.zshrc()) != zshrc || s.readFile(s.settingsPath()) != settings {
		t.Error("zshrc or settings changed on the second run")
	}
	if !strings.Contains(r.stdout, "already set up") || !strings.Contains(r.stdout, "Claude hooks are already set up") {
		t.Errorf("stdout:\n%s", r.stdout)
	}
	if backups, _ := filepath.Glob(s.zshrc() + ".before-*"); len(backups) != 0 {
		t.Errorf("backups: %v", backups)
	}
}

func TestExistingToolsAreNotReinstalled(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	mustSucceed(t, s.install())
	if strings.Contains(s.calls(), "brew install") {
		t.Errorf("brew installed something:\n%s", s.calls())
	}
	if _, err := os.Stat(filepath.Join(s.home, ".claude-remote-control", "installed-by-script.txt")); err == nil {
		t.Error("tools that were already there were recorded as installed by the script")
	}
}

func TestReplacesOldBlockAndKeepsTheRest(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	original := "export KEEP_BEFORE=1\n" + oldBlockStart + "\nclaude() {\n  command claude \"$@\"\n}\n" + oldBlockEnd + "\nexport KEEP_AFTER=1"
	s.writeFile(s.zshrc(), original, 0o640)
	s.writeFile(s.settingsPath(), `{"model":"opus","hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"/old/ai_hooks/bin/ai_hooks -agent claude"}]}]}}`, 0o600)

	mustSucceed(t, s.install())
	zshrc := s.readFile(s.zshrc())
	want := "export KEEP_BEFORE=1\nexport KEEP_AFTER=1\n" + blockStart + "\n"
	if !strings.HasPrefix(zshrc, want) || strings.Contains(zshrc, oldBlockStart) || strings.Count(zshrc, "claude() {") != 1 {
		t.Errorf("zshrc:\n%s", zshrc)
	}
	if info, _ := os.Stat(s.zshrc()); info.Mode().Perm() != 0o640 {
		t.Errorf("zshrc mode = %v, want 0640", info.Mode().Perm())
	}
	backups, _ := filepath.Glob(s.zshrc() + ".before-claude-remote-control-*")
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	if info, _ := os.Stat(backups[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v, want 0600", info.Mode().Perm())
	}
	if s.readFile(backups[0]) != original {
		t.Error("backup is not the original zshrc")
	}
	settings := s.readFile(s.settingsPath())
	if strings.Contains(settings, "/old/ai_hooks") || !strings.Contains(settings, `"model": "opus"`) {
		t.Errorf("settings:\n%s", settings)
	}
}

func TestStopsBeforeChangingAnythingWhenZshrcHasItsOwnClaude(t *testing.T) {
	cases := map[string]string{
		"plain":      "claude() {\n  echo mine\n}\n",
		"keyword":    "function claude {\n  echo mine\n}\n",
		"unbalanced": blockStart + "\nclaude() {\n}\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			s.addModel()
			s.writeFile(s.zshrc(), content, 0o644)
			r := s.install()
			if r.code == 0 {
				t.Fatalf("expected a failure:\n%s", r.output())
			}
			if s.readFile(s.zshrc()) != content {
				t.Error("zshrc was changed")
			}
			if strings.Contains(s.calls(), "brew install") {
				t.Errorf("brew ran before the zshrc check:\n%s", s.calls())
			}
		})
	}
}

func TestZshrcSymlinkIsKept(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	target := filepath.Join(s.home, "dotfiles", "zshrc")
	s.writeFile(target, "export FROM_DOTFILES=1\n", 0o644)
	if err := os.Symlink(target, s.zshrc()); err != nil {
		t.Fatal(err)
	}
	mustSucceed(t, s.install())
	if info, err := os.Lstat(s.zshrc()); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the zshrc symlink was replaced")
	}
	if !strings.Contains(s.readFile(target), blockStart) {
		t.Error("the symlink target was not updated")
	}
}

func TestBadReleasesInstallNothing(t *testing.T) {
	cases := map[string]func(dir string){
		"wrong checksum": func(dir string) {
			os.WriteFile(filepath.Join(dir, checksumsName), []byte(strings.Repeat("0", 64)+"  "+archiveName+"\n"), 0o644)
		},
		"no checksum line": func(dir string) {
			os.WriteFile(filepath.Join(dir, checksumsName), []byte(""), 0o644)
		},
		"extra file in archive": func(dir string) {
			work := filepath.Join(dir, "work")
			os.MkdirAll(work, 0o755)
			exec.Command("tar", "-xzf", filepath.Join(dir, archiveName), "-C", work).Run()
			os.WriteFile(filepath.Join(work, "extra"), []byte("x"), 0o644)
			exec.Command("tar", "-czf", filepath.Join(dir, archiveName), "-C", work, "claude-remote-control", "ai_hooks", "extra").Run()
			os.RemoveAll(work)
			sum, _ := exec.Command("shasum", "-a", "256", filepath.Join(dir, archiveName)).Output()
			os.WriteFile(filepath.Join(dir, checksumsName), []byte(strings.Fields(string(sum))[0]+"  "+archiveName+"\n"), 0o644)
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			s.addAllTools()
			s.addModel()
			dir := t.TempDir()
			for _, file := range []string{archiveName, checksumsName} {
				data, err := os.ReadFile(filepath.Join(releaseDir, file))
				if err != nil {
					t.Fatal(err)
				}
				os.WriteFile(filepath.Join(dir, file), data, 0o644)
			}
			spoil(dir)
			r := s.run("install.sh", "--from-dir", dir)
			mustFail(t, r, archiveName)
			if _, err := os.Stat(filepath.Join(s.binDir(), "claude-remote-control")); err == nil {
				t.Error("a program was installed from a bad release")
			}
		})
	}
}

func TestModelWithWrongChecksumIsDeleted(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.env["FAKE_CURL"] = "junk"
	mustFail(t, s.install(), "wrong checksum")
	models := filepath.Join(s.home, "whisper", "models")
	entries, _ := os.ReadDir(models)
	if len(entries) != 0 {
		t.Errorf("model folder still holds %v", entries)
	}
}

func TestModelDownloadFailure(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	mustFail(t, s.install(), "could not download the whisper model")
}

func TestModelFromVariableIsUsed(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	custom := filepath.Join(s.home, "custom.bin")
	s.writeFile(custom, "model", 0o644)
	s.env["CLAUDE_REMOTE_WHISPER_MODEL"] = custom
	mustSucceed(t, s.install())
	if strings.Contains(s.calls(), "curl") {
		t.Errorf("the default model was downloaded anyway:\n%s", s.calls())
	}
}

func TestDownloadsWithGitHubCLI(t *testing.T) {
	cases := map[string]string{
		"logged in to the right account": "ok",
		"right account is not active":    "needs-token",
	}
	for name, mode := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			s.addAllTools()
			s.addModel()
			s.env["FAKE_GH"] = mode
			r := s.run("install.sh", "--version", "v1.2.3")
			mustSucceed(t, r)
			calls := s.calls()
			if !strings.Contains(calls, "gh release download v1.2.3 --repo thesahibnanda-cheq/claude-remote-control") {
				t.Errorf("gh calls:\n%s", calls)
			}
			if mode == "needs-token" && !strings.Contains(calls, "gh auth token --hostname github.com --user thesahibnanda-cheq") {
				t.Errorf("the repository owner's login was not tried:\n%s", calls)
			}
			if strings.Contains(r.output(), fakeToken) {
				t.Error("the token was printed")
			}
		})
	}
}

func TestDownloadFailureExplainsWhatToDo(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	r := s.run("install.sh")
	mustFail(t, r, "could not download the release")
	if !strings.Contains(r.stderr, "HTTP 404") {
		t.Errorf("gh's own error was not shown:\n%s", r.stderr)
	}
}

func TestArgumentErrors(t *testing.T) {
	s := newSandbox(t)
	mustFail(t, s.run("install.sh", "--bogus"), "unknown option")
	mustFail(t, s.run("install.sh", "--version"), "--version needs")
	mustFail(t, s.run("install.sh", "--from-dir", "/does/not/exist"), "--from-dir needs")
	mustFail(t, s.run("install.sh", "--version", "v1.0.0", "--from-dir", releaseDir), "not both")
	help := s.run("install.sh", "--help")
	mustSucceed(t, help)
	if !strings.Contains(help.stdout, "Never uses sudo") {
		t.Errorf("help:\n%s", help.stdout)
	}
}

func TestInstalledShellFunction(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	s.addTool("claude", `echo "claude $*" >>"$FAKE_LOG"
[ -n "$CLAUDE_EXIT_NOTE_FILE" ] && echo "chat-123" >"$CLAUDE_EXIT_NOTE_FILE"
exit 7`)
	mustSucceed(t, s.install())
	if output, err := exec.Command("/bin/zsh", "-n", s.zshrc()).CombinedOutput(); err != nil {
		t.Fatalf("zshrc has a syntax error: %v\n%s", err, output)
	}

	if output := s.zsh("claude --resume chat-123; echo exit=$?"); !strings.Contains(output, "Continue from phone: claude --remoteControl chat-123") || !strings.Contains(output, "exit=7") {
		t.Errorf("interactive claude:\n%s", output)
	}
	if output := s.zsh("claude -p hello; echo exit=$?"); strings.Contains(output, "Continue from phone") || !strings.Contains(output, "exit=7") {
		t.Errorf("print mode:\n%s", output)
	}
	if output := s.zsh("claude --remoteControl --help"); !strings.Contains(output, "claude --remoteControl <session-id>") {
		t.Errorf("--remoteControl:\n%s", output)
	}
	if output := s.zsh("claude --oldSession --json"); !strings.Contains(output, "[]") || strings.Contains(output, "Continue from phone") {
		t.Errorf("--oldSession:\n%s", output)
	}

	s.writeFile(filepath.Join(s.binDir(), "ai_hooks"), `#!/bin/sh
echo "ai_hooks $*" >>"$FAKE_LOG"
[ -n "$CLAUDE_EXIT_NOTE_FILE" ] && echo "old-chat-456" >"$CLAUDE_EXIT_NOTE_FILE"
exit 5
`, 0o755)
	if output := s.zsh("claude --oldSession; echo exit=$?"); !strings.Contains(output, "Continue from phone: claude --remoteControl old-chat-456") || !strings.Contains(output, "exit=5") {
		t.Errorf("resumed old session:\n%s", output)
	}
	if !strings.Contains(s.calls(), "ai_hooks -agent claude --oldSession") {
		t.Errorf("ai_hooks was not called for --oldSession:\n%s", s.calls())
	}
	if leftovers, _ := filepath.Glob(filepath.Join(s.env["TMPDIR"], "claude-exit.*")); len(leftovers) != 0 {
		t.Errorf("exit notes were left behind: %v", leftovers)
	}
}

func TestInstallPathWithSpaces(t *testing.T) {
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	s.env["CLAUDE_REMOTE_HOME"] = filepath.Join(s.home, "my tools", "remote")
	mustSucceed(t, s.install())
	if output := s.zsh("claude --remoteControl --help"); !strings.Contains(output, "claude --remoteControl <session-id>") {
		t.Errorf("--remoteControl:\n%s", output)
	}
	settings := s.readFile(s.settingsPath())
	if !strings.Contains(settings, `'`+filepath.Join(s.home, "my tools", "remote", "bin", "ai_hooks")+`' -agent claude`) {
		t.Errorf("settings:\n%s", settings)
	}
}

func TestUninstall(t *testing.T) {
	s := newSandbox(t)
	s.addModel()
	s.writeFile(s.zshrc(), "export KEEP=1\n", 0o644)
	s.writeFile(s.settingsPath(), `{"model":"opus"}`, 0o600)
	mustSucceed(t, s.install())
	s.clearCalls()

	r := s.run("uninstall.sh")
	mustSucceed(t, r)
	if zshrc := s.readFile(s.zshrc()); zshrc != "export KEEP=1\n" {
		t.Errorf("zshrc:\n%q", zshrc)
	}
	if settings := s.readFile(s.settingsPath()); strings.Contains(settings, "ai_hooks") || !strings.Contains(settings, "opus") {
		t.Errorf("settings:\n%s", settings)
	}
	if _, err := os.Stat(filepath.Join(s.home, ".claude-remote-control")); err == nil {
		t.Error("the install folder is still there")
	}
	if strings.Contains(s.calls(), "brew uninstall") {
		t.Errorf("tools were removed without --remove-tools:\n%s", s.calls())
	}
	if !strings.Contains(r.stdout, "--remove-tools") {
		t.Errorf("the kept tools were not mentioned:\n%s", r.stdout)
	}
	mustSucceed(t, s.run("uninstall.sh"))
}

func TestUninstallRemoveTools(t *testing.T) {
	s := newSandbox(t)
	s.addTool("tmux", "exit 0")
	s.addModel()
	mustSucceed(t, s.install())
	s.clearCalls()

	mustSucceed(t, s.run("uninstall.sh", "--remove-tools"))
	calls := s.calls()
	for _, formula := range []string{"cloudflared", "whisper.cpp", "ffmpeg"} {
		if !strings.Contains(calls, "brew uninstall "+formula+"\n") {
			t.Errorf("brew uninstall %s was not run:\n%s", formula, calls)
		}
	}
	if strings.Contains(calls, "brew uninstall tmux") {
		t.Errorf("tmux was already on the Mac and must stay:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Join(s.home, "whisper", "models", "ggml-base.en.bin")); err != nil {
		t.Error("a model the script did not download was removed")
	}
}

func TestDownloadsPublicReleaseWithoutGitHubCLI(t *testing.T) {
	cases := map[string]struct {
		args []string
		url  string
	}{
		"latest":      {nil, "https://github.com/thesahibnanda-cheq/claude-remote-control/releases/latest/download/" + archiveName},
		"one release": {[]string{"--version", "v1.2.3"}, "https://github.com/thesahibnanda-cheq/claude-remote-control/releases/download/v1.2.3/" + archiveName},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSandbox(t)
			s.addAllTools()
			s.addModel()
			s.env["FAKE_CURL"] = "release"
			s.env["FAKE_GH"] = "ok"
			mustSucceed(t, s.run("install.sh", tc.args...))
			calls := s.calls()
			if !strings.Contains(calls, tc.url) {
				t.Errorf("curl was not used for %s:\n%s", tc.url, calls)
			}
			if strings.Contains(calls, "gh release download") {
				t.Errorf("gh was used although the public download worked:\n%s", calls)
			}
			if _, err := os.Stat(filepath.Join(s.binDir(), "claude-remote-control")); err != nil {
				t.Errorf("program not installed: %v", err)
			}
		})
	}
}

func (s *sandbox) installFakeProgram(versionOutput string) {
	s.t.Helper()
	path := filepath.Join(s.binDir(), "claude-remote-control")
	body := "#!/bin/sh\n[ \"$1\" = --version ] && { " + versionOutput + "; }\nexit 0\n"
	s.writeFile(path, body, 0o755)
	s.writeFile(filepath.Join(s.binDir(), "ai_hooks"), "#!/bin/sh\nexit 0\n", 0o755)
}

func (s *sandbox) installedVersion() string {
	s.t.Helper()
	output, err := exec.Command(filepath.Join(s.binDir(), "claude-remote-control"), "--version").Output()
	if err != nil {
		s.t.Fatalf("installed program has no version: %v", err)
	}
	return strings.TrimSpace(string(output))
}

func newPublicSandbox(t *testing.T) *sandbox {
	t.Helper()
	s := newSandbox(t)
	s.addAllTools()
	s.addModel()
	s.env["FAKE_CURL"] = "release"
	s.env["FAKE_LATEST"] = releaseVersion
	return s
}

func downloadedArchive(calls string) bool {
	return strings.Contains(calls, "/"+archiveName)
}

func TestFreshInstallReportsTheVersion(t *testing.T) {
	s := newPublicSandbox(t)
	r := s.run("install.sh")
	mustSucceed(t, r)
	if !strings.Contains(r.stdout, "Installed claude-remote-control "+releaseVersion) {
		t.Errorf("stdout:\n%s", r.stdout)
	}
	if got := s.installedVersion(); got != "claude-remote-control "+releaseVersion {
		t.Errorf("installed version = %q", got)
	}
}

func TestUpToDateInstallSkipsTheDownload(t *testing.T) {
	s := newPublicSandbox(t)
	mustSucceed(t, s.run("install.sh"))
	s.clearCalls()

	r := s.run("install.sh")
	mustSucceed(t, r)
	if downloadedArchive(s.calls()) {
		t.Errorf("the release was downloaded again:\n%s", s.calls())
	}
	if !strings.Contains(r.stdout, releaseVersion+" is already the latest release") {
		t.Errorf("stdout:\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "Claude hooks are already set up") {
		t.Errorf("the other steps did not run:\n%s", r.stdout)
	}
}

func TestOlderInstallIsUpdated(t *testing.T) {
	s := newPublicSandbox(t)
	s.installFakeProgram("echo 'claude-remote-control v0.0.1'")
	r := s.run("install.sh")
	mustSucceed(t, r)
	if !downloadedArchive(s.calls()) {
		t.Errorf("the new release was not downloaded:\n%s", s.calls())
	}
	if !strings.Contains(r.stdout, "Updated claude-remote-control from v0.0.1 to "+releaseVersion) {
		t.Errorf("stdout:\n%s", r.stdout)
	}
	if got := s.installedVersion(); got != "claude-remote-control "+releaseVersion {
		t.Errorf("installed version = %q", got)
	}
}

func TestInstallWithoutVersionFlagIsUpdated(t *testing.T) {
	s := newPublicSandbox(t)
	s.installFakeProgram("echo 'That is not a valid session ID.' >&2; exit 2")
	r := s.run("install.sh")
	mustSucceed(t, r)
	if !strings.Contains(r.stdout, "Updated claude-remote-control from an older version to "+releaseVersion) {
		t.Errorf("stdout:\n%s", r.stdout)
	}
}

func TestChosenVersionThatIsInstalledSkipsTheDownload(t *testing.T) {
	s := newPublicSandbox(t)
	s.env["FAKE_LATEST"] = ""
	mustSucceed(t, s.run("install.sh", "--version", releaseVersion))
	s.clearCalls()

	r := s.run("install.sh", "--version", releaseVersion)
	mustSucceed(t, r)
	if downloadedArchive(s.calls()) || strings.Contains(s.calls(), "releases/latest") {
		t.Errorf("unexpected network calls:\n%s", s.calls())
	}
	if !strings.Contains(r.stdout, releaseVersion+" is already installed") {
		t.Errorf("stdout:\n%s", r.stdout)
	}
}

func TestLatestFromGitHubCLIWhenRedirectFails(t *testing.T) {
	s := newPublicSandbox(t)
	mustSucceed(t, s.run("install.sh"))
	s.clearCalls()
	s.env["FAKE_LATEST"] = ""
	s.env["FAKE_GH"] = "ok"
	s.env["FAKE_GH_LATEST"] = releaseVersion

	r := s.run("install.sh")
	mustSucceed(t, r)
	if downloadedArchive(s.calls()) {
		t.Errorf("the release was downloaded again:\n%s", s.calls())
	}
	if !strings.Contains(s.calls(), "gh release view --repo thesahibnanda-cheq/claude-remote-control") {
		t.Errorf("gh was not asked for the latest release:\n%s", s.calls())
	}
}

func TestUnknownLatestStillInstalls(t *testing.T) {
	s := newPublicSandbox(t)
	mustSucceed(t, s.run("install.sh"))
	s.clearCalls()
	s.env["FAKE_LATEST"] = ""

	r := s.run("install.sh")
	mustSucceed(t, r)
	if !downloadedArchive(s.calls()) {
		t.Errorf("the release was not downloaded:\n%s", s.calls())
	}
	if !strings.Contains(r.stdout, "Reinstalled claude-remote-control "+releaseVersion) {
		t.Errorf("stdout:\n%s", r.stdout)
	}
}

func TestUpdateWhileRemoteControlRunsWarns(t *testing.T) {
	s := newPublicSandbox(t)
	s.installFakeProgram("echo 'claude-remote-control v0.0.1'")
	s.env["FAKE_RUNNING"] = "1"
	r := s.run("install.sh")
	mustSucceed(t, r)
	if !strings.Contains(r.stderr, "Remote control is running") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
}

func TestBadVersionArgumentIsRefused(t *testing.T) {
	s := newSandbox(t)
	mustFail(t, s.run("install.sh", "--version", "latest; rm -rf /"), "--version needs a release tag")
}
