package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"

	remoteApp "github.com/thesahibnanda-cheq/claude-remote-control/package/app"
)

const (
	_whisperModelVariable    = "CLAUDE_REMOTE_WHISPER_MODEL"
	_whisperLanguageVariable = "CLAUDE_REMOTE_WHISPER_LANGUAGE"
)

const (
	port  = 7777
	usage = `Use Claude on this Mac from your phone.

  claude --remoteControl               show all chats
  claude --remoteControl <session-id>  open one chat
  claude --remoteControl --version     show the installed version
`
)

var version = "dev"

var sessionIDPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{0,99}$`)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	sessionID := ""
	switch {
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Print(usage)
		return 0
	case len(args) == 1 && args[0] == "--version":
		fmt.Println("claude-remote-control " + version)
		return 0
	case len(args) == 1 && sessionIDPattern.MatchString(args[0]):
		sessionID = args[0]
	case len(args) > 0:
		fmt.Fprint(os.Stderr, "That is not a valid session ID.\n\n"+usage)
		return 2
	}

	if err := remoteApp.CheckPrograms(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := useDefaultTmuxServer(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	closeLog := openLog()
	defer closeLog()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	app := remoteApp.New(port)
	app.WhisperModel = whisperModel()
	app.WhisperLanguage = os.Getenv(_whisperLanguageVariable)
	if err := app.Run(ctx, sessionID); err != nil {
		log.Printf("stopped: %v", err)
		fmt.Fprintf(os.Stderr, "Could not start remote control: %v\n", err)
		return 1
	}
	return 0
}

func useDefaultTmuxServer() error {
	for _, variable := range []string{"TMUX", "TMUX_PANE"} {
		if err := os.Unsetenv(variable); err != nil {
			return fmt.Errorf("leave the current tmux session: %w", err)
		}
	}
	return nil
}

func openLog() func() {
	log.SetOutput(os.Stderr)
	cache, err := os.UserCacheDir()
	if err != nil {
		return func() {}
	}
	directory := filepath.Join(cache, "claude-remote-control")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return func() {}
	}
	file, err := os.OpenFile(filepath.Join(directory, "log.txt"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return func() {}
	}
	log.SetOutput(file)
	return func() { _ = file.Close() }
}

func whisperModel() string {
	if model := os.Getenv(_whisperModelVariable); model != "" {
		return model
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "whisper", "models", "ggml-base.en.bin")
}
