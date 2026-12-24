package web

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/cornedor/domkit"
	"github.com/cornedor/laneway/internal/jira"
)

// TestIcons: every icon the frontend draws by name is in the kit or added in lib/icons.js.
func TestIcons(t *testing.T) {
	have := map[string]bool{}
	for _, f := range []struct {
		root fs.FS
		path string
	}{{domkit.FS, "js/icons.js"}, {staticFS, "static/js/lib/icons.js"}} {
		src, err := fs.ReadFile(f.root, f.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^  '([a-z0-9-]+)': '<`).FindAllStringSubmatch(string(src), -1) {
			have[m[1]] = true
		}
	}
	code := ""
	fs.WalkDir(staticFS, "static/js", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Ext(p) == ".js" {
			b, _ := fs.ReadFile(staticFS, p)
			code += string(b)
		}
		return nil
	})
	names := regexp.MustCompile(`\b(?:icon\(|setIcon\([^,()]+, )'([a-z0-9-]+)'`).FindAllStringSubmatch(code, -1)
	names = append(names, regexp.MustCompile(`(?:^|\s)'?[a-z-]+'?: \['([a-z0-9-]+)', '[a-z]+'\]`).FindAllStringSubmatch(code, -1)...) // TYPE_ICON
	if len(names) < 50 {
		t.Errorf("found %d icons: has the pattern stopped matching?", len(names))
	}
	for _, m := range names {
		if !have[m[1]] {
			t.Errorf("icon %q is not in the kit", m[1])
		}
	}
}

// TestTypeIconKinds: every kind jira.TypeKind returns is in TYPE_ICON.
func TestTypeIconKinds(t *testing.T) {
	src, err := fs.ReadFile(staticFS, "static/js/lib/icons.js")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(src), "export const TYPE_ICON = {")
	table, _, _ = strings.Cut(table, "\n};")
	for _, k := range jira.TypeKinds() {
		if !regexp.MustCompile(`(?:\s|^)'?` + regexp.QuoteMeta(k) + `'?: \[`).MatchString(table) {
			t.Errorf("type kind %q is not in TYPE_ICON", k)
		}
	}
}
