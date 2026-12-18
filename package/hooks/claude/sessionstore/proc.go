package claudeSessionStore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const maxAncestorDepth = 5

func ProcessAlive(ctx context.Context, pid int, procStart string) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return false
	}
	if procStart == "" {
		return true
	}
	current, err := ProcessStart(ctx, pid)
	if err != nil {
		return true
	}
	return current == procStart
}

func ProcessStart(ctx context.Context, pid int) (string, error) {
	return psField(ctx, pid, "lstart=")
}

func ClaudePID(ctx context.Context) int {
	parent := os.Getppid()
	pid := parent
	for range maxAncestorDepth {
		if pid <= 1 {
			break
		}
		if comm, err := psField(ctx, pid, "comm="); err == nil && strings.Contains(strings.ToLower(filepath.Base(comm)), "claude") {
			return pid
		}
		ppid, err := psField(ctx, pid, "ppid=")
		if err != nil {
			break
		}
		next, err := strconv.Atoi(ppid)
		if err != nil || next == pid {
			break
		}
		pid = next
	}
	return parent
}

func psField(ctx context.Context, pid int, field string) (string, error) {
	cmd := exec.CommandContext(ctx, "ps", "-o", field, "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ps %s for pid %d: %w", field, pid, err)
	}
	value := strings.Join(strings.Fields(string(out)), " ")
	if value == "" {
		return "", fmt.Errorf("ps %s for pid %d: empty output", field, pid)
	}
	return value, nil
}
