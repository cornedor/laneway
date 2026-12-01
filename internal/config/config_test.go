package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestStatePathMigratesOldState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	d, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(d, "jiratui", "state.json")
	_ = os.MkdirAll(filepath.Dir(old), 0o700)
	_ = os.WriteFile(old, []byte(`{"meta":{}}`), 0o600)
	p, err := StatePath()
	if err != nil || p != filepath.Join(d, "laneway", "state.json") {
		t.Fatalf("path = %q, %v", p, err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != `{"meta":{}}` {
		t.Errorf("migrated = %q, %v", b, err)
	}
}

func TestLoadFallsBackToJiratui(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	d, _ := os.UserConfigDir()
	p := filepath.Join(d, "jiratui", "config.yaml")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("jira:\n  base_url: https://x.test\n"), 0o600)
	c, got, err := Load("")
	if err != nil || got != p || c.Jira.BaseURL != "https://x.test" {
		t.Errorf("Load = %+v %q %v", c.Jira, got, err)
	}
}

func TestRequestTimeout(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "45s": 45 * time.Second, " 1m ": time.Minute} {
		if got, err := (JiraConfig{Timeout: in}).RequestTimeout(); err != nil || got != want {
			t.Errorf("%q = %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"soon", "10ms"} {
		if _, err := (JiraConfig{Timeout: bad}).RequestTimeout(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// TestTimesheetIsHTTP: jira by default, http with an http(s) URL, and
// anything else an error.
func TestTimesheetIsHTTP(t *testing.T) {
	for _, tc := range []struct {
		in      TimesheetConfig
		is, bad bool
	}{
		{TimesheetConfig{}, false, false},
		{TimesheetConfig{Provider: "Jira"}, false, false},
		{TimesheetConfig{Provider: "http", URL: "http://127.0.0.1:29174/laneway"}, true, false},
		{TimesheetConfig{Provider: "http"}, false, true},
		{TimesheetConfig{Provider: "http", URL: "file:///tmp/x"}, false, true},
		{TimesheetConfig{Provider: "statz"}, false, true},
	} {
		is, err := tc.in.IsHTTP()
		if is != tc.is || (err != nil) != tc.bad {
			t.Errorf("%+v = %v %v", tc.in, is, err)
		}
	}
}

// TestUnknownKeys: a key no option reads warns, with the nearest known one.
func TestUnknownKeys(t *testing.T) {
	raw := []byte("jira:\n  base_url: x\n  emial: a@b\nui:\n  panel_widht: 40\n  card_colors: off\n  keys: {search: f}\nsites:\n  work:\n    api_tokn: t\ngitlab:\n  - base_url: x\n    tokn: t\ntimesheet:\n  ur: x\nbogus: 1\n")
	got := unknownKeys(raw)
	want := []string{
		"bogus: unknown option",
		"jira.emial: unknown option, did you mean email?",
		"ui.panel_widht: unknown option, did you mean panel_width?",
		"sites.work.api_tokn: unknown option, did you mean api_token?",
		"gitlab[0].tokn: unknown option, did you mean token?",
		"timesheet.ur: unknown option, did you mean url?",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestCheck: a site's config names what it lacks, and a base_url without
// its scheme.
func TestCheck(t *testing.T) {
	for _, c := range []struct {
		j    JiraConfig
		site string
		want string
	}{
		{JiraConfig{BaseURL: "https://x.atlassian.net", Email: "a@b", APIToken: "t"}, "jira", ""},
		{JiraConfig{BaseURL: "https://x.atlassian.net"}, "jira", "jira: set email, api_token (or api_token_cmd, JIRA_API_TOKEN"},
		{JiraConfig{Email: "a@b", APIToken: "t"}, "sites.club", "sites.club: set base_url"},
		{JiraConfig{BaseURL: "x.atlassian.net", Email: "a@b", APIToken: "t"}, "jira", `jira.base_url: "x.atlassian.net" needs its scheme, e.g. https://x.atlassian.net`},
	} {
		err := c.j.Check(c.site)
		if got := fmt.Sprint(err); c.want == "" && err != nil || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%+v: %v, want %q", c.j, err, c.want)
		}
	}
}

// TestNoConfig: no config file says what to write and where a token is.
func TestNoConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	_, _, err := Load("")
	if err == nil || !strings.Contains(err.Error(), "base_url: https://") || !strings.Contains(err.Error(), TokenURL) {
		t.Errorf("got %v", err)
	}
}

// TestAPITokenCmd: without api_token, the command's output is the token.
func TestAPITokenCmd(t *testing.T) {
	c := Config{Sites: map[string]JiraConfig{
		"club": {BaseURL: "https://club.test", APITokenCmd: []string{"echo", " tok-1 "}},
		"set":  {APIToken: "kept", APITokenCmd: []string{"false"}},
		"bad":  {APITokenCmd: []string{"false"}},
	}}
	if j, err := c.Site("club"); err != nil || j.APIToken != "tok-1" {
		t.Errorf("club: %q %v", j.APIToken, err)
	}
	if j, err := c.Site("set"); err != nil || j.APIToken != "kept" {
		t.Errorf("an api_token wins: %q %v", j.APIToken, err)
	}
	if _, err := c.Site("bad"); err == nil || !strings.Contains(err.Error(), "api_token_cmd false") {
		t.Errorf("a failing command: %v", err)
	}
	if g, err := (GitLabConfig{TokenCmd: []string{"echo", "gl-1"}}).WithToken(); err != nil || g.Token != "gl-1" {
		t.Errorf("gitlab token_cmd: %q %v", g.Token, err)
	}
}

// TestBadValues: a value of the wrong type is skipped with a warning, the
// rest still loads, and a lone value where a list goes is a list of one.
func TestBadValues(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	raw := "jira:\n  base_url: https://x.test\n  projects: ABC\nui:\n  home: work\n  card_limit: lots\n  panel_width: 40\n  keys: {search: [f, {x: 1}]}\n  card_styles:\n    - when: a\n      fade: maybe\ngitlab:\n  base_url: https://g.test\nsites:\n  w:\n    projects: [A, B]\n    timeout: [1]\nrules:\n  - name: r\n    on: status\n"
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Jira.Projects, []string{"ABC"}) || !slices.Equal(c.UI.Home, []string{"work"}) || !slices.Equal(c.Sites["w"].Projects, []string{"A", "B"}) {
		t.Errorf("lone values: %q %q %q", c.Jira.Projects, c.UI.Home, c.Sites["w"].Projects)
	}
	if c.Jira.BaseURL != "https://x.test" || c.UI.PanelWidth != 40 || c.UI.CardLimit != 0 || len(c.GitLab) != 0 || len(c.Rules) != 1 || len(c.UI.CardStyles) != 1 || c.UI.CardStyles[0].When != "a" {
		t.Errorf("the rest: %+v %+v %+v", c.Jira, c.UI, c.GitLab)
	}
	want := []string{
		`ui.card_limit: wants a number, not "lots"; ignored`,
		`ui.keys.search: wants a list of text, not a list; ignored`,
		`ui.card_styles[0].fade: wants true or false, not "maybe"; ignored`,
		`gitlab: wants a list, not key: value pairs; ignored`,
		`sites.w.timeout: wants text, not a list; ignored`,
	}
	if !slices.Equal(c.Warnings, want) {
		t.Errorf("got %q\nwant %q", c.Warnings, want)
	}
	if err := os.WriteFile(p, []byte("ui: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(p); err == nil {
		t.Error("YAML that does not parse loaded")
	}
}

// TestWorkArgsYAML: a flat list applies only to work_agent (so claude flags
// aren't passed to agy); a map configures arguments per agent kind.
func TestWorkArgsYAML(t *testing.T) {
	var flat UIConfig
	if err := yaml.Unmarshal([]byte("work_args: [--append-system-prompt, \"User is working on {key}\"]\n"), &flat); err != nil {
		t.Fatal(err)
	}
	wantClaude := []string{"--append-system-prompt", "User is working on {key}"}
	if got := flat.WorkArgs.For("claude", "claude"); !slices.Equal(got, wantClaude) {
		t.Errorf("flat for claude = %q, want %q", got, wantClaude)
	}
	if got := flat.WorkArgs.For("agy", "claude"); len(got) != 0 {
		t.Errorf("flat for agy = %q, want empty", got)
	}
	if got := flat.WorkArgs.For("agy", "agy"); !slices.Equal(got, wantClaude) {
		t.Errorf("flat when work_agent=agy = %q, want %q", got, wantClaude)
	}
	out, err := yaml.Marshal(flat.WorkArgs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `"":`) {
		t.Errorf("flat WorkArgs marshaled with empty key: %s", out)
	}

	var byAgent UIConfig
	raw := "work_args:\n  claude: [--append-system-prompt, \"User is working on {key}\"]\n  agy: [--mode, auto]\n"
	if err := yaml.Unmarshal([]byte(raw), &byAgent); err != nil {
		t.Fatal(err)
	}
	if got := byAgent.WorkArgs.For("claude", "claude"); !slices.Equal(got, wantClaude) {
		t.Errorf("map for claude = %q, want %q", got, wantClaude)
	}
	if got := byAgent.WorkArgs.For("agy", "claude"); !slices.Equal(got, []string{"--mode", "auto"}) {
		t.Errorf("map for agy = %q", got)
	}
	if got := byAgent.WorkArgs.For("codex", "claude"); len(got) != 0 {
		t.Errorf("map for codex = %q, want empty", got)
	}
}
