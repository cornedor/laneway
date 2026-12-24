package web

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// TestJS runs the frontend's pure-module tests (jstest/*.test.mjs) with node,
// when it is installed, on the frontend as it is served: with adf/ in it.
func TestJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "jstest"), os.DirFS("jstest")); err != nil {
		t.Fatal(err)
	}
	eachFile(func(p string, b []byte) {
		if path.Ext(p) != ".js" {
			return
		}
		p = filepath.Join(dir, "static", filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	files, _ := filepath.Glob(filepath.Join(dir, "jstest", "*.test.mjs"))
	if len(files) == 0 {
		t.Fatal("no jstest files")
	}
	out, err := exec.Command(node, append([]string{"--test"}, files...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestJSSyntax parses every frontend module, so a typo fails here and not
// only when its view is opened.
func TestJSSyntax(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	var files []string
	_ = filepath.WalkDir("static/js", func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".js") {
			files = append(files, p)
		}
		return err
	})
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "--check", "--input-type=module")
		cmd.Stdin = bytes.NewReader(src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %s", f, out)
		}
	}
}
