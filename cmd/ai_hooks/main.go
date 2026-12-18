package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	claudeAIHooks "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	programName    = "ai_hooks"
	defaultTimeout = 10 * time.Second
	maxStdinBytes  = 16 << 20

	exitOK      = 0
	exitFailure = 1
)

type Config struct {
	Agent      string
	HookName   string
	Timeout    time.Duration
	OldSession bool
	JSON       bool
	Args       []string
}

type executor func(ctx context.Context, hookName string, input map[string]interface{}, args ...string) error

var agents = map[string]executor{
	"claude": claudeAIHooks.Execute,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(argv) > 0 {
		if action, ok := settingsActions[argv[0]]; ok {
			return runSettings(argv[0], argv[1:], action, stdout, stderr)
		}
	}

	cfg, err := parseConfig(argv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		return fail(stderr, err)
	}

	execute, ok := agents[cfg.Agent]
	if !ok {
		return fail(stderr, fmt.Errorf("unknown agent %q (supported: %s)", cfg.Agent, strings.Join(supportedAgents(), ", ")))
	}

	if cfg.OldSession {
		if cfg.Agent != "claude" {
			return fail(stderr, fmt.Errorf("--oldSession is only supported for the claude agent, not %q", cfg.Agent))
		}
		if err := claudeAIHooks.OldSessions(context.Background(), cfg.JSON, stdout, stderr); err != nil {
			return fail(stderr, fmt.Errorf("old sessions: %w", err))
		}
		return exitOK
	}

	input, err := readInput(stdin)
	if err != nil {
		return fail(stderr, err)
	}

	hookName := cfg.HookName
	if hookName == "" {
		hookName, _ = input["hook_event_name"].(string)
	}
	if strings.TrimSpace(hookName) == "" {
		return fail(stderr, errors.New("no -hookName given and stdin has no hook_event_name"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	if err := execute(ctx, hookName, input, cfg.Args...); err != nil {
		return fail(stderr, fmt.Errorf("%s %s: %w", cfg.Agent, hookName, err))
	}
	return exitOK
}

func parseConfig(argv []string, stderr io.Writer) (Config, error) {
	var cfg Config

	fs := flag.NewFlagSet(programName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.Agent, "agent", "", "agent the hook belongs to ("+strings.Join(supportedAgents(), ", ")+")")
	fs.StringVar(&cfg.HookName, "hookName", "", "hook to run, e.g. onExit (default: hook_event_name from stdin)")
	fs.DurationVar(&cfg.Timeout, "timeout", defaultTimeout, "maximum time the hook may run")
	fs.BoolVar(&cfg.OldSession, "oldSession", false, "list ended sessions, newest first, and resume one (←/→ page, ↑/↓ move, Enter resume, q quit)")
	fs.BoolVar(&cfg.JSON, "json", false, "with --oldSession: print every ended session as a JSON array and exit")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s -agent <agent> [-hookName <hook>] [-timeout 10s] [args...] < hook.json\n", programName)
		fmt.Fprintf(fs.Output(), "       %s -agent claude --oldSession [--json]\n", programName)
		fmt.Fprintf(fs.Output(), "       %s install-settings|uninstall-settings [-settings path]\n\n", programName)
		fs.PrintDefaults()
	}

	if err := fs.Parse(argv); err != nil {
		return Config{}, err
	}

	cfg.Agent = strings.ToLower(strings.TrimSpace(cfg.Agent))
	cfg.HookName = strings.TrimSpace(cfg.HookName)
	cfg.Args = fs.Args()

	if cfg.Agent == "" {
		return Config{}, errors.New("-agent is required")
	}
	if cfg.JSON && !cfg.OldSession {
		return Config{}, errors.New("--json needs --oldSession")
	}
	if cfg.Timeout <= 0 {
		return Config{}, fmt.Errorf("-timeout must be positive, got %s", cfg.Timeout)
	}
	return cfg, nil
}

func readInput(stdin io.Reader) (map[string]interface{}, error) {
	if f, ok := stdin.(*os.File); ok && isTerminal(f) {
		return nil, errors.New("stdin is a terminal; pipe the hook JSON in")
	}

	data, err := io.ReadAll(io.LimitReader(stdin, maxStdinBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	if len(data) > maxStdinBytes {
		return nil, fmt.Errorf("stdin is larger than %d bytes", maxStdinBytes)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, errors.New("stdin is empty; expected hook JSON")
	}

	input, err := jsonUtils.FromStringToObject[map[string]interface{}](string(data))
	if err != nil {
		return nil, fmt.Errorf("stdin is not valid JSON: %w", err)
	}
	if input == nil {
		return nil, errors.New("stdin JSON must be an object")
	}
	return input, nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if devNull, err := os.Stat(os.DevNull); err == nil && os.SameFile(info, devNull) {
		return false
	}
	return true
}

func supportedAgents() []string {
	names := make([]string, 0, len(agents))
	for name := range agents {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "%s: %v\n", programName, err)
	return exitFailure
}
