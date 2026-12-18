package whisperService

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	_fakeModeVariable  = "FAKE_WHISPER_MODE"
	_fakeArgsVariable  = "FAKE_WHISPER_ARGS"
	_fakeAppVariable   = "FAKE_APP_PROGRAM"
	_fakeModelVariable = "FAKE_APP_MODEL"
)

func runFakeApp(program, model string) {
	server, err := NewService(Config{Program: program, ModelPath: model}).Start(context.Background())
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	fmt.Println(server.URL)
	time.Sleep(time.Hour)
}

func TestMain(m *testing.M) {
	if mode := os.Getenv(_fakeModeVariable); mode != "" {
		runFakeWhisper(mode, os.Getenv(_fakeArgsVariable))
		return
	}
	if program := os.Getenv(_fakeAppVariable); program != "" {
		runFakeApp(program, os.Getenv(_fakeModelVariable))
		return
	}
	os.Exit(m.Run())
}

func runFakeWhisper(mode, argsPath string) {
	_ = os.WriteFile(argsPath, []byte(strings.Join(os.Args[1:], " ")), 0o600)
	switch mode {
	case "exit":
		fmt.Println("whisper_init_from_file: failed to load model")
		os.Exit(1)
	case "hang":
		time.Sleep(time.Hour)
	case "serve", "stubborn":
		if mode == "stubborn" {
			signal.Ignore(syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
		}
		port := ""
		for i, arg := range os.Args {
			if arg == "--port" && i+1 < len(os.Args) {
				port = os.Args[i+1]
			}
		}
		fmt.Println("whisper server listening at http://127.0.0.1:" + port)
		_ = http.ListenAndServe("127.0.0.1:"+port, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("whisper"))
		}))
	}
}

type fakeInstall struct {
	program  string
	model    string
	argsPath string
}

func installFake(t *testing.T, mode string) fakeInstall {
	t.Helper()
	folder := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find test binary: %v", err)
	}
	install := fakeInstall{
		program:  filepath.Join(folder, "whisper-server"),
		model:    filepath.Join(folder, "ggml-base.en.bin"),
		argsPath: filepath.Join(folder, "args"),
	}
	script := fmt.Sprintf("#!/bin/sh\n%s='%s' %s='%s' exec '%s' \"$@\"\n", _fakeModeVariable, mode, _fakeArgsVariable, install.argsPath, executable)
	if err := os.WriteFile(install.program, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake program: %v", err)
	}
	if err := os.WriteFile(install.model, []byte("model"), 0o600); err != nil {
		t.Fatalf("write fake model: %v", err)
	}
	return install
}

func isListening(url string) bool {
	client := http.Client{Timeout: time.Second}
	response, err := client.Get(url)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return true
}

func TestStart_ServesUntilStopped(t *testing.T) {
	install := installFake(t, "serve")
	server, err := NewService(Config{Program: install.program, ModelPath: install.model, Language: "auto", Threads: 2}).Start(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(server.URL, "http://127.0.0.1:") || !isListening(server.URL) {
		t.Errorf("got address %q, want a local address that answers", server.URL)
	}
	args, _ := os.ReadFile(install.argsPath)
	for _, want := range []string{"-m " + install.model, "--host 127.0.0.1", "--port ", "-l auto", "-t 2"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("got arguments %q, want them to contain %q", args, want)
		}
	}

	server.Stop()
	server.Stop()
	select {
	case <-server.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the process did not end after Stop")
	}
	if isListening(server.URL) {
		t.Error("the server still answers after Stop")
	}
}

func TestStart_LeavesOutOptionalArguments(t *testing.T) {
	install := installFake(t, "serve")
	server, err := NewService(Config{Program: install.program, ModelPath: install.model}).Start(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer server.Stop()
	args, _ := os.ReadFile(install.argsPath)
	if strings.Contains(string(args), "-l ") || strings.Contains(string(args), "-t ") {
		t.Errorf("got arguments %q, want no language or thread count", args)
	}
}

func TestStart_Failures(t *testing.T) {
	tests := []struct {
		name    string
		mode    string
		program func(install fakeInstall) string
		model   func(install fakeInstall) string
		wantErr error
		wantMsg string
	}{
		{"program missing", "serve", func(fakeInstall) string { return "no-such-whisper-server" }, nil, ErrProgramNotFound, ""},
		{"model missing", "serve", nil, func(install fakeInstall) string { return install.model + ".missing" }, ErrModelNotFound, ""},
		{"model is a folder", "serve", nil, func(install fakeInstall) string { return filepath.Dir(install.model) }, ErrModelNotFound, ""},
		{"no model given", "serve", nil, func(fakeInstall) string { return "" }, ErrModelNotFound, ""},
		{"server ends at once", "exit", nil, nil, ErrServerStopped, "failed to load model"},
		{"server never answers", "hang", nil, nil, ErrServerTimeout, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			install := installFake(t, tt.mode)
			config := Config{Program: install.program, ModelPath: install.model}
			if tt.program != nil {
				config.Program = tt.program(install)
			}
			if tt.model != nil {
				config.ModelPath = tt.model(install)
			}
			service := &service{config: withDefaults(config), readyTimeout: 500 * time.Millisecond, pollDelay: 50 * time.Millisecond}
			server, err := service.Start(context.Background())
			if !errors.Is(err, tt.wantErr) || !strings.Contains(fmt.Sprint(err), tt.wantMsg) {
				t.Errorf("got %v, want %v containing %q", err, tt.wantErr, tt.wantMsg)
			}
			if server != nil {
				t.Errorf("got a server %+v, want none", server)
				server.Stop()
			}
		})
	}
}

func TestStart_StopsTheProcessWhenCancelled(t *testing.T) {
	install := installFake(t, "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := NewService(Config{Program: install.program, ModelPath: install.model}).Start(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got error %v, want %v", err, context.DeadlineExceeded)
	}
	if took := time.Since(started); took > 4*time.Second {
		t.Errorf("took %v, want Start to give up soon after the cancel", took)
	}
	if output, _ := os.ReadFile(install.argsPath); len(output) == 0 {
		t.Fatal("the fake server never started")
	}
	time.Sleep(200 * time.Millisecond)
	if isProcessRunning(install.model) {
		t.Error("the fake server is still running after the cancel")
	}
}

func isProcessRunning(marker string) bool {
	output, err := exec.Command("pgrep", "-f", marker).Output()
	return err == nil && strings.TrimSpace(string(output)) != ""
}

func TestFreePort(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("port %d is not free: %v", port, err)
	}
	_ = listener.Close()
}

func TestStart_ServerEndsWhenTheAppIsKilled(t *testing.T) {
	install := installFake(t, "serve")
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find test binary: %v", err)
	}
	app := exec.Command(executable)
	app.Env = append(os.Environ(), _fakeAppVariable+"="+install.program, _fakeModelVariable+"="+install.model)
	output, err := app.StdoutPipe()
	if err != nil {
		t.Fatalf("read app output: %v", err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start app: %v", err)
	}
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://") {
		_ = app.Process.Kill()
		t.Fatalf("app did not start whisper: %q %v", line, err)
	}
	url := strings.TrimSpace(line)
	if !isListening(url) {
		t.Fatalf("whisper at %s does not answer", url)
	}

	if err := app.Process.Kill(); err != nil {
		t.Fatalf("kill app: %v", err)
	}
	_ = app.Wait()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !isListening(url) && !isProcessRunning(install.model) {
			return
		}
	}
	t.Error("whisper-server kept running after the app was killed")
}

func TestStop_EndsAServerThatIgnoresTheStopSignal(t *testing.T) {
	install := installFake(t, "stubborn")
	server, err := NewService(Config{Program: install.program, ModelPath: install.model}).Start(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	started := time.Now()
	server.Stop()
	select {
	case <-server.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not end the server")
	}
	if took := time.Since(started); took > 8*time.Second {
		t.Errorf("Stop took %v", took)
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !isListening(server.URL) && !isProcessRunning(install.model) {
			return
		}
	}
	t.Error("the server that ignores the stop signal is still running")
}
