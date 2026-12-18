package whisperService

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	execUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/exec"
)

const (
	_defaultProgram = "whisper-server"
	_host           = "127.0.0.1"
	_readyTimeout   = time.Minute
	_pollDelay      = 200 * time.Millisecond
	_probeTimeout   = time.Second
	_watchdog       = `parent=$1
shift
"$@" &
child=$!
end_child() {
	kill "$child" 2>/dev/null
	tries=0
	while kill -0 "$child" 2>/dev/null && [ "$tries" -lt 30 ]; do
		sleep 0.1
		tries=$((tries + 1))
	done
	kill -9 "$child" 2>/dev/null
}
(while kill -0 "$parent" 2>/dev/null; do sleep 1; done; end_child) >/dev/null 2>&1 &
watcher=$!
trap 'kill "$watcher" 2>/dev/null; end_child; exit 143' TERM INT HUP
wait "$child"
status=$?
kill "$watcher" 2>/dev/null
exit "$status"`
)

var (
	ErrProgramNotFound = errors.New("whisper-server is not installed, install it with: brew install whisper.cpp")
	ErrModelNotFound   = errors.New("the whisper model file was not found")
	ErrServerStopped   = errors.New("whisper-server stopped before it was ready")
	ErrServerTimeout   = errors.New("whisper-server did not start in time")
)

type Service interface {
	Start(ctx context.Context) (*Server, error)
}

type Config struct {
	Program   string
	ModelPath string
	Language  string
	Threads   int
}

type service struct {
	config       Config
	readyTimeout time.Duration
	pollDelay    time.Duration
}

func NewService(config Config) Service {
	return &service{config: withDefaults(config), readyTimeout: _readyTimeout, pollDelay: _pollDelay}
}

type Server struct {
	URL     string
	process *execUtils.Process
}

func (s *Server) Done() <-chan struct{} {
	return s.process.Done()
}

func (s *Server) Stop() {
	s.process.Stop()
}

func withDefaults(config Config) Config {
	if config.Program == "" {
		config.Program = _defaultProgram
	}
	return config
}

func (s *service) Start(ctx context.Context) (*Server, error) {
	program, err := exec.LookPath(s.config.Program)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrProgramNotFound, s.config.Program)
	}
	if info, err := os.Stat(s.config.ModelPath); s.config.ModelPath == "" || err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q", ErrModelNotFound, s.config.ModelPath)
	}
	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("find a free port for whisper-server: %w", err)
	}

	output := &lastLine{}
	watched := append([]string{"-c", _watchdog, "whisper-watchdog", strconv.Itoa(os.Getpid()), program}, s.arguments(port)...)
	process, err := execUtils.StartProcess(execUtils.StartProcessRequest{Command: "/bin/sh", Args: watched, OnLine: output.set})
	if err != nil {
		return nil, fmt.Errorf("start whisper-server: %w", err)
	}
	server := &Server{URL: "http://" + net.JoinHostPort(_host, strconv.Itoa(port)), process: process}
	if err := s.waitUntilReady(ctx, server, output); err != nil {
		process.Stop()
		return nil, err
	}
	return server, nil
}

func (s *service) arguments(port int) []string {
	args := []string{"-m", s.config.ModelPath, "--host", _host, "--port", strconv.Itoa(port)}
	if s.config.Language != "" {
		args = append(args, "-l", s.config.Language)
	}
	if s.config.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(s.config.Threads))
	}
	return args
}

func (s *service) waitUntilReady(ctx context.Context, server *Server, output *lastLine) error {
	deadline := time.NewTimer(s.readyTimeout)
	defer deadline.Stop()
	poll := time.NewTicker(s.pollDelay)
	defer poll.Stop()
	for {
		select {
		case <-server.Done():
			return fmt.Errorf("%w: %s", ErrServerStopped, output.get())
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return ErrServerTimeout
		case <-poll.C:
			if answers(ctx, server.URL) {
				return s.checkStillRunning(server, output)
			}
		}
	}
}

func (s *service) checkStillRunning(server *Server, output *lastLine) error {
	select {
	case <-server.Done():
		return fmt.Errorf("%w: %s", ErrServerStopped, output.get())
	default:
		return nil
	}
}

func answers(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, _probeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode < http.StatusInternalServerError
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(_host, "0"))
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

type lastLine struct {
	mu   sync.Mutex
	line string
}

func (l *lastLine) set(line string) {
	if line == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.line = line
}

func (l *lastLine) get() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}
