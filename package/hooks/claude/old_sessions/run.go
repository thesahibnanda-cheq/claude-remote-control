package claudeOldSessions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	defaultWidth = 100
	enterScreen  = "\x1b[?1049h\x1b[?25l"
	leaveScreen  = "\x1b[?25h\x1b[?1049l"
)

var execProcess = syscall.Exec

func Run(ctx context.Context, claudeDir string, stdout, stderr io.Writer) error {
	sessions, err := Load(ctx, claudeDir)
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		fmt.Fprintln(stdout, "No old Claude sessions yet.")
		return nil
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		printPlain(stdout, sessions[:min(PageSize, len(sessions))])
		return nil
	}
	defer tty.Close()

	chosen, err := pick(tty, sessions)
	if err != nil || chosen == nil {
		return err
	}
	return resume(*chosen, stderr)
}

type jsonSession struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	CWD     string    `json:"cwd"`
	EndedAt time.Time `json:"ended_at"`
}

func RunJSON(ctx context.Context, claudeDir string, stdout io.Writer) error {
	sessions, err := Load(ctx, claudeDir)
	if err != nil {
		return err
	}
	out := make([]jsonSession, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, jsonSession{ID: s.ID, Title: s.Title, CWD: s.CWD, EndedAt: s.Time})
	}
	text, err := jsonUtils.FromObjectToString(out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, text)
	return err
}

func printPlain(w io.Writer, sessions []Session) {
	numCols := len(strconv.Itoa(len(sessions)))
	for i, s := range sessions {
		fmt.Fprintln(w, formatPlain(i+1, numCols, s))
	}
}

func pick(tty *os.File, sessions []Session) (*Session, error) {
	saved, err := stty(tty, "-g")
	if err != nil {
		return nil, fmt.Errorf("read terminal mode: %w", err)
	}
	if _, err := stty(tty, "raw", "-echo"); err != nil {
		return nil, fmt.Errorf("set raw terminal mode: %w", err)
	}

	var once sync.Once
	restore := func() {
		once.Do(func() {
			io.WriteString(tty, leaveScreen)
			_, _ = stty(tty, saved)
		})
	}
	defer restore()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		if _, ok := <-sigs; ok {
			restore()
			os.Exit(130)
		}
	}()

	io.WriteString(tty, enterScreen)
	p := newPicker(sessions, PageSize)
	buf := make([]byte, 32)
	for {
		p.render(tty, termWidth(tty))
		n, err := tty.Read(buf)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, nil
			}
			return nil, fmt.Errorf("read key: %w", err)
		}
		if done, chosen := p.handle(parseKey(buf[:n])); done {
			return chosen, nil
		}
	}
}

func resume(s Session, stderr io.Writer) error {
	bin, err := exec.LookPath("claude")
	if err != nil {
		return fmt.Errorf("find claude on PATH: %w", err)
	}

	where, _ := os.Getwd()
	if s.CWD != "" {
		if err := os.Chdir(s.CWD); err != nil {
			fmt.Fprintf(stderr, "warning: cannot open %s (%v); resuming from %s\n", s.CWD, err, where)
		} else {
			where = s.CWD
		}
	}

	title := s.Title
	if title == "" {
		title = untitled
	}
	fmt.Fprintf(stderr, "Resuming %q (%s) in %s\n", title, s.ID, shortDir(where))
	return execProcess(bin, []string{"claude", "--resume", s.ID}, os.Environ())
}

func stty(tty *os.File, args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = tty
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func termWidth(tty *os.File) int {
	out, err := stty(tty, "size")
	if err != nil {
		return defaultWidth
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return defaultWidth
	}
	cols, err := strconv.Atoi(fields[1])
	if err != nil || cols <= 0 {
		return defaultWidth
	}
	return cols
}
