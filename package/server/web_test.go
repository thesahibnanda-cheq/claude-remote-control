package httpServer

import (
	"io/fs"
	"net/http"
	"os/exec"
	"path"
	"testing"
)

func TestWebScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	if output, err := exec.Command(node, "--test", "testdata/wav.test.mjs").CombinedOutput(); err != nil {
		t.Fatalf("node tests failed: %v\n%s", err, output)
	}
}

func TestEveryPageFileIsServed(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{})
	err := fs.WalkDir(_webFiles, "web", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Base(name) == "index.html" {
			return err
		}
		response := client.do(http.MethodGet, "/assets/"+path.Base(name), "")
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") == "" {
			t.Errorf("%s: got %d with type %q, want it served", name, response.Code, response.Header().Get("Content-Type"))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("list page files: %v", err)
	}
}
