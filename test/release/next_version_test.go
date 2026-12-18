package releaseVersion

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "scripts", "next-version.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func newRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir)
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func commit(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "change")
}

func nextVersion(t *testing.T, dir string) string {
	t.Helper()
	command := exec.Command("/bin/bash", script(t))
	command.Dir = dir
	output, err := command.Output()
	if err != nil {
		t.Fatalf("next-version.sh: %v", err)
	}
	return strings.TrimSpace(string(output))
}

func TestFirstReleaseIsV010(t *testing.T) {
	if got := nextVersion(t, newRepository(t)); got != "v0.1.0" {
		t.Errorf("got %q, want v0.1.0", got)
	}
}

func TestBumpsThePatchOfTheHighestRelease(t *testing.T) {
	dir := newRepository(t)
	git(t, dir, "tag", "v0.1.9")
	commit(t, dir)
	git(t, dir, "tag", "v0.1.10")
	commit(t, dir)
	git(t, dir, "tag", "v0.0.99")
	commit(t, dir)
	if got := nextVersion(t, dir); got != "v0.1.11" {
		t.Errorf("got %q, want v0.1.11", got)
	}
}

func TestIgnoresTagsThatAreNotPlainVersions(t *testing.T) {
	dir := newRepository(t)
	git(t, dir, "tag", "v1.2.3")
	commit(t, dir)
	for _, tag := range []string{"v2.0.0-rc1", "v9", "release-5", "v3.0"} {
		git(t, dir, "tag", tag)
	}
	commit(t, dir)
	if got := nextVersion(t, dir); got != "v1.2.4" {
		t.Errorf("got %q, want v1.2.4", got)
	}
}

func TestManualMinorTagIsContinued(t *testing.T) {
	dir := newRepository(t)
	git(t, dir, "tag", "v0.1.4")
	commit(t, dir)
	git(t, dir, "tag", "v1.0.0")
	commit(t, dir)
	if got := nextVersion(t, dir); got != "v1.0.1" {
		t.Errorf("got %q, want v1.0.1", got)
	}
}

func TestCommitThatIsAlreadyReleasedKeepsItsTag(t *testing.T) {
	dir := newRepository(t)
	git(t, dir, "tag", "v0.1.3")
	commit(t, dir)
	git(t, dir, "tag", "v0.1.4")
	if got := nextVersion(t, dir); got != "v0.1.4" {
		t.Errorf("got %q, want the existing v0.1.4", got)
	}
}
