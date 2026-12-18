package execUtils

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const _stopTimeout = 5 * time.Second

type StartProcessRequest struct {
	Command string
	Args    []string
	OnLine  func(line string)
}

type Process struct {
	pid      int
	done     chan struct{}
	stopOnce sync.Once
}

func StartProcess(req StartProcessRequest) (*Process, error) {
	output, input := io.Pipe()
	cmd := exec.Command(req.Command, req.Args...)
	cmd.Stdout = input
	cmd.Stderr = input
	cmd.WaitDelay = _outputWaitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	process := &Process{pid: cmd.Process.Pid, done: make(chan struct{})}
	linesRead := make(chan struct{})
	go func() {
		defer close(linesRead)
		readLines(output, req.OnLine)
	}()
	go func() {
		_ = cmd.Wait()
		_ = input.Close()
		<-linesRead
		close(process.done)
	}()
	return process, nil
}

func (p *Process) Done() <-chan struct{} {
	return p.done
}

func (p *Process) Stop() {
	p.stopOnce.Do(func() {
		_ = syscall.Kill(-p.pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(_stopTimeout):
			_ = syscall.Kill(-p.pid, syscall.SIGKILL)
		}
	})
}

func readLines(output io.Reader, onLine func(line string)) {
	reader := bufio.NewReader(output)
	for {
		line, err := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if onLine != nil && (err == nil || line != "") {
			onLine(line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_, _ = io.Copy(io.Discard, reader)
			}
			return
		}
	}
}
