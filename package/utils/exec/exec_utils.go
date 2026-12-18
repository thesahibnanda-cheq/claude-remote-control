package execUtils

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	_defaultTimeout  = 10 * time.Second
	_outputWaitDelay = time.Second
)

type ExecuteSingleCommandRequest struct {
	Command string
	Args    []string
	Stdin   string
	Timeout time.Duration
}

type ExecuteSingleCommandResponse struct {
	OutputResponse string
	ErrorResponse  string
}

func ExecuteSingleCommand(ctx context.Context, req ExecuteSingleCommandRequest) (ExecuteSingleCommandResponse, error) {
	timeout := _defaultTimeout
	if req.Timeout > 0 {
		timeout = req.Timeout
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	name, args := "sh", []string{"-c", req.Command}
	if len(req.Args) > 0 {
		name, args = req.Command, req.Args
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(req.Stdin)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = _outputWaitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return ExecuteSingleCommandResponse{
		OutputResponse: stdout.String(),
		ErrorResponse:  stderr.String(),
	}, err
}
