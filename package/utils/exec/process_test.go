package execUtils

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func waitForExit(t *testing.T, process *Process) {
	t.Helper()
	select {
	case <-process.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the process did not exit")
	}
}

func TestStartProcess_ReportsLinesFromBothStreams(t *testing.T) {
	var lines []string
	process, err := StartProcess(StartProcessRequest{
		Command: "sh",
		Args:    []string{"-c", "echo one; echo two >&2; printf three"},
		OnLine:  func(line string) { lines = append(lines, line) },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	waitForExit(t, process)
	if want := []string{"one", "two", "three"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("got lines %q, want %q", lines, want)
	}
}

func TestStartProcess_LongLineDoesNotBlock(t *testing.T) {
	longest := 0
	process, err := StartProcess(StartProcessRequest{
		Command: "sh",
		Args:    []string{"-c", "head -c 3000000 /dev/zero | tr '\\0' x; echo; echo end"},
		OnLine:  func(line string) { longest = max(longest, len(line)) },
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	waitForExit(t, process)
	if longest != 3000000 {
		t.Errorf("got longest line %d, want 3000000", longest)
	}
}

func TestProcess_StopEndsChildrenToo(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	started := make(chan struct{})
	process, err := StartProcess(StartProcessRequest{
		Command: "sh",
		Args:    []string{"-c", `(sleep 2; touch "$0") & echo started; wait`, marker},
		OnLine: func(line string) {
			if strings.Contains(line, "started") {
				close(started)
			}
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	<-started
	begin := time.Now()
	process.Stop()
	process.Stop()
	waitForExit(t, process)
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Errorf("stopping took %v", elapsed)
	}
	time.Sleep(2300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("a child process kept running after Stop")
	}
}

func TestProcess_StopEndsChildrenThatMissedTheSignal(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	started := make(chan struct{})
	process, err := StartProcess(StartProcessRequest{
		Command: "sh",
		Args:    []string{"-c", `(trap "" TERM; echo started; sleep 2; touch "$0") & wait`, marker},
		OnLine: func(line string) {
			if strings.Contains(line, "started") {
				close(started)
			}
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	<-started
	begin := time.Now()
	process.Stop()
	waitForExit(t, process)
	if elapsed := time.Since(begin); elapsed > 500*time.Millisecond {
		t.Errorf("stopping took %v", elapsed)
	}
	time.Sleep(2300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("a child that ignored SIGTERM kept running after Stop")
	}
}

func TestProcess_DoneDoesNotWaitLongForChildrenHoldingOutput(t *testing.T) {
	process, err := StartProcess(StartProcessRequest{
		Command: "sh",
		Args:    []string{"-c", "sleep 5 & echo leaving"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	begin := time.Now()
	waitForExit(t, process)
	if elapsed := time.Since(begin); elapsed > 2*time.Second {
		t.Errorf("done took %v", elapsed)
	}
}

func TestStartProcess_UnknownCommand(t *testing.T) {
	if _, err := StartProcess(StartProcessRequest{Command: "definitely-not-a-command"}); err == nil {
		t.Error("expected an error")
	}
}
