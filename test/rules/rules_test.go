package repositoryRules

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var (
	allowedConverterFolders = []string{
		filepath.Join("package", "utils", "json"),
		filepath.Join("package", "utils", "yaml"),
	}
	converterImports = []string{
		"encoding/json",
		"github.com/bytedance/sonic",
		"github.com/goccy/go-yaml",
		"github.com/goccy/go-json",
		"github.com/json-iterator/go",
		"gopkg.in/yaml",
		"sigs.k8s.io/yaml",
	}
	skippedFolders = map[string]bool{".git": true, "bin": true, "dist": true, "node_modules": true}
)

var repositoryRoot string

func TestMain(m *testing.M) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		panic(err)
	}
	repositoryRoot = root
	os.Exit(m.Run())
}

func repositoryFiles(t *testing.T) []string {
	t.Helper()
	root := repositoryRoot
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if skippedFolders[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, relative)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestGoFilesHaveNoComments(t *testing.T) {
	for _, path := range repositoryFiles(t) {
		if filepath.Ext(path) != ".go" {
			continue
		}
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, filepath.Join(repositoryRoot, path), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if !strings.HasPrefix(comment.Text, "//go:") {
					t.Errorf("%s: comment %q", fileSet.Position(comment.Pos()), comment.Text)
				}
			}
		}
	}
}

func TestJSONAndYAMLOnlyThroughUtils(t *testing.T) {
	for _, path := range repositoryFiles(t) {
		if filepath.Ext(path) != ".go" || insideAllowedFolder(path) {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repositoryRoot, path), nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		for _, spec := range file.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			for _, forbidden := range converterImports {
				if imported == forbidden || strings.HasPrefix(imported, forbidden+"/") {
					t.Errorf("%s imports %s; use jsonUtils or yamlUtils", path, imported)
				}
			}
		}
	}
}

func insideAllowedFolder(path string) bool {
	for _, folder := range allowedConverterFolders {
		if filepath.Dir(path) == folder {
			return true
		}
	}
	return false
}

func TestOtherFilesHaveNoComments(t *testing.T) {
	for _, path := range repositoryFiles(t) {
		data, err := os.ReadFile(filepath.Join(repositoryRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(data), "\n") {
			if reason := commentIn(path, number, line); reason != "" {
				t.Errorf("%s:%d: %s: %s", path, number+1, reason, strings.TrimSpace(line))
			}
		}
	}
}

func commentIn(path string, number int, line string) string {
	trimmed := strings.TrimSpace(line)
	switch filepath.Ext(path) {
	case ".js", ".mjs":
		if strings.HasPrefix(trimmed, "//") || strings.Contains(trimmed, "/*") {
			return "JavaScript comment"
		}
	case ".css":
		if strings.Contains(trimmed, "/*") {
			return "CSS comment"
		}
	case ".html":
		if strings.Contains(trimmed, "<!--") {
			return "HTML comment"
		}
	case ".sh", ".yml", ".yaml":
		if number == 0 && strings.HasPrefix(trimmed, "#!") {
			return ""
		}
		if strings.HasPrefix(trimmed, "#") {
			return "comment"
		}
	}
	return ""
}
