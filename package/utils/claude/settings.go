package claudeUtils

import (
	"os"
	"path/filepath"
	"strings"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

type permissionSettings struct {
	Permissions struct {
		DefaultMode string `json:"defaultMode"`
	} `json:"permissions"`
}

func ReadDefaultPermissionMode(directory string) string {
	var paths []string
	if directory != "" {
		paths = append(paths,
			filepath.Join(directory, ".claude", "settings.local.json"),
			filepath.Join(directory, ".claude", "settings.json"),
		)
	}
	if config, err := configDirectory(); err == nil {
		paths = append(paths, filepath.Join(config, "settings.json"))
	}
	for _, path := range paths {
		if mode := readDefaultMode(path); mode != "" {
			return mode
		}
	}
	return ""
}

func readDefaultMode(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	settings, err := jsonUtils.FromStringToObject[permissionSettings](string(content))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(settings.Permissions.DefaultMode)
}
