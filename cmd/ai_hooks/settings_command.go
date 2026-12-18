package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	claudeAIHooksCommon "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/common"
	claudeHookSettings "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/settings"
)

const settingsFileName = "settings.json"

type settingsAction struct {
	apply   func(editor claudeHookSettings.Editor, program string) (bool, error)
	changed string
	same    string
}

var settingsActions = map[string]settingsAction{
	"install-settings": {
		apply:   func(editor claudeHookSettings.Editor, program string) (bool, error) { return editor.Install(program) },
		changed: "Claude hooks added to %s\n",
		same:    "Claude hooks are already set up in %s\n",
	},
	"uninstall-settings": {
		apply:   func(editor claudeHookSettings.Editor, program string) (bool, error) { return editor.Uninstall(program) },
		changed: "Claude hooks removed from %s\n",
		same:    "No Claude hooks to remove in %s\n",
	},
}

func runSettings(name string, argv []string, action settingsAction, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(programName+" "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	settingsPath := fs.String("settings", "", "Claude settings file (default: ~/.claude/settings.json)")
	if err := fs.Parse(argv); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return fail(stderr, err)
	}
	if fs.NArg() > 0 {
		return fail(stderr, fmt.Errorf("unexpected argument %q", fs.Arg(0)))
	}

	path := *settingsPath
	if path == "" {
		claudeDir, err := claudeAIHooksCommon.GetPath()
		if err != nil {
			return fail(stderr, fmt.Errorf("resolve claude dir: %w", err))
		}
		path = filepath.Join(claudeDir, settingsFileName)
	}
	program, err := ownPath()
	if err != nil {
		return fail(stderr, err)
	}

	changed, err := action.apply(claudeHookSettings.NewEditor(path), program)
	if err != nil {
		return fail(stderr, err)
	}
	message := action.same
	if changed {
		message = action.changed
	}
	fmt.Fprintf(stdout, message, path)
	return exitOK
}

func ownPath() (string, error) {
	program, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find own path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(program)
	if err != nil {
		return "", fmt.Errorf("find own path: %w", err)
	}
	return resolved, nil
}
