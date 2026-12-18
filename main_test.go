package main

import (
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
