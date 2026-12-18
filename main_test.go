package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWhisperModel(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv(_whisperModelVariable, "")
	if got, want := whisperModel(), filepath.Join("/home/someone", "whisper", "models", "ggml-base.en.bin"); got != want {
		t.Errorf("default: got %q, want %q", got, want)
	}
	t.Setenv(_whisperModelVariable, "/models/ggml-small.bin")
	if got := whisperModel(); got != "/models/ggml-small.bin" {
		t.Errorf("from the environment: got %q", got)
	}
}

func TestVersion(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })
	version = "v1.2.3"

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = writer
	code := run([]string{"--version"})
	os.Stdout = stdout
	writer.Close()
	output, _ := io.ReadAll(reader)

	if code != 0 || string(output) != "claude-remote-control v1.2.3\n" {
		t.Errorf("run(--version) = %d, %q", code, output)
	}
}

func TestDefaultVersionIsDev(t *testing.T) {
	if version != "dev" {
		t.Errorf("version = %q, want dev unless set by the release build", version)
	}
}
