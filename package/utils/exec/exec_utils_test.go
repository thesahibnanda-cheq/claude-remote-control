package execUtils

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecuteSingleCommand_Output(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.log"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	t.Setenv("EXEC_UTILS_DIR", dir)

	tests := []struct {
		name       string
		req        ExecuteSingleCommandRequest
		wantOutput string
		wantError  string
	}{
		{"and operator", ExecuteSingleCommandRequest{Command: "echo one && echo two"}, "one\ntwo\n", ""},
		{"or operator", ExecuteSingleCommandRequest{Command: "false || echo fallback"}, "fallback\n", ""},
		{"pipe", ExecuteSingleCommandRequest{Command: "printf 'b\\na\\n' | sort"}, "a\nb\n", ""},
		{"glob and variable", ExecuteSingleCommandRequest{Command: `cd "$EXEC_UTILS_DIR" && echo *.txt`}, "a.txt b.txt\n", ""},
		{"command substitution", ExecuteSingleCommandRequest{Command: "echo $(echo inner)"}, "inner\n", ""},
		{"subshell without args", ExecuteSingleCommandRequest{Command: "(echo one; echo two)"}, "one\ntwo\n", ""},
		{"separate streams", ExecuteSingleCommandRequest{Command: "echo out; echo problem >&2"}, "out\n", "problem\n"},
		{"args", ExecuteSingleCommandRequest{Command: "printf", Args: []string{"[%s]", "a b", "c"}}, "[a b][c]", ""},
		{"args are not interpreted", ExecuteSingleCommandRequest{Command: "echo", Args: []string{"$HOME && echo injected; *"}}, "$HOME && echo injected; *\n", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExecuteSingleCommand(context.Background(), tt.req)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.OutputResponse != tt.wantOutput {
				t.Errorf("output: got %q, want %q", got.OutputResponse, tt.wantOutput)
			}
			if got.ErrorResponse != tt.wantError {
				t.Errorf("error output: got %q, want %q", got.ErrorResponse, tt.wantError)
			}
		})
	}
}

func TestExecuteSingleCommand_ArgsNeverRunAsCommand(t *testing.T) {
	for name, command := range map[string]string{
		"trailing newline":   "printf x\n",
		"trailing semicolon": "printf x;",
		"trailing and":       "true &&",
		"empty command":      "",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
				Command: command,
				Args:    []string{"echo", "injected"},
			})
			if err == nil {
				t.Error("expected an error, got none")
			}
			if got.OutputResponse != "" {
				t.Errorf("got output %q, want none", got.OutputResponse)
			}
		})
	}
}

func TestExecuteSingleCommand_Stdin(t *testing.T) {
	message := "line one\n$HOME && echo injected; *\nआशा;"

	t.Run("with args", func(t *testing.T) {
		got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
			Command: "cat",
			Args:    []string{"-"},
			Stdin:   message,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.OutputResponse != message {
			t.Errorf("got %q, want %q", got.OutputResponse, message)
		}
	})

	t.Run("through shell pipe", func(t *testing.T) {
		got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
			Command: "cat | tr a-z A-Z",
			Stdin:   "hello",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.OutputResponse != "HELLO" {
			t.Errorf("got %q, want %q", got.OutputResponse, "HELLO")
		}
	})

	t.Run("empty stdin does not block", func(t *testing.T) {
		got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
			Command: "cat; echo done",
			Timeout: 2 * time.Second,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.OutputResponse != "done\n" {
			t.Errorf("got %q, want %q", got.OutputResponse, "done\n")
		}
	})

	t.Run("large unread stdin is not an error", func(t *testing.T) {
		_, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
			Command: "true",
			Stdin:   strings.Repeat("x", 1<<20),
		})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestExecuteSingleCommand_FailureKeepsOutputAndExitCode(t *testing.T) {
	got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{Command: "echo partial && exit 3"})

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("got error %v, want an exit error", err)
	}
	if exitErr.ExitCode() != 3 {
		t.Errorf("got exit code %d, want 3", exitErr.ExitCode())
	}
	if got.OutputResponse != "partial\n" {
		t.Errorf("got output %q, want %q", got.OutputResponse, "partial\n")
	}
}

func TestExecuteSingleCommand_TimeoutStopsWholeCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	t.Setenv("EXEC_UTILS_MARKER", marker)

	start := time.Now()
	got, err := ExecuteSingleCommand(context.Background(), ExecuteSingleCommandRequest{
		Command: `echo started; (sleep 2; touch "$EXEC_UTILS_MARKER"); echo finished`,
		Timeout: 300 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got error %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("took %v, want it stopped near the 300ms timeout", elapsed)
	}
	if got.OutputResponse != "started\n" {
		t.Errorf("got output %q, want %q", got.OutputResponse, "started\n")
	}

	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("child process kept running after the timeout")
	}
}

func TestExecuteSingleCommand_KeepsRunningAfterCallerCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	got, err := ExecuteSingleCommand(ctx, ExecuteSingleCommandRequest{Command: "sleep 0.5; echo finished"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("caller context was not cancelled while the command ran")
	}
	if got.OutputResponse != "finished\n" {
		t.Errorf("got output %q, want %q", got.OutputResponse, "finished\n")
	}
}
