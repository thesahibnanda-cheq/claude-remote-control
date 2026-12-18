package claudeSessionStore

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

var (
	t0  = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	ctx = context.Background()
)

func newTestStore(t *testing.T, alive map[int]bool) *Store {
	t.Helper()
	return &Store{
		Dir: t.TempDir(),
		Now: func() time.Time { return t0 },
		Alive: func(_ context.Context, pid int, _ string) bool {
			return alive[pid]
		},
	}
}

func readExits(t *testing.T, dir string) map[string]Exit {
	t.Helper()
	got := map[string]Exit{}
	readFile(t, filepath.Join(dir, ExitsFileName), &got)
	return got
}

func readRunning(t *testing.T, dir string) map[string]Running {
	t.Helper()
	got := map[string]Running{}
	readFile(t, filepath.Join(dir, RunningFileName), &got)
	return got
}

func readFile[T any](t *testing.T, path string, v *T) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	decoded, err := jsonUtils.FromStringToObject[T](string(data))
	if err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	*v = decoded
}

func TestStartThenEnd(t *testing.T) {
	s := newTestStore(t, map[int]bool{100: true})

	if err := s.Start(ctx, "s1", Running{PID: 100, CWD: "/x"}); err != nil {
		t.Fatal(err)
	}
	running := readRunning(t, s.Dir)
	if r := running["s1"]; r.PID != 100 || r.CWD != "/x" || r.StartedAt != "2026-11-26T10:00:00Z" {
		t.Fatalf("running = %+v", running)
	}
	if exits := readExits(t, s.Dir); len(exits) != 0 {
		t.Fatalf("exits = %v", exits)
	}

	s.Now = func() time.Time { return t0.Add(time.Hour) }
	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	if exits := readExits(t, s.Dir); exits["s1"].Time != "2026-11-26T11:00:00Z" {
		t.Fatalf("exits = %v", exits)
	}
	if running := readRunning(t, s.Dir); len(running) != 0 {
		t.Fatalf("running = %v", running)
	}
}

func TestEndWithoutStart(t *testing.T) {
	s := newTestStore(t, nil)
	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	if exits := readExits(t, s.Dir); exits["s1"].Time != "2026-11-26T10:00:00Z" {
		t.Fatalf("exits = %v", exits)
	}
}

func TestStartSweepsKilledSessions(t *testing.T) {
	s := newTestStore(t, map[int]bool{1: true, 3: true})

	transcript := filepath.Join(s.Dir, "dead.jsonl")
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lastWrite := time.Date(2026, 11, 25, 22, 30, 0, 0, time.UTC)
	if err := os.Chtimes(transcript, lastWrite, lastWrite); err != nil {
		t.Fatal(err)
	}

	for id, r := range map[string]Running{
		"alive":         {PID: 1},
		"killed":        {PID: 2, TranscriptPath: transcript},
		"killed-no-log": {PID: 4, StartedAt: "2026-11-25T08:00:00Z"},
	} {
		if err := s.Start(ctx, id, r); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.Start(ctx, "new", Running{PID: 3}); err != nil {
		t.Fatal(err)
	}

	exits := readExits(t, s.Dir)
	if got, err := time.Parse(time.RFC3339, exits["killed"].Time); err != nil || !got.Equal(lastWrite) {
		t.Errorf("killed exit = %q, want transcript mtime %s", exits["killed"], lastWrite.Format(time.RFC3339))
	}
	if exits["killed-no-log"].Time != "2026-11-25T08:00:00Z" {
		t.Errorf("killed-no-log exit = %q, want started_at", exits["killed-no-log"])
	}
	if _, ok := exits["alive"]; ok {
		t.Errorf("alive session recorded as exited: %v", exits)
	}

	running := readRunning(t, s.Dir)
	if len(running) != 2 || running["alive"].PID != 1 || running["new"].PID != 3 {
		t.Fatalf("running = %v", running)
	}
}

func TestStartNeverSweepsItself(t *testing.T) {
	s := newTestStore(t, nil)
	if err := s.Start(ctx, "s1", Running{PID: 9}); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx, "s1", Running{PID: 9}); err != nil {
		t.Fatal(err)
	}
	if exits := readExits(t, s.Dir); len(exits) != 0 {
		t.Fatalf("exits = %v", exits)
	}
	if running := readRunning(t, s.Dir); running["s1"].PID != 9 {
		t.Fatalf("running = %v", running)
	}
}

func TestEndAlsoSweeps(t *testing.T) {
	s := newTestStore(t, map[int]bool{1: true})
	_ = s.Start(ctx, "killed", Running{PID: 2, StartedAt: "2026-11-25T08:00:00Z"})
	_ = s.Start(ctx, "s1", Running{PID: 1})

	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	exits := readExits(t, s.Dir)
	if exits["killed"].Time == "" || exits["s1"].Time == "" {
		t.Fatalf("exits = %v", exits)
	}
	if running := readRunning(t, s.Dir); len(running) != 0 {
		t.Fatalf("running = %v", running)
	}
}

func TestSweep(t *testing.T) {
	s := newTestStore(t, map[int]bool{1: true})
	_ = s.Start(ctx, "alive", Running{PID: 1})
	s.Alive = func(context.Context, int, string) bool { return false }

	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if exits := readExits(t, s.Dir); exits["alive"].Time == "" {
		t.Fatalf("exits = %v", exits)
	}
}

func TestCorruptFilesAreBackedUp(t *testing.T) {
	s := newTestStore(t, nil)
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ExitsFileName, RunningFileName} {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(`{"broken":`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	if exits := readExits(t, s.Dir); len(exits) != 1 || exits["s1"].Time == "" {
		t.Fatalf("exits = %v", exits)
	}
	backups, _ := filepath.Glob(filepath.Join(s.Dir, "*.corrupt-*"))
	if len(backups) != 2 {
		t.Fatalf("backups = %v", backups)
	}
}

func TestEmptyFilesAreFine(t *testing.T) {
	s := newTestStore(t, nil)
	_ = os.MkdirAll(s.Dir, 0o755)
	_ = os.WriteFile(filepath.Join(s.Dir, ExitsFileName), []byte(" \n"), 0o644)
	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	if backups, _ := filepath.Glob(filepath.Join(s.Dir, "*.corrupt-*")); len(backups) != 0 {
		t.Fatalf("backups = %v", backups)
	}
}

func TestFilePermissions(t *testing.T) {
	s := newTestStore(t, nil)
	s.Dir = filepath.Join(s.Dir, "nested", ".claude")
	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ExitsFileName, RunningFileName} {
		info, err := os.Stat(filepath.Join(s.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != filePerm {
			t.Fatalf("%s perm = %v", name, info.Mode().Perm())
		}
	}
}

func TestConcurrentStartsAndEnds(t *testing.T) {
	s := newTestStore(t, nil)
	s.Alive = func(context.Context, int, string) bool { return true }
	const n = 40

	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Add(2)
		go func() { defer wg.Done(); errs <- s.Start(ctx, fmt.Sprintf("run%d", i), Running{PID: i + 10}) }()
		go func() { defer wg.Done(); errs <- s.End(ctx, fmt.Sprintf("end%d", i), "", "") }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	if got := readRunning(t, s.Dir); len(got) != n {
		t.Fatalf("running has %d, want %d", len(got), n)
	}
	if got := readExits(t, s.Dir); len(got) != n {
		t.Fatalf("exits has %d, want %d", len(got), n)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(s.Dir, "*.tmp-*")); len(leftovers) != 0 {
		t.Fatalf("temp files left: %v", leftovers)
	}
}

func TestCancelledContext(t *testing.T) {
	s := newTestStore(t, nil)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.End(c, "s1", "", ""); err == nil {
		t.Fatal("want error")
	}
}

func TestProcessAlive(t *testing.T) {
	self := os.Getpid()
	start, err := ProcessStart(ctx, self)
	if err != nil {
		t.Fatal(err)
	}
	if !ProcessAlive(ctx, self, start) {
		t.Error("own process with its real start time should be alive")
	}
	if !ProcessAlive(ctx, self, "") {
		t.Error("own process without a start time should be alive")
	}
	if ProcessAlive(ctx, self, "Mon Jan 1 00:00:00 2001") {
		t.Error("own pid with a different start time means the pid was reused")
	}

	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if ProcessAlive(ctx, cmd.Process.Pid, "") {
		t.Error("exited process should not be alive")
	}
	if ProcessAlive(ctx, 0, "") || ProcessAlive(ctx, -5, "") {
		t.Error("non-positive pids are never alive")
	}
}

func writeTranscript(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTranscriptTitle(t *testing.T) {
	dir := t.TempDir()
	huge := `{"type":"user","message":"` + strings.Repeat("x", 200<<10) + `"}`
	cases := map[string]struct {
		lines []string
		want  string
	}{
		"last ai title wins": {[]string{
			`{"type":"ai-title","aiTitle":"First guess","sessionId":"s"}`,
			huge,
			`{"type":"ai-title","aiTitle":"Claude Code exit hooks","sessionId":"s"}`,
		}, "Claude Code exit hooks"},
		"custom title beats ai title": {[]string{
			`{"type":"custom-title","customTitle":"My rename","sessionId":"s"}`,
			`{"type":"ai-title","aiTitle":"Auto","sessionId":"s"}`,
		}, "My rename"},
		"no title":            {[]string{`{"type":"user"}`}, ""},
		"title text in prose": {[]string{`{"type":"user","message":"the \"type\":\"ai-title\" thing"}`}, ""},
		"broken lines skipped": {[]string{
			`{"type":"ai-title","aiTitle":"Good"}`,
			`{"type":"ai-title","aiTitle":`,
		}, "Good"},
		"blank title ignored": {[]string{
			`{"type":"ai-title","aiTitle":"Kept"}`,
			`{"type":"ai-title","aiTitle":"  "}`,
		}, "Kept"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeTranscript(t, dir, strings.ReplaceAll(name, " ", "_")+".jsonl", tc.lines...)
			if got := TranscriptTitle(path); got != tc.want {
				t.Fatalf("title = %q, want %q", got, tc.want)
			}
		})
	}
	if got := TranscriptTitle(filepath.Join(dir, "missing.jsonl")); got != "" {
		t.Fatalf("missing file title = %q", got)
	}
	if got := TranscriptTitle(""); got != "" {
		t.Fatalf("empty path title = %q", got)
	}
}

func TestEndSavesTitle(t *testing.T) {
	s := newTestStore(t, nil)
	transcript := writeTranscript(t, t.TempDir(), "s1.jsonl", `{"type":"ai-title","aiTitle":"Exit hooks"}`)

	if err := s.End(ctx, "s1", transcript, ""); err != nil {
		t.Fatal(err)
	}
	if got := readExits(t, s.Dir)["s1"]; got != (Exit{Title: "Exit hooks", Time: "2026-11-26T10:00:00Z"}) {
		t.Fatalf("exit = %+v", got)
	}
}

func TestEndFallsBackToRunningTranscript(t *testing.T) {
	s := newTestStore(t, map[int]bool{1: true})
	transcript := writeTranscript(t, t.TempDir(), "s1.jsonl", `{"type":"ai-title","aiTitle":"From start"}`)
	_ = s.Start(ctx, "s1", Running{PID: 1, TranscriptPath: transcript})

	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := readExits(t, s.Dir)["s1"].Title; got != "From start" {
		t.Fatalf("title = %q", got)
	}
}

func TestSweepSavesTitle(t *testing.T) {
	s := newTestStore(t, nil)
	transcript := writeTranscript(t, t.TempDir(), "k.jsonl", `{"type":"ai-title","aiTitle":"Killed chat"}`)
	_ = s.Start(ctx, "killed", Running{PID: 2, TranscriptPath: transcript})

	if err := s.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := readExits(t, s.Dir)["killed"].Title; got != "Killed chat" {
		t.Fatalf("title = %q", got)
	}
}

func TestLegacyTimeOnlyEntriesAreKept(t *testing.T) {
	s := newTestStore(t, nil)
	_ = os.MkdirAll(s.Dir, 0o755)
	legacy := `{"old-1":"2026-11-24T15:02:11+05:30","new-1":{"title":"Kept","time":"2026-11-25T09:00:00Z"}}`
	if err := os.WriteFile(filepath.Join(s.Dir, ExitsFileName), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatal(err)
	}
	exits := readExits(t, s.Dir)
	if exits["old-1"] != (Exit{Time: "2026-11-24T15:02:11+05:30"}) {
		t.Fatalf("old-1 = %+v", exits["old-1"])
	}
	if exits["new-1"] != (Exit{Title: "Kept", Time: "2026-11-25T09:00:00Z"}) {
		t.Fatalf("new-1 = %+v", exits["new-1"])
	}
	if len(exits) != 3 {
		t.Fatalf("exits = %v", exits)
	}
	if backups, _ := filepath.Glob(filepath.Join(s.Dir, "*.corrupt-*")); len(backups) != 0 {
		t.Fatalf("legacy file treated as corrupt: %v", backups)
	}
}

func TestNullFilesAreFine(t *testing.T) {
	s := newTestStore(t, map[int]bool{100: true})
	for _, name := range []string{ExitsFileName, RunningFileName} {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte("null\n"), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Start(ctx, "s1", Running{PID: 100}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := s.End(ctx, "s1", "", ""); err != nil {
		t.Fatalf("End: %v", err)
	}
	if _, ok := readExits(t, s.Dir)["s1"]; !ok {
		t.Fatal("s1 was not recorded as ended")
	}
}
