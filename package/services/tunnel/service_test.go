package tunnelService

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func installCloudflared(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args")
	content := "#!/bin/sh\necho \"$*\" > '" + argsPath + "'\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "cloudflared"), []byte(content), 0o700); err != nil {
		t.Fatalf("write fake cloudflared: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsPath
}

const connected = `echo "INF Requesting new quick Tunnel on https://api.trycloudflare.com..." >&2
echo "INF |  https://four-random-words-here.trycloudflare.com  |" >&2
echo "INF Registered tunnel connection connIndex=0" >&2`

func TestStart(t *testing.T) {
	argsPath := installCloudflared(t, connected+"\nexec sleep 60")
	var hosts []string
	starter := &service{connectTimeout: 5 * time.Second, publishTimeout: 5 * time.Second, publishDelay: time.Millisecond, isPublished: func(_ context.Context, host string) bool {
		hosts = append(hosts, host)
		return len(hosts) == 3
	}}
	tunnel, err := starter.Start(context.Background(), 7777)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "https://four-random-words-here.trycloudflare.com"; tunnel.URL != want {
		t.Errorf("got url %q, want %q", tunnel.URL, want)
	}
	if len(hosts) != 3 || hosts[0] != "four-random-words-here.trycloudflare.com" {
		t.Errorf("got address checks %v, want 3 for the new host", hosts)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	if want := "tunnel --no-autoupdate --url http://127.0.0.1:7777\n"; string(args) != want {
		t.Errorf("got args %q, want %q", args, want)
	}

	select {
	case <-tunnel.Done():
		t.Fatal("the tunnel stopped by itself")
	case <-time.After(200 * time.Millisecond):
	}
	tunnel.Stop()
	select {
	case <-tunnel.Done():
	case <-time.After(5 * time.Second):
		t.Error("the tunnel did not stop")
	}
}

func TestStart_Failures(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   error
	}{
		{"exits before connecting", `echo "ERR failed to request quick Tunnel: no network" >&2; exit 1`, ErrTunnelStopped},
		{"never connects", `echo "INF https://slow.trycloudflare.com" >&2; exec sleep 60`, ErrTunnelTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installCloudflared(t, tt.script)
			starter := &service{connectTimeout: time.Second}
			if _, err := starter.Start(context.Background(), 7777); !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
		})
	}
}

func TestStart_ContinuesWhenTheAddressCannotBeChecked(t *testing.T) {
	installCloudflared(t, connected+"\nexec sleep 60")
	starter := &service{connectTimeout: 5 * time.Second, publishTimeout: 100 * time.Millisecond, publishDelay: 10 * time.Millisecond, isPublished: func(context.Context, string) bool { return false }}
	tunnel, err := starter.Start(context.Background(), 7777)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tunnel.Stop()
}

func TestStart_Cancelled(t *testing.T) {
	installCloudflared(t, "exec sleep 60")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := NewService().Start(ctx, 7777); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want %v", err, context.Canceled)
	}
}
