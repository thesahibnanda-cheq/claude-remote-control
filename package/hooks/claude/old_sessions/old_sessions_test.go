package claudeOldSessions

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

func makeSessions(n int) []Session {
	out := make([]Session, n)
	base := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	for i := range n {
		out[i] = Session{ID: fmt.Sprintf("id-%02d", i), Title: fmt.Sprintf("Chat %d", i), Time: base.Add(-time.Duration(i) * time.Hour)}
	}
	return out
}

func TestParseKey(t *testing.T) {
	cases := map[string]key{
		"\x1b[A": keyUp, "\x1b[B": keyDown, "\x1b[C": keyRight, "\x1b[D": keyLeft,
		"\x1bOA": keyUp, "\x1bOD": keyLeft, "\x1b[H": keyHome, "\x1b[F": keyEnd,
		"\r": keyEnter, "\n": keyEnter,
		"\x1b": keyQuit, "q": keyQuit, "\x03": keyQuit, "\x04": keyQuit,
		"k": keyUp, "j": keyDown, "h": keyLeft, "l": keyRight,
		"x": keyNone, "": keyNone, "\x1b[Z": keyNone,
	}
	for in, want := range cases {
		if got := parseKey([]byte(in)); got != want {
			t.Errorf("parseKey(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestPickerPaging(t *testing.T) {
	p := newPicker(makeSessions(45), 20)
	if p.pages() != 3 {
		t.Fatalf("pages = %d", p.pages())
	}

	p.handle(keyLeft)
	if p.page != 0 {
		t.Fatal("← on first page should stay")
	}
	p.handle(keyRight)
	p.handle(keyRight)
	if p.page != 2 || len(p.pageItems()) != 5 {
		t.Fatalf("page = %d items = %d", p.page, len(p.pageItems()))
	}
	p.handle(keyRight)
	if p.page != 2 {
		t.Fatal("→ on last page should stay")
	}

	p.page, p.cursor = 1, 15
	p.handle(keyRight)
	if p.page != 2 || p.cursor != 4 {
		t.Fatalf("cursor should clamp to last item on short page: page=%d cursor=%d", p.page, p.cursor)
	}
}

func TestPickerMovingAcrossPages(t *testing.T) {
	p := newPicker(makeSessions(25), 20)
	p.cursor = 19
	p.handle(keyDown)
	if p.page != 1 || p.cursor != 0 {
		t.Fatalf("↓ past bottom: page=%d cursor=%d", p.page, p.cursor)
	}
	p.handle(keyUp)
	if p.page != 0 || p.cursor != 19 {
		t.Fatalf("↑ past top: page=%d cursor=%d", p.page, p.cursor)
	}
	p.handle(keyEnd)
	if p.page != 1 || p.cursor != 4 {
		t.Fatalf("end: page=%d cursor=%d", p.page, p.cursor)
	}
	p.handle(keyHome)
	if p.page != 0 || p.cursor != 0 {
		t.Fatalf("home: page=%d cursor=%d", p.page, p.cursor)
	}
	p.handle(keyUp)
	if p.page != 0 || p.cursor != 0 {
		t.Fatal("↑ at very top should stay")
	}
}

func TestPickerChooseAndQuit(t *testing.T) {
	p := newPicker(makeSessions(30), 20)
	p.handle(keyRight)
	p.handle(keyDown)
	done, chosen := p.handle(keyEnter)
	if !done || chosen == nil || chosen.ID != "id-21" {
		t.Fatalf("done=%v chosen=%+v", done, chosen)
	}

	done, chosen = newPicker(makeSessions(3), 20).handle(keyQuit)
	if !done || chosen != nil {
		t.Fatalf("quit: done=%v chosen=%+v", done, chosen)
	}

	if done, _ := newPicker(makeSessions(3), 20).handle(keyNone); done {
		t.Fatal("unknown key should not finish")
	}
}

func TestRender(t *testing.T) {
	sessions := makeSessions(23)
	sessions[0].Title = ""
	sessions[1].Title = strings.Repeat("very long title ", 20)
	p := newPicker(sessions, 20)

	var out bytes.Buffer
	p.render(&out, 80)
	text := out.String()
	for _, want := range []string{"page 1/2", "23 total", untitled, "←/→ page", "id-00", "Chat 19"} {
		if !strings.Contains(text, want) {
			t.Errorf("render missing %q", want)
		}
	}
	if strings.Contains(text, "Chat 20") {
		t.Error("page 1 should not show item 21")
	}
	for _, line := range strings.Split(text, "\r\n") {
		visible := stripANSI(line)
		if n := len([]rune(visible)); n > 80 {
			t.Errorf("line wider than terminal (%d): %q", n, visible)
		}
	}

	p.handle(keyRight)
	out.Reset()
	p.render(&out, 80)
	if !strings.Contains(out.String(), "page 2/2") || !strings.Contains(out.String(), "Chat 22") {
		t.Error("page 2 render wrong")
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && !(s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestTruncateAndShortDir(t *testing.T) {
	if got := truncate("hello world", 5); got != "hell…" {
		t.Errorf("truncate = %q", got)
	}
	if got := truncate("héllo", 10); got != "héllo" {
		t.Errorf("truncate = %q", got)
	}
	home, _ := os.UserHomeDir()
	if got := shortDir(home); got != "~" {
		t.Errorf("shortDir(home) = %q", got)
	}
	if got := shortDir(filepath.Join(home, "ai_hooks")); got != "~/ai_hooks" {
		t.Errorf("shortDir = %q", got)
	}
	if got := shortDir(home + "x"); got == "~x" {
		t.Errorf("shortDir must not cut a sibling dir: %q", got)
	}
	if got := shortDir(""); got != "?" {
		t.Errorf("shortDir(empty) = %q", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "exit_session.json"), `{
		"newest": {"title": "Newest chat", "time": "2026-11-26T12:00:00Z", "cwd": "/work/a"},
		"legacy": "2026-11-26T10:00:00Z",
		"middle": {"title": "", "time": "2026-11-26T11:00:00Z"},
		"gone":   {"title": "Deleted transcript", "time": "2026-11-26T13:00:00Z"}
	}`)
	writeFile(t, filepath.Join(dir, "projects", "-work-a", "newest.jsonl"), `{"type":"user","cwd":"/work/a"}`+"\n")
	writeFile(t, filepath.Join(dir, "projects", "-work-b", "middle.jsonl"),
		`{"type":"user","cwd":"/work/b"}`+"\n"+`{"type":"ai-title","aiTitle":"From transcript"}`+"\n")
	writeFile(t, filepath.Join(dir, "projects", "-work-c", "legacy.jsonl"),
		`{"type":"ai-title","aiTitle":"Legacy chat"}`+"\n"+`{"type":"user","cwd":"/work/c"}`+"\n")

	sessions, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 3 {
		t.Fatalf("got %d sessions, want 3 (transcript-less one hidden): %+v", len(sessions), sessions)
	}
	want := []struct{ id, title, cwd string }{
		{"newest", "Newest chat", "/work/a"},
		{"middle", "From transcript", "/work/b"},
		{"legacy", "Legacy chat", "/work/c"},
	}
	for i, w := range want {
		s := sessions[i]
		if s.ID != w.id || s.Title != w.title || s.CWD != w.cwd || s.TranscriptPath == "" {
			t.Errorf("sessions[%d] = %+v, want %+v", i, s, w)
		}
	}
}

func TestRunJSON(t *testing.T) {
	const total = 25
	dir := t.TempDir()
	base := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	exits := make([]string, total)
	for i := range total {
		id := fmt.Sprintf("id-%02d", i)
		exits[i] = fmt.Sprintf(`%q: {"title": "Chat <%d>", "time": %q, "cwd": "/work/%d"}`, id, i, base.Add(time.Duration(i)*time.Hour).Format(time.RFC3339), i)
		writeFile(t, filepath.Join(dir, "projects", "p", id+".jsonl"), "{}\n")
	}
	exits = append(exits, `"untitled": {"title": "", "time": "2026-11-01T00:00:00Z", "cwd": "/work/u"}`)
	writeFile(t, filepath.Join(dir, "projects", "p", "untitled.jsonl"), "{}\n")
	writeFile(t, filepath.Join(dir, "exit_session.json"), "{"+strings.Join(exits, ",")+"}")

	var out bytes.Buffer
	if err := RunJSON(context.Background(), dir, &out); err != nil {
		t.Fatal(err)
	}
	got, err := jsonUtils.FromStringToObject[[]map[string]string](out.String())
	if err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if len(got) != total+1 {
		t.Fatalf("got %d sessions, want %d", len(got), total+1)
	}
	want := map[int]map[string]string{
		0:     {"id": "id-24", "title": "Chat <24>", "cwd": "/work/24", "ended_at": "2026-11-27T12:00:00Z"},
		24:    {"id": "id-00", "title": "Chat <0>", "cwd": "/work/0", "ended_at": "2026-11-26T12:00:00Z"},
		total: {"id": "untitled", "title": "", "cwd": "/work/u", "ended_at": "2026-11-01T00:00:00Z"},
	}
	for i, w := range want {
		if fmt.Sprint(got[i]) != fmt.Sprint(w) {
			t.Errorf("sessions[%d] = %v, want %v", i, got[i], w)
		}
	}
}

func TestLoadEmpty(t *testing.T) {
	sessions, err := Load(context.Background(), t.TempDir())
	if err != nil || len(sessions) != 0 {
		t.Fatalf("sessions=%v err=%v", sessions, err)
	}
}

func TestFindTranscriptRejectsGlobAndPaths(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "projects", "p", "real.jsonl"), "{}\n")
	for _, id := range []string{"*", "re?l", "../p/real", "a/b", "[r]eal", ""} {
		if got := findTranscript(dir, id); got != "" {
			t.Errorf("findTranscript(%q) = %q, want none", id, got)
		}
	}
	if findTranscript(dir, "real") == "" {
		t.Error("real transcript not found")
	}
}

func TestResume(t *testing.T) {
	orig, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(orig); execProcess = defaultExec })

	binDir := t.TempDir()
	writeFile(t, filepath.Join(binDir, "claude"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(binDir, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	var gotBin string
	var gotArgs []string
	execProcess = func(bin string, args []string, _ []string) error {
		gotBin, gotArgs = bin, args
		return nil
	}

	target, _ := filepath.EvalSymlinks(t.TempDir())
	var stderr bytes.Buffer
	if err := resume(Session{ID: "abc", Title: "My chat", CWD: target}, &stderr); err != nil {
		t.Fatal(err)
	}
	if gotBin != filepath.Join(binDir, "claude") || strings.Join(gotArgs, " ") != "claude --resume abc" {
		t.Fatalf("exec %q %v", gotBin, gotArgs)
	}
	if wd, _ := os.Getwd(); wd != target {
		t.Fatalf("wd = %q, want %q", wd, target)
	}
	if !strings.Contains(stderr.String(), `Resuming "My chat" (abc)`) {
		t.Fatalf("stderr = %q", stderr.String())
	}

	stderr.Reset()
	if err := resume(Session{ID: "abc", CWD: "/definitely/not/here"}, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "warning: cannot open /definitely/not/here") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

var defaultExec = execProcess

func TestPrintPlain(t *testing.T) {
	var out bytes.Buffer
	printPlain(&out, makeSessions(3))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "id-00") || !strings.HasPrefix(lines[2], "3  ") {
		t.Fatalf("plain = %q", out.String())
	}
}
