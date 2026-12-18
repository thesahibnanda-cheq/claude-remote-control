package claudeUtils

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSettings(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create settings folder: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
}

func TestReadDefaultPermissionMode(t *testing.T) {
	const (
		bypass      = `{"model":"opus","permissions":{"defaultMode":"bypassPermissions","allow":["Bash"]}}`
		acceptEdits = `{"permissions":{"defaultMode":"acceptEdits"}}`
		planMode    = `{"permissions":{"defaultMode":"plan"}}`
		noMode      = `{"permissions":{"allow":["Bash"]}}`
	)
	tests := []struct {
		name         string
		user         string
		project      string
		projectLocal string
		want         string
	}{
		{"user settings", bypass, "", "", "bypassPermissions"},
		{"project settings win over user settings", bypass, acceptEdits, "", "acceptEdits"},
		{"local project settings win over both", bypass, acceptEdits, planMode, "plan"},
		{"settings without a mode are skipped", bypass, noMode, "", "bypassPermissions"},
		{"broken settings are skipped", bypass, `{"permissions":`, "", "bypassPermissions"},
		{"no settings", "", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, directory := t.TempDir(), t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", config)
			for path, content := range map[string]string{
				filepath.Join(config, "settings.json"):                     tt.user,
				filepath.Join(directory, ".claude", "settings.json"):       tt.project,
				filepath.Join(directory, ".claude", "settings.local.json"): tt.projectLocal,
			} {
				if content != "" {
					writeSettings(t, path, content)
				}
			}
			if got := ReadDefaultPermissionMode(directory); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadDefaultPermissionMode_NoDirectory(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	writeSettings(t, filepath.Join(config, "settings.json"), `{"permissions":{"defaultMode":"bypassPermissions"}}`)
	if got := ReadDefaultPermissionMode(""); got != "bypassPermissions" {
		t.Errorf("got %q, want %q", got, "bypassPermissions")
	}
}
