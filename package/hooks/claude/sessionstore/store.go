package claudeSessionStore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	ExitsFileName   = "exit_session.json"
	RunningFileName = "running_sessions.json"
	lockFileName    = "sessions.lock"

	dirPerm  fs.FileMode = 0o755
	filePerm fs.FileMode = 0o644
)

type Running struct {
	PID            int    `json:"pid"`
	ProcStart      string `json:"proc_start,omitempty"`
	StartedAt      string `json:"started_at"`
	TranscriptPath string `json:"transcript_path,omitempty"`
	CWD            string `json:"cwd,omitempty"`
}

type Exit struct {
	Title string `json:"title"`
	Time  string `json:"time"`
	CWD   string `json:"cwd,omitempty"`
}

func (e *Exit) UnmarshalJSON(data []byte) error {
	if legacyTime, err := jsonUtils.FromStringToObject[string](string(data)); err == nil {
		*e = Exit{Time: legacyTime}
		return nil
	}
	type plain Exit
	v, err := jsonUtils.FromStringToObject[plain](string(data))
	if err != nil {
		return err
	}
	*e = Exit(v)
	return nil
}

type Store struct {
	Dir   string
	Now   func() time.Time
	Alive func(ctx context.Context, pid int, procStart string) bool
}

func New(dir string) *Store {
	return &Store{Dir: dir, Now: time.Now, Alive: ProcessAlive}
}

func (s *Store) Start(ctx context.Context, sessionID string, r Running) error {
	return s.update(ctx, func(now time.Time, exits map[string]Exit, running map[string]Running) {
		s.sweep(ctx, now, exits, running, sessionID)
		if r.StartedAt == "" {
			r.StartedAt = now.Format(time.RFC3339)
		}
		running[sessionID] = r
	})
}

func (s *Store) End(ctx context.Context, sessionID, transcriptPath, cwd string) error {
	return s.update(ctx, func(now time.Time, exits map[string]Exit, running map[string]Running) {
		started := running[sessionID]
		if transcriptPath == "" {
			transcriptPath = started.TranscriptPath
		}
		if cwd == "" {
			cwd = started.CWD
		}
		exits[sessionID] = Exit{Title: TranscriptTitle(transcriptPath), Time: now.Format(time.RFC3339), CWD: cwd}
		delete(running, sessionID)
		s.sweep(ctx, now, exits, running, sessionID)
	})
}

func (s *Store) Sweep(ctx context.Context) error {
	return s.update(ctx, func(now time.Time, exits map[string]Exit, running map[string]Running) {
		s.sweep(ctx, now, exits, running, "")
	})
}

func (s *Store) Exits(ctx context.Context) (map[string]Exit, error) {
	var out map[string]Exit
	err := s.update(ctx, func(now time.Time, exits map[string]Exit, running map[string]Running) {
		s.sweep(ctx, now, exits, running, "")
		out = make(map[string]Exit, len(exits))
		for id, e := range exits {
			out[id] = e
		}
	})
	return out, err
}

func (s *Store) sweep(ctx context.Context, now time.Time, exits map[string]Exit, running map[string]Running, skip string) {
	for sessionID, r := range running {
		if sessionID == skip || s.Alive(ctx, r.PID, r.ProcStart) {
			continue
		}
		exits[sessionID] = Exit{Title: TranscriptTitle(r.TranscriptPath), Time: lastActivity(r, now).Format(time.RFC3339), CWD: r.CWD}
		delete(running, sessionID)
	}
}

func lastActivity(r Running, now time.Time) time.Time {
	if r.TranscriptPath != "" {
		if info, err := os.Stat(r.TranscriptPath); err == nil {
			return info.ModTime()
		}
	}
	if started, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
		return started
	}
	return now
}

func (s *Store) update(ctx context.Context, fn func(now time.Time, exits map[string]Exit, running map[string]Running)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, dirPerm); err != nil {
		return fmt.Errorf("create %s: %w", s.Dir, err)
	}

	unlock, err := lockExclusive(filepath.Join(s.Dir, lockFileName))
	if err != nil {
		return err
	}
	defer unlock()

	now := s.Now()
	exitsPath := filepath.Join(s.Dir, ExitsFileName)
	runningPath := filepath.Join(s.Dir, RunningFileName)

	exits, err := readMap[Exit](exitsPath, now)
	if err != nil {
		return err
	}
	running, err := readMap[Running](runningPath, now)
	if err != nil {
		return err
	}

	fn(now, exits, running)

	if err := writeJSONAtomic(exitsPath, exits); err != nil {
		return err
	}
	return writeJSONAtomic(runningPath, running)
}

func lockExclusive(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, filePerm)
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", path, err)
	}

	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}

	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func readMap[V any](path string, now time.Time) (map[string]V, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return make(map[string]V), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return make(map[string]V), nil
	}

	values, err := jsonUtils.FromStringToObject[map[string]V](string(data))
	if err != nil {
		backup := fmt.Sprintf("%s.corrupt-%s", path, now.Format("20060102T150405.000000000"))
		if renameErr := os.Rename(path, backup); renameErr != nil {
			return nil, fmt.Errorf("parse %s: %w (and could not move it aside: %v)", path, err, renameErr)
		}
		return make(map[string]V), nil
	}
	if values == nil {
		return make(map[string]V), nil
	}
	return values, nil
}

func writeJSONAtomic(path string, v any) (err error) {
	text, err := jsonUtils.FromObjectToIndentedString(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	data := []byte(text + "\n")

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err = tmp.Chmod(filePerm); err != nil {
		return fmt.Errorf("chmod %s: %w", tmpPath, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", tmpPath, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpPath, err)
	}
	if err = os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
