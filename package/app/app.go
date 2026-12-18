package remoteApp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	httpServer "github.com/thesahibnanda-cheq/claude-remote-control/package/server"
	providerService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/provider"
	receiverService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/receiver"
	tunnelService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/tunnel"
	execUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/exec"
)

const (
	_refreshDelay    = 3 * time.Second
	_shutdownTimeout = 5 * time.Second
	_readTimeout     = 30 * time.Second
	_headerTimeout   = 10 * time.Second
)

var ErrPortInUse = errors.New("remote control is already running, or another program is using its port")

var _requiredPrograms = map[string]string{
	"claude":      "Install Claude Code first.",
	"tmux":        "Install it with: brew install tmux",
	"cloudflared": "Install it with: brew install cloudflared",
}

type tunnel struct {
	url  string
	done <-chan struct{}
	stop func()
}

type App struct {
	Port            int
	WhisperModel    string
	WhisperLanguage string
	provider        providerService.Service
	receiver        receiverService.Service
	input           io.Reader
	output          io.Writer
	startTunnel     func(ctx context.Context, port int) (tunnel, error)
	copyText        func(ctx context.Context, text string) error
	attach          func(ctx context.Context, tmuxSession string)
	decorate        func(ctx context.Context, tmuxSession, status string)
	keepAwake       func() (stop func())
	startSpeech     func(ctx context.Context) (speech, error)
	refreshDelay    time.Duration
}

func New(port int) *App {
	app := &App{
		Port:         port,
		provider:     providerService.NewService(),
		receiver:     receiverService.NewService(),
		input:        os.Stdin,
		output:       os.Stdout,
		startTunnel:  startCloudflared,
		copyText:     copyToClipboard,
		attach:       attachTerminal,
		decorate:     decorateTmux,
		keepAwake:    startCaffeinate,
		refreshDelay: _refreshDelay,
	}
	app.startSpeech = app.startWhisper
	return app
}

func CheckPrograms() error {
	var missing []error
	for name, help := range _requiredPrograms {
		if _, err := exec.LookPath(name); err != nil {
			missing = append(missing, fmt.Errorf("%s is not installed. %s", name, help))
		}
	}
	return errors.Join(missing...)
}

func (a *App) Run(ctx context.Context, sessionID string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", portText(a.Port)))
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("%w (%d)", ErrPortInUse, a.Port)
	}
	if err != nil {
		return fmt.Errorf("start server: %w", err)
	}
	key, err := httpServer.NewSecret()
	if err != nil {
		_ = listener.Close()
		return err
	}
	remote, err := httpServer.New(httpServer.Config{Provider: a.provider, Receiver: a.receiver, Key: key, Port: a.Port})
	if err != nil {
		_ = listener.Close()
		return err
	}
	server := &http.Server{Handler: remote.Handler(), ReadTimeout: _readTimeout, ReadHeaderTimeout: _headerTimeout, ErrorLog: log.Default()}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("server stopped: %v", err)
		}
	}()
	defer stopServer(server)
	stopSpeech := a.runSpeech(ctx, remote)
	defer stopSpeech()

	a.print("Creating your link…")
	link, err := a.startTunnel(ctx, a.Port)
	if err != nil {
		return err
	}
	defer link.stop()
	publicURL, err := url.Parse(link.url)
	if err != nil {
		return fmt.Errorf("read link: %w", err)
	}
	remote.SetPublicHost(publicURL.Host)
	defer a.keepAwake()()

	tmuxSession := ""
	if sessionID != "" {
		a.print("Opening the chat…")
		if tmuxSession, err = a.openSession(ctx, sessionID); err != nil {
			return err
		}
	}

	address := link.url + "/" + url.PathEscape(sessionID) + "#key=" + key
	copied := "Link copied. Anyone with this link can use Claude on this Mac:"
	if err := a.copyText(ctx, address); err != nil {
		log.Printf("copy link: %v", err)
		copied = "Copy this link. Anyone with it can use Claude on this Mac:"
	}
	a.print(copied + "\n" + address)

	watching, stopWatching := context.WithCancel(ctx)
	go a.watch(watching, tmuxSession, link.done)
	if tmuxSession != "" {
		a.decorate(ctx, tmuxSession, "Remote control on, link copied")
		a.attach(ctx, tmuxSession)
	}
	if a.isRunning(ctx, tmuxSession) && ctx.Err() == nil {
		a.print("Remote control is on. Press Ctrl+C to stop it and close its chats.\n" + address)
		a.waitUntilStopped(ctx, tmuxSession)
	}
	stopWatching()

	ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), _shutdownTimeout)
	defer cancel()
	a.receiver.OpenedSessions(ending)
	if err := a.receiver.CloseOpenedSessions(ending); err != nil {
		log.Printf("close chats: %v", err)
	}
	for _, session := range a.receiver.OpenedSessions(ending) {
		a.print("\nSession ID: " + session.SessionID + "\nResume with: claude --resume " + session.SessionID + "\nContinue from phone: claude --remoteControl " + session.SessionID)
	}
	return nil
}

func (a *App) openSession(ctx context.Context, sessionID string) (string, error) {
	opened, err := a.receiver.TakeOverSession(ctx, receiverService.TakeOverSessionRequest{SessionID: sessionID})
	if errors.Is(err, receiverService.ErrSessionBusy) {
		_, _ = fmt.Fprint(a.output, "Claude is working on this chat in another terminal. Close it there and lose the current step? [y/N] ")
		if !a.isConfirmed() {
			return "", err
		}
		opened, err = a.receiver.TakeOverSession(ctx, receiverService.TakeOverSessionRequest{SessionID: sessionID, IsInterruptAllowed: true})
	}
	if errors.Is(err, receiverService.ErrClaudeNotReady) && opened.TmuxSession != "" {
		err = nil
	}
	return opened.TmuxSession, err
}

func (a *App) isConfirmed() bool {
	answer, _ := bufio.NewReader(a.input).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func (a *App) watch(ctx context.Context, tmuxSession string, tunnelDone <-chan struct{}) {
	ticker := time.NewTicker(a.refreshDelay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.receiver.OpenedSessions(ctx)
		case <-tunnelDone:
			tunnelDone = nil
			log.Print("cloudflared stopped")
			if tmuxSession == "" || !a.isRunning(ctx, tmuxSession) {
				a.print("The link stopped working. Stop with Ctrl+C and start again for a new one.")
				continue
			}
			a.decorate(ctx, tmuxSession, "Remote link stopped working")
		}
	}
}

func (a *App) isRunning(ctx context.Context, tmuxSession string) bool {
	if tmuxSession == "" {
		return true
	}
	for _, session := range a.receiver.OpenedSessions(ctx) {
		if session.TmuxSession == tmuxSession {
			return session.IsOpen
		}
	}
	return false
}

func (a *App) waitUntilStopped(ctx context.Context, tmuxSession string) {
	ticker := time.NewTicker(a.refreshDelay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !a.isRunning(ctx, tmuxSession) {
				return
			}
		}
	}
}

func (a *App) print(text string) {
	_, _ = fmt.Fprintln(a.output, text)
}

func portText(port int) string {
	return strconv.Itoa(port)
}

func stopServer(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), _shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
	}
}

func startCloudflared(ctx context.Context, port int) (tunnel, error) {
	started, err := tunnelService.NewService().Start(ctx, port)
	if err != nil {
		return tunnel{}, err
	}
	return tunnel{url: started.URL, done: started.Done(), stop: started.Stop}, nil
}

func copyToClipboard(ctx context.Context, text string) error {
	_, err := execUtils.ExecuteSingleCommand(ctx, execUtils.ExecuteSingleCommandRequest{Command: "pbcopy", Stdin: text})
	return err
}

func startCaffeinate() func() {
	process, err := execUtils.StartProcess(execUtils.StartProcessRequest{
		Command: "caffeinate", Args: []string{"-i", "-s", "-w", strconv.Itoa(os.Getpid())},
	})
	if err != nil {
		log.Printf("keep awake: %v", err)
		return func() {}
	}
	return process.Stop
}

func attachTerminal(ctx context.Context, tmuxSession string) {
	cmd := exec.CommandContext(ctx, "tmux", "attach-session", "-t", "="+tmuxSession)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	if err := cmd.Run(); err != nil {
		log.Printf("show chat: %v", err)
	}
}

func decorateTmux(ctx context.Context, tmuxSession, status string) {
	for _, option := range [][]string{{"mouse", "on"}, {"status-right-length", "60"}, {"status-right", status + " "}} {
		_, err := execUtils.ExecuteSingleCommand(ctx, execUtils.ExecuteSingleCommandRequest{
			Command: "tmux", Args: []string{"set-option", "-t", "=" + tmuxSession + ":", option[0], option[1]},
		})
		if err != nil {
			log.Printf("set tmux option: %v", err)
		}
	}
}
