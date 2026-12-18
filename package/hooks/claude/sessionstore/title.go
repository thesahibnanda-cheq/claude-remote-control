package claudeSessionStore

import (
	"bufio"
	"bytes"
	"os"
	"strings"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

var titleMarker = []byte(`-title"`)

type titleEntry struct {
	Type        string `json:"type"`
	AITitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
}

func TranscriptTitle(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	var aiTitle, customTitle string
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, titleMarker) {
			if entry, err := jsonUtils.FromStringToObject[titleEntry](string(line)); err == nil {
				switch entry.Type {
				case "custom-title":
					if t := strings.TrimSpace(entry.CustomTitle); t != "" {
						customTitle = t
					}
				case "ai-title":
					if t := strings.TrimSpace(entry.AITitle); t != "" {
						aiTitle = t
					}
				}
			}
		}
		if err != nil {
			break
		}
	}

	if customTitle != "" {
		return customTitle
	}
	return aiTitle
}

var cwdMarker = []byte(`"cwd":`)

type cwdEntry struct {
	CWD string `json:"cwd"`
}

func TranscriptCWD(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, cwdMarker) {
			if entry, err := jsonUtils.FromStringToObject[cwdEntry](string(line)); err == nil && strings.TrimSpace(entry.CWD) != "" {
				return strings.TrimSpace(entry.CWD)
			}
		}
		if err != nil {
			return ""
		}
	}
}
