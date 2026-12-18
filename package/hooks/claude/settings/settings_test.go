package claudeHookSettings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const program = "/opt/tools/bin/ai_hooks"

var fixedTime = time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)

func newEditor(t *testing.T, content string) Editor {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Editor{Path: path, Now: func() time.Time { return fixedTime }}
}

func readSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := jsonUtils.FromStringToObject[map[string]any](string(data))
	if err != nil {
		t.Fatalf("settings are not valid JSON: %v\n%s", err, data)
	}
	return settings
}

func commandsOf(t *testing.T, settings map[string]any, event string) []string {
	t.Helper()
	hooks, _ := settings["hooks"].(map[string]any)
	groups, _ := hooks[event].([]any)
	var commands []string
	for _, group := range groups {
		entries, _ := group.(map[string]any)["hooks"].([]any)
		for _, entry := range entries {
			command, _ := entry.(map[string]any)["command"].(string)
			commands = append(commands, command)
		}
	}
	return commands
}

func backupsOf(t *testing.T, path string) []string {
	t.Helper()
	backups, err := filepath.Glob(path + ".backup-*")
	if err != nil {
		t.Fatal(err)
	}
	return backups
}

func TestInstallIntoMissingFile(t *testing.T) {
	editor := newEditor(t, "")
	changed, err := editor.Install(program)
	if err != nil || !changed {
		t.Fatalf("Install = %v, %v; want true, nil", changed, err)
	}
	settings := readSettings(t, editor.Path)
	for _, event := range []string{"SessionStart", "SessionEnd"} {
		if got := commandsOf(t, settings, event); len(got) != 1 || got[0] != program+" -agent claude" {
			t.Errorf("%s commands = %q", event, got)
		}
	}
	if backups := backupsOf(t, editor.Path); len(backups) != 0 {
		t.Errorf("a missing file needs no backup, got %v", backups)
	}
}

func TestInstallKeepsOtherSettingsAndHooks(t *testing.T) {
	editor := newEditor(t, `{
  "model": "opus",
  "cleanupPeriodDays": 12345678901234567890,
  "permissions": {"defaultMode": "bypassPermissions", "allow": ["Bash(ls:*)"]},
  "hooks": {
    "SessionStart": [{"matcher": "startup", "hooks": [{"type": "command", "command": "other-tool --start"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "notify & done"}]}]
  }
}`)
	if _, err := editor.Install(program); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(editor.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{`"model": "opus"`, `12345678901234567890`, `"Bash(ls:*)"`, `"notify & done"`, `"matcher": "startup"`} {
		if !strings.Contains(string(data), kept) {
			t.Errorf("lost %s:\n%s", kept, data)
		}
	}
	settings := readSettings(t, editor.Path)
	if got := commandsOf(t, settings, "SessionStart"); len(got) != 2 || got[0] != "other-tool --start" || got[1] != program+" -agent claude" {
		t.Errorf("SessionStart commands = %q", got)
	}
	info, err := os.Stat(editor.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want the original 0600", info.Mode().Perm())
	}
	backups := backupsOf(t, editor.Path)
	if len(backups) != 1 || !strings.HasSuffix(backups[0], ".backup-20261219-103000") {
		t.Fatalf("backups = %v", backups)
	}
	if backup, _ := os.ReadFile(backups[0]); !strings.Contains(string(backup), "other-tool --start") || strings.Contains(string(backup), program) {
		t.Errorf("backup is not the original file:\n%s", backup)
	}
}

func TestInstallReplacesOldAIHooksEntries(t *testing.T) {
	editor := newEditor(t, `{"hooks": {
  "SessionStart": [{"hooks": [{"type": "command", "command": "/Users/someone/ai_hooks/bin/ai_hooks -agent claude", "timeout": 10}]}],
  "SessionEnd": [{"hooks": [
    {"type": "command", "command": "'/path with space/ai_hooks' -agent claude"},
    {"type": "command", "command": "keep-me"}
  ]}]
}}`)
	if _, err := editor.Install(program); err != nil {
		t.Fatal(err)
	}
	settings := readSettings(t, editor.Path)
	if got := commandsOf(t, settings, "SessionStart"); len(got) != 1 || got[0] != program+" -agent claude" {
		t.Errorf("SessionStart commands = %q", got)
	}
	if got := commandsOf(t, settings, "SessionEnd"); len(got) != 2 || got[0] != "keep-me" || got[1] != program+" -agent claude" {
		t.Errorf("SessionEnd commands = %q", got)
	}
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	editor := newEditor(t, `{"model": "opus"}`)
	if _, err := editor.Install(program); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(editor.Path)
	editor.Now = func() time.Time { return fixedTime.Add(time.Hour) }
	changed, err := editor.Install(program)
	if err != nil || changed {
		t.Fatalf("second Install = %v, %v; want false, nil", changed, err)
	}
	after, _ := os.ReadFile(editor.Path)
	if string(before) != string(after) {
		t.Errorf("file changed on the second run")
	}
	if backups := backupsOf(t, editor.Path); len(backups) != 1 {
		t.Errorf("backups = %v, want only the first run's", backups)
	}
}

func TestInstallQuotesProgramPathWithSpaces(t *testing.T) {
	editor := newEditor(t, "")
	if _, err := editor.Install("/Users/a b/it's/ai_hooks"); err != nil {
		t.Fatal(err)
	}
	want := `'/Users/a b/it'\''s/ai_hooks' -agent claude`
	if got := commandsOf(t, readSettings(t, editor.Path), "SessionEnd"); len(got) != 1 || got[0] != want {
		t.Errorf("commands = %q, want %q", got, want)
	}
	changed, err := editor.Uninstall("/Users/a b/it's/ai_hooks")
	if err != nil || !changed {
		t.Fatalf("Uninstall = %v, %v; want true, nil", changed, err)
	}
}

func TestInstallFollowsSymlink(t *testing.T) {
	editor := newEditor(t, `{"model": "opus"}`)
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(editor.Path, link); err != nil {
		t.Fatal(err)
	}
	linked := Editor{Path: link, Now: editor.Now}
	if _, err := linked.Install(program); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced: %v", err)
	}
	if got := commandsOf(t, readSettings(t, editor.Path), "SessionStart"); len(got) != 1 {
		t.Errorf("target file was not updated: %q", got)
	}
}

func TestEmptyAndNullFilesCountAsEmptySettings(t *testing.T) {
	for name, content := range map[string]string{"empty": " \n", "null": "null"} {
		t.Run(name, func(t *testing.T) {
			editor := newEditor(t, content)
			if _, err := editor.Install(program); err != nil {
				t.Fatal(err)
			}
			if got := commandsOf(t, readSettings(t, editor.Path), "SessionEnd"); len(got) != 1 {
				t.Errorf("commands = %q", got)
			}
		})
	}
}

func TestBrokenSettingsAreLeftAlone(t *testing.T) {
	cases := map[string]string{
		"not json":         `{"model": `,
		"not an object":    `[1, 2]`,
		"hooks not object": `{"hooks": []}`,
		"event not list":   `{"hooks": {"SessionStart": {}}}`,
		"group not object": `{"hooks": {"SessionEnd": ["x"]}}`,
		"entries not list": `{"hooks": {"SessionEnd": [{"hooks": "x"}]}}`,
		"entry not object": `{"hooks": {"SessionEnd": [{"hooks": [7]}]}}`,
		"trailing garbage": `{} {}`,
		"comment in object": `{"model": "opus" // note
}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			editor := newEditor(t, content)
			for _, action := range []func() (bool, error){func() (bool, error) { return editor.Install(program) }, func() (bool, error) { return editor.Uninstall(program) }} {
				if _, err := action(); !errors.Is(err, ErrInvalidSettings) {
					t.Errorf("err = %v, want ErrInvalidSettings", err)
				}
			}
			if data, _ := os.ReadFile(editor.Path); string(data) != content {
				t.Errorf("file changed to %s", data)
			}
			if backups := backupsOf(t, editor.Path); len(backups) != 0 {
				t.Errorf("backups = %v", backups)
			}
		})
	}
}

func TestUninstallRemovesOnlyAIHooks(t *testing.T) {
	editor := newEditor(t, `{"model": "opus"}`)
	if _, err := editor.Install(program); err != nil {
		t.Fatal(err)
	}
	changed, err := editor.Uninstall(program)
	if err != nil || !changed {
		t.Fatalf("Uninstall = %v, %v; want true, nil", changed, err)
	}
	settings := readSettings(t, editor.Path)
	if _, ok := settings["hooks"]; ok {
		t.Errorf("empty hooks were left behind: %v", settings)
	}
	if settings["model"] != "opus" {
		t.Errorf("model was lost: %v", settings)
	}
	changed, err = editor.Uninstall(program)
	if err != nil || changed {
		t.Fatalf("second Uninstall = %v, %v; want false, nil", changed, err)
	}
}

func TestUninstallKeepsOtherHooks(t *testing.T) {
	editor := newEditor(t, `{"hooks": {"SessionEnd": [{"hooks": [
  {"type": "command", "command": "keep-me"},
  {"type": "command", "command": "/x/ai_hooks -agent claude"}
]}], "Stop": [{"hooks": [{"type": "command", "command": "stop-tool"}]}]}}`)
	if _, err := editor.Uninstall(program); err != nil {
		t.Fatal(err)
	}
	settings := readSettings(t, editor.Path)
	if got := commandsOf(t, settings, "SessionEnd"); len(got) != 1 || got[0] != "keep-me" {
		t.Errorf("SessionEnd commands = %q", got)
	}
	if got := commandsOf(t, settings, "Stop"); len(got) != 1 || got[0] != "stop-tool" {
		t.Errorf("Stop commands = %q", got)
	}
}

func TestUninstallWithoutFileDoesNothing(t *testing.T) {
	editor := newEditor(t, "")
	changed, err := editor.Uninstall(program)
	if err != nil || changed {
		t.Fatalf("Uninstall = %v, %v; want false, nil", changed, err)
	}
	if _, err := os.Stat(editor.Path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a settings file was created: %v", err)
	}
}

func TestIsAIHooksCommand(t *testing.T) {
	cases := map[string]bool{
		"/a/ai_hooks -agent claude":           true,
		"  /a/ai_hooks   -agent claude  ":     true,
		"'/a b/ai_hooks' -agent claude":       true,
		"ai_hooks -agent claude":              true,
		"/a/ai_hooks -agent codex":            false,
		"/a/not_ai_hooks -agent claude":       false,
		"/a/ai_hooks -agent claude --verbose": false,
		"echo ai_hooks -agent claude":         false,
		"":                                    false,
	}
	for command, want := range cases {
		if got := isAIHooksCommand(command); got != want {
			t.Errorf("isAIHooksCommand(%q) = %v, want %v", command, got, want)
		}
	}
}

func TestRenamedProgramIsStillRecognised(t *testing.T) {
	renamed := "/opt/tools/bin/hooks-renamed"
	editor := newEditor(t, "")
	for range 2 {
		if _, err := editor.Install(renamed); err != nil {
			t.Fatal(err)
		}
	}
	if got := commandsOf(t, readSettings(t, editor.Path), "SessionStart"); len(got) != 1 || got[0] != renamed+" -agent claude" {
		t.Fatalf("SessionStart commands = %q", got)
	}
	changed, err := editor.Uninstall(renamed)
	if err != nil || !changed {
		t.Fatalf("Uninstall = %v, %v; want true, nil", changed, err)
	}
	if _, ok := readSettings(t, editor.Path)["hooks"]; ok {
		t.Errorf("hooks were left behind")
	}
}
