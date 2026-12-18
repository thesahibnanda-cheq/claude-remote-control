package tunnelService

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	execUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/exec"
)

const (
	_connectTimeout   = 45 * time.Second
	_publishTimeout   = 60 * time.Second
	_publishDelay     = time.Second
	_lookupTimeout    = 3 * time.Second
	_tunnelDomain     = "trycloudflare.com"
	_connectedMessage = "Registered tunnel connection"
	_apiHost          = "https://api.trycloudflare.com"
)

var (
	ErrTunnelStopped = errors.New("cloudflared stopped before the link was ready")
	ErrTunnelTimeout = errors.New("cloudflared did not connect in time")
)

var _urlPattern = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

type Service interface {
	Start(ctx context.Context, port int) (*Tunnel, error)
}

type service struct {
	connectTimeout time.Duration
	publishTimeout time.Duration
	publishDelay   time.Duration
	isPublished    func(ctx context.Context, host string) bool
}

func NewService() Service {
	return &service{connectTimeout: _connectTimeout, publishTimeout: _publishTimeout, publishDelay: _publishDelay, isPublished: isPublished}
}

type Tunnel struct {
	URL     string
	process *execUtils.Process
}

func (t *Tunnel) Done() <-chan struct{} {
	return t.process.Done()
}

func (t *Tunnel) Stop() {
	t.process.Stop()
}

func (s *service) Start(ctx context.Context, port int) (*Tunnel, error) {
	var mu sync.Mutex
	var url, lastLine string
	ready := make(chan string, 1)
	isReady := false
	onLine := func(line string) {
		mu.Lock()
		defer mu.Unlock()
		lastLine = line
		if found := _urlPattern.FindString(line); found != "" && found != _apiHost {
			url = found
		}
		if strings.Contains(line, _connectedMessage) && url != "" && !isReady {
			isReady = true
			ready <- url
		}
	}

	process, err := execUtils.StartProcess(execUtils.StartProcessRequest{
		Command: "cloudflared",
		Args:    []string{"tunnel", "--no-autoupdate", "--url", "http://127.0.0.1:" + strconv.Itoa(port)},
		OnLine:  onLine,
	})
	if err != nil {
		return nil, fmt.Errorf("start cloudflared: %w", err)
	}

	select {
	case url := <-ready:
		if err := s.waitUntilPublished(ctx, strings.TrimPrefix(url, "https://")); err != nil {
			process.Stop()
			return nil, err
		}
		return &Tunnel{URL: url, process: process}, nil
	case <-process.Done():
		mu.Lock()
		defer mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrTunnelStopped, lastLine)
	case <-time.After(s.connectTimeout):
		process.Stop()
		return nil, ErrTunnelTimeout
	case <-ctx.Done():
		process.Stop()
		return nil, ctx.Err()
	}
}

func (s *service) waitUntilPublished(ctx context.Context, host string) error {
	for deadline := time.Now().Add(s.publishTimeout); time.Now().Before(deadline); {
		if s.isPublished(ctx, host) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.publishDelay):
		}
	}
	log.Print("could not confirm that the link is reachable yet")
	return nil
}

func isPublished(ctx context.Context, host string) bool {
	ctx, cancel := context.WithTimeout(ctx, _lookupTimeout)
	defer cancel()
	servers, err := net.DefaultResolver.LookupNS(ctx, _tunnelDomain)
	if err != nil || len(servers) == 0 {
		return false
	}
	authoritative := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(servers[0].Host, "53"))
		},
	}
	addresses, err := authoritative.LookupHost(ctx, host+".")
	return err == nil && len(addresses) > 0
}
