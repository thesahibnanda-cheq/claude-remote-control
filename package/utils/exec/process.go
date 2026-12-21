package execUtils

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	_stopTimeout       = 5 * time.Second
	_killRetryInterval = 20 * time.Millisecond
)

type StartProcessRequest struct {
	Command string
	Args    []string
	OnLine  func(line string)
}

type Process struct {
	pid      int
	exited   chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

func StartProcess(req StartProcessRequest) (*Process, error) {
	output, input, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(req.Command, req.Args...)
	cmd.Stdout = input
	cmd.Stderr = input
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	startErr := cmd.Start()
	_ = input.Close()
	if startErr != nil {
		_ = output.Close()
		return nil, startErr
	}

	process := &Process{pid: cmd.Process.Pid, exited: make(chan struct{}), done: make(chan struct{})}
	linesRead := make(chan struct{})
	go func() {
		defer close(linesRead)
		readLines(output, req.OnLine)
	}()
	go func() {
		_ = cmd.Wait()
		close(process.exited)
		outputDeadline := time.NewTimer(_outputWaitDelay)
		select {
		case <-linesRead:
		case <-outputDeadline.C:
		}
		outputDeadline.Stop()
		_ = output.Close()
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
		case <-p.exited:
			p.killGroupUntilDone()
		case <-time.After(_stopTimeout):
			_ = syscall.Kill(-p.pid, syscall.SIGKILL)
		}
	})
}

func (p *Process) killGroupUntilDone() {
	retry := time.NewTicker(_killRetryInterval)
	defer retry.Stop()
	for {
		_ = syscall.Kill(-p.pid, syscall.SIGKILL)
		select {
		case <-p.done:
			return
		case <-retry.C:
		}
	}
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
