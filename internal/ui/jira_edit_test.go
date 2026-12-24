package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cornedor/laneway/internal/jira"
)

// loadedJiraModel returns a model with the panel open and an issue already
// loaded, so the field-edit hotkeys are live.
func loadedJiraModel(t *testing.T) Model {
	t.Helper()
	m := configuredJiraModel(t, "ABC")
	updated, _ := openRefFor(m, "ABC-1")
	got := updated.(Model)
	final, _ := got.handleJiraLoaded(jiraLoadedMsg{
		gen: got.refGen,
		key: "ABC-1",
		issue: &jira.Issue{
			Key: "ABC-1", Summary: "Fix the widget", Status: "To Do",
			Priority: "Medium", PriorityID: "3",
			Assignee: "Ada", AssigneeAccountID: "acc-1",
			StoryPoints: "5",
		},
	})
	return final.(Model)
}

func TestJiraHotkeyOpensStatusPicker(t *testing.T) {
	m := loadedJiraModel(t)
	updated, cmd := m.handleRefKey(keyStr("s"))
	got := updated.(Model)
	if !got.jiraPicker.active || got.jiraPicker.kind != jiraPickStatus {
		t.Fatalf("status picker not active: %+v", got.jiraPicker)
	}
	if !got.jiraPicker.loading {
		t.Error("expected loading state until the fetch returns")
	}
	if got.jiraPicker.issueKey != "ABC-1" {
		t.Errorf("issueKey = %q", got.jiraPicker.issueKey)
	}
	if cmd == nil {
		t.Error("expected a fetch Cmd")
	}
}

func TestJiraHotkeyNoIssueIsNoop(t *testing.T) {
	// While the issue is still loading (no jiraIssue), the edit keys must not
	// open a picker — they fall through to the viewport.
	m := configuredJiraModel(t, "ABC")
	updated, _ := openRefFor(m, "ABC-1")
	got := updated.(Model) // jiraIssue is nil (fetch not run)
	updated, _ = got.handleRefKey(keyStr("p"))
	if updated.(Model).jiraPicker.active {
		t.Error("picker should not open before an issue is loaded")
	}
}

func TestJiraHotkeyOpensPointsInput(t *testing.T) {
	m := loadedJiraModel(t)
	updated, _ := m.handleRefKey(keyStr("P"))
	got := updated.(Model)
	if !got.jiraFieldActive {
		t.Fatal("points input not active")
	}
	if got.jiraFieldInput.Value() != "5" {
		t.Errorf("points input seeded %q, want 5", got.jiraFieldInput.Value())
	}
	if got.jiraFieldKey != "ABC-1" {
		t.Errorf("points key = %q", got.jiraFieldKey)
	}
}

func TestJiraPickerLoadedSelectsCurrent(t *testing.T) {
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickPriority, "Set priority", false)
	updated, _ := m.handleJiraPickerLoaded(jiraPickerLoadedMsg{
		gen: m.jiraPicker.gen, seq: m.jiraPicker.fetchSeq, kind: jiraPickPriority,
		items: []jiraPickerItem{
			{id: "1", label: "Highest"},
			{id: "3", label: "Medium", current: true},
			{id: "5", label: "Low"},
		},
	})
	got := updated.(Model)
	if got.jiraPicker.loading {
		t.Error("still loading after result")
	}
	if got.jiraPicker.idx != 1 {
		t.Errorf("cursor idx = %d, want 1 (the current value)", got.jiraPicker.idx)
	}
}

func TestJiraPickerLoadedDropsStale(t *testing.T) {
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickPriority, "Set priority", false)
	updated, _ := m.handleJiraPickerLoaded(jiraPickerLoadedMsg{
		gen: m.jiraPicker.gen + 99, kind: jiraPickPriority,
		items: []jiraPickerItem{{id: "1", label: "Highest"}},
	})
	if !updated.(Model).jiraPicker.loading {
		t.Error("a stale (wrong-gen) result should be ignored, leaving loading set")
	}
}

// pickerHasLabel reports whether the picker currently lists an item labelled
// (prefix-matched) with want.
func pickerHasLabel(m Model, want string) bool {
	for _, it := range m.jiraPicker.items {
		if strings.HasPrefix(it.label, want) {
			return true
		}
	}
	return false
}

func TestJiraAssigneeServerSearch(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/user/assignable/search":
			gotQuery = r.URL.Query().Get("query")
			if gotQuery == "alan" {
				_, _ = w.Write([]byte(`[{"accountId":"a2","displayName":"Alan Turing"}]`))
			} else {
				_, _ = w.Write([]byte(`[{"accountId":"a1","displayName":"Ada Lovelace"},{"accountId":"a2","displayName":"Alan Turing"}]`))
			}
		case "/rest/api/3/myself":
			_, _ = w.Write([]byte(`{"accountId":"me-1","displayName":"Me"}`))
		}
	}))
	defer srv.Close()

	m := loadedJiraModel(t)
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})

	// Open the picker; the initial empty-query search runs and shows the meta
	// rows plus the default page.
	cmd := m.openJiraAssigneePicker()
	if cmd == nil {
		t.Fatal("expected an initial search Cmd")
	}
	updated, _ := m.handleJiraPickerLoaded(cmd().(jiraPickerLoadedMsg))
	m = updated.(Model)
	if gotQuery != "" {
		t.Errorf("initial query = %q, want empty", gotQuery)
	}
	if !pickerHasLabel(m, "Unassigned") || !pickerHasLabel(m, "Ada Lovelace") {
		t.Errorf("default items = %+v", m.jiraPicker.items)
	}
	if it := m.jiraPicker.items[m.jiraPicker.idx]; it.id != "me-1" {
		t.Errorf("cursor on %q, want Assign to me (a enter takes it)", it.label)
	}

	// Type "alan"; each change bumps fetchSeq so stale responses are dropped.
	for _, r := range "alan" {
		u, _ := m.handleJiraPickerKey(keyStr(string(r)))
		m = u.(Model)
	}
	if m.jiraPicker.filter.Value() != "alan" {
		t.Fatalf("filter value = %q, want alan", m.jiraPicker.filter.Value())
	}
	if m.jiraPicker.fetchSeq <= 1 {
		t.Errorf("fetchSeq = %d, expected typing to advance it", m.jiraPicker.fetchSeq)
	}

	// A debounce for a superseded query is ignored.
	if _, c := m.handleJiraAssigneeDebounce(jiraAssigneeDebounceMsg{seq: 1}); c != nil {
		t.Error("stale debounce should be ignored")
	}

	// The latest debounce runs the server search; the results replace the list.
	updated, fetchCmd := m.handleJiraAssigneeDebounce(jiraAssigneeDebounceMsg{seq: m.jiraPicker.fetchSeq})
	m = updated.(Model)
	if fetchCmd == nil {
		t.Fatal("debounce should trigger the server fetch")
	}
	updated, _ = m.handleJiraPickerLoaded(fetchCmd().(jiraPickerLoadedMsg))
	m = updated.(Model)

	if gotQuery != "alan" {
		t.Errorf("server query = %q, want alan", gotQuery)
	}
	if pickerHasLabel(m, "Unassigned") {
		t.Error("meta rows should be hidden while searching")
	}
	if !pickerHasLabel(m, "Alan Turing") || pickerHasLabel(m, "Ada Lovelace") {
		t.Errorf("search items = %+v", m.jiraPicker.items)
	}
}

func TestJiraPickerMoveClamps(t *testing.T) {
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickPriority, "Set priority", false)
	m.jiraPicker.loading = false
	m.jiraPicker.items = []jiraPickerItem{{id: "1"}, {id: "2"}}
	m.jiraPicker.idx = 0
	m.jiraPickerMove(-1) // already at top
	if m.jiraPicker.idx != 0 {
		t.Errorf("idx = %d, want 0", m.jiraPicker.idx)
	}
	m.jiraPickerMove(5) // past the end
	if m.jiraPicker.idx != 1 {
		t.Errorf("idx = %d, want 1 (clamped)", m.jiraPicker.idx)
	}
}

func TestApplyJiraPickSetsPriority(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	m := loadedJiraModel(t)
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	m.startJiraPicker(jiraPickPriority, "Set priority", false)
	m.jiraPicker.loading = false
	m.jiraPicker.items = []jiraPickerItem{{id: "1", label: "Highest"}, {id: "3", label: "Medium"}}
	m.jiraPicker.idx = 0

	updated, cmd := m.applyJiraPick()
	got := updated.(Model)
	if got.jiraPicker.active {
		t.Error("picker should close on apply")
	}
	if !strings.Contains(got.status, "updating ABC-1 priority") {
		t.Errorf("status = %q", got.status)
	}
	if cmd == nil {
		t.Fatal("expected a mutation Cmd")
	}
	msg, ok := cmd().(jiraMutatedMsg)
	if !ok {
		t.Fatalf("cmd returned %T", cmd())
	}
	if msg.err != nil {
		t.Fatalf("mutation failed: %v", msg.err)
	}
	if gotMethod != http.MethodPut || gotPath != "/rest/api/3/issue/ABC-1" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if !strings.Contains(gotBody, `"1"`) || !strings.Contains(gotBody, "priority") {
		t.Errorf("body = %q", gotBody)
	}
	if msg.field != "priority" || msg.key != "ABC-1" {
		t.Errorf("msg = %+v", msg)
	}
}

func TestApplyJiraPointsClears(t *testing.T) {
	const fieldMeta = `[{"id":"customfield_10016","name":"Story point estimate"}]`
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/field" {
			_, _ = w.Write([]byte(fieldMeta))
			return
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	m := loadedJiraModel(t)
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	m.openJiraPointsInput()
	m.jiraFieldInput.SetValue("") // clear the seeded value

	updated, cmd := m.applyJiraField()
	if updated.(Model).jiraFieldActive {
		t.Error("points input should close on apply")
	}
	if cmd == nil {
		t.Fatal("expected a mutation Cmd")
	}
	if msg := cmd().(jiraMutatedMsg); msg.err != nil {
		t.Fatalf("mutation failed: %v", msg.err)
	}
	if !strings.Contains(gotBody, `"customfield_10016":null`) {
		t.Errorf("body = %q, want field cleared to null", gotBody)
	}
}

func TestHandleJiraMutatedReloadsOnSuccess(t *testing.T) {
	m := loadedJiraModel(t)
	prevGen := m.refGen
	updated, cmd := m.handleJiraMutated(jiraMutatedMsg{key: "ABC-1", field: "status"})
	got := updated.(Model)
	if cmd == nil || got.refGen == prevGen {
		t.Error("success should reload the issue (bump refGen, return a fetch Cmd)")
	}
	if !strings.Contains(got.status, "updated") {
		t.Errorf("status = %q", got.status)
	}
}

func TestHandleJiraMutatedError(t *testing.T) {
	m := loadedJiraModel(t)
	updated, cmd := m.handleJiraMutated(jiraMutatedMsg{key: "ABC-1", field: "status", err: fmt.Errorf("boom")})
	got := updated.(Model)
	if cmd != nil {
		t.Error("error path should not reload")
	}
	if !strings.Contains(got.status, "failed") {
		t.Errorf("status = %q", got.status)
	}
}

// TestJiraPickerEnterBeforeSearch: enter while the search for what was typed
// still runs takes no row of the old list; once it answered, enter takes its row.
func TestJiraPickerEnterBeforeSearch(t *testing.T) {
	for name, keys := range map[string][]string{
		"a name":              {"s", "a", "m"},
		"part of Unassigned":  {"e", "d"},
		"typed and cleared":   {"s", "backspace"},
		"a space":             {"space"},
		"enter pressed twice": {"s", "enter"},
	} {
		t.Run(name, func(t *testing.T) {
			var put string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					b, _ := io.ReadAll(r.Body)
					put = string(b)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()

			m := loadedJiraModel(t)
			m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
			m.openJiraAssigneePicker()
			answer := func(m Model, items ...jiraPickerItem) Model {
				tm, _ := m.handleJiraPickerLoaded(jiraPickerLoadedMsg{gen: m.jiraPicker.gen, seq: m.jiraPicker.fetchSeq, kind: jiraPickAssignee, items: items})
				return tm.(Model)
			}
			m = answer(m, jiraPickerItem{label: "Unassigned"},
				jiraPickerItem{id: "acc-2", label: "Assign to me (Mira)", focus: true},
				jiraPickerItem{id: "acc-1", label: "Ada", current: true},
				jiraPickerItem{id: "acc-3", label: "Sam"})
			for _, k := range keys {
				msg := keyStr(k)
				switch k {
				case "backspace":
					msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
				case "space":
					msg = keyMsg(t, k)
				}
				tm, _ := m.handleJiraPickerKey(msg)
				m = tm.(Model)
			}
			tm, cmd := m.handleJiraPickerKey(keyStr("enter"))
			m = tm.(Model)
			if cmd != nil || !m.jiraPicker.active || !m.jiraPicker.loading {
				t.Fatalf("enter before the answer: cmd %v, active %v, loading %v; want the picker loading", cmd != nil, m.jiraPicker.active, m.jiraPicker.loading)
			}
			_, cmd = answer(m, jiraPickerItem{id: "acc-3", label: "Sam"}).handleJiraPickerKey(keyStr("enter"))
			if cmd == nil {
				t.Fatal("enter after the answer picked nothing")
			}
			cmd()
			if !strings.Contains(put, "acc-3") {
				t.Errorf("assigned %s, want acc-3", put)
			}
		})
	}
}

func TestJiraPickerWindowsLongList(t *testing.T) {
	const maxH = 20 // small body area so the window is well under the list size
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickAssignee, "Set assignee", true)
	m.jiraPicker.loading = false
	items := make([]jiraPickerItem, 0, 50)
	for i := 0; i < 50; i++ {
		items = append(items, jiraPickerItem{id: fmt.Sprintf("a%d", i), label: fmt.Sprintf("User %02d", i)})
	}
	m.jiraPicker.items = items

	// Walk the cursor to the bottom; the render windows around it.
	for i := 0; i < len(items)-1; i++ {
		m.jiraPickerMove(1)
	}
	if m.jiraPicker.idx != len(items)-1 {
		t.Fatalf("cursor idx = %d, want %d", m.jiraPicker.idx, len(items)-1)
	}

	// The popup must fit within maxH, window the list (not render all 50), show
	// a "more above" indicator, and keep the selected row visible.
	out := m.renderJiraPicker(maxH)
	if lines := strings.Count(out, "\n") + 1; lines > maxH {
		t.Errorf("rendered picker is %d lines, exceeds maxH %d", lines, maxH)
	}
	if !strings.Contains(out, "more") {
		t.Errorf("expected a scroll indicator, got:\n%s", out)
	}
	if strings.Contains(out, "User 00") {
		t.Error("first item visible while scrolled to the bottom — list did not window")
	}
	if !strings.Contains(out, "User 49") {
		t.Error("selected (last) item not visible in the window")
	}
}

func TestJiraPickerKeyEscCloses(t *testing.T) {
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickStatus, "Set status", false)
	updated, _ := m.handleJiraPickerKey(keyStr("esc"))
	if updated.(Model).jiraPicker.active {
		t.Error("esc should close the picker")
	}
}

// TestJiraEditSummary: e opens the input seeded with the summary; enter
// writes the trimmed text, an unchanged one closes without a write and an
// empty one is refused.
func TestJiraEditSummary(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/rest/api/3/issue/ABC-1" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	m := loadedJiraModel(t)
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	out, _ := m.handleRefKey(keyStr("e"))
	m = out.(Model)
	if !m.jiraFieldActive || m.jiraFieldName != "summary" || m.jiraFieldInput.Value() != "Fix the widget" {
		t.Fatalf("input: active %v, field %q, value %q", m.jiraFieldActive, m.jiraFieldName, m.jiraFieldInput.Value())
	}
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "Edit summary") || !strings.Contains(v, "❯ Fix the widget") {
		t.Error("summary should edit inline in its row, not in a modal")
	}
	out, _ = m.handleKey(keyStr("!"))
	if m = out.(Model); !strings.Contains(ansi.Strip(m.View().Content), "❯ Fix the widget!") {
		t.Error("typing should redraw the row")
	}
	m.jiraFieldInput.SetValue("Fix the widget")
	if out, cmd := m.applyJiraField(); cmd != nil || out.(Model).jiraFieldActive {
		t.Error("unchanged summary should close without a write")
	}
	m.jiraFieldInput.SetValue("  ")
	out, cmd := m.applyJiraField()
	if cmd != nil || !out.(Model).jiraFieldActive || !strings.Contains(out.(Model).status, "empty") {
		t.Error("empty summary should be refused and keep the input")
	}
	m.jiraFieldInput.SetValue(" Fix the gadget ")
	out, cmd = m.applyJiraField()
	if cmd == nil || out.(Model).jiraFieldActive {
		t.Fatal("expected a write and a closed input")
	}
	if msg := cmd().(jiraMutatedMsg); msg.err != nil || msg.field != "summary" {
		t.Fatalf("mutation: %+v", msg)
	}
	if gotBody != `{"fields":{"summary":"Fix the gadget"}}` {
		t.Errorf("body = %q", gotBody)
	}
}

// TestJiraEditLabels: l opens the labels space separated; enter writes the
// set, unchanged closes without a write, and empty clears.
func TestJiraEditLabels(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	m := loadedJiraModel(t)
	m.jiraIssue.Labels = []string{"backend", "urgent"}
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	out, _ := m.handleRefKey(keyStr("l"))
	m = out.(Model)
	if m.jiraFieldName != "labels" || m.jiraFieldInput.Value() != "backend urgent" {
		t.Fatalf("input: field %q, value %q", m.jiraFieldName, m.jiraFieldInput.Value())
	}
	m.jiraFieldInput.SetValue(" backend   urgent ")
	if _, cmd := m.applyJiraField(); cmd != nil {
		t.Error("unchanged labels should not write")
	}
	for _, v := range []string{"backend ui", ""} {
		m.openJiraLabelsInput()
		m.jiraFieldInput.SetValue(v)
		_, cmd := m.applyJiraField()
		if cmd == nil {
			t.Fatalf("%q: no write", v)
		}
		if msg := cmd().(jiraMutatedMsg); msg.err != nil {
			t.Fatal(msg.err)
		}
	}
	if len(bodies) != 2 || bodies[0] != `{"fields":{"labels":["backend","ui"]}}` || bodies[1] != `{"fields":{"labels":[]}}` {
		t.Errorf("bodies = %q", bodies)
	}
}

// TestCommentThread: replies sit under their parent, a reply to a comment
// not loaded stands alone, and a parentId loop can't hide comments.
func TestCommentThread(t *testing.T) {
	cs := []jira.Comment{
		{ID: "1"}, {ID: "2"}, {ID: "3", ParentID: "1"}, {ID: "4", ParentID: "3"},
		{ID: "5", ParentID: "99"},                          // parent not loaded
		{ID: "6", ParentID: "7"}, {ID: "7", ParentID: "6"}, // a loop
		{ID: "8", ParentID: "8"}, // its own parent
	}
	var got []string
	for _, tc := range commentThread(cs) {
		got = append(got, fmt.Sprintf("%s:%d", cs[tc.i].ID, tc.depth))
	}
	if want := "1:0 3:1 4:2 2:0 5:0 8:0 6:0 7:1"; strings.Join(got, " ") != want {
		t.Errorf("thread = %s, want %s", strings.Join(got, " "), want)
	}
}

// TestCommentRepliesIndented: a reply renders behind a bar under its parent.
func TestCommentRepliesIndented(t *testing.T) {
	m := loadedJiraModel(t)
	iss := &jira.Issue{Key: "ABC-1", Comments: []jira.Comment{
		{ID: "1", Author: "Ada", Body: "Question?"},
		{ID: "2", Author: "Bob", Body: "Unrelated"},
		{ID: "3", ParentID: "1", Author: "Cy", Body: "Answer."},
	}}
	got := ansi.Strip(m.renderJiraIssue(iss, 60))
	q, a, u := strings.Index(got, "Question?"), strings.Index(got, "│ Cy"), strings.Index(got, "Unrelated")
	if q < 0 || a < q || u < a || !strings.Contains(got, "│   Answer.") {
		t.Errorf("thread not drawn:\n%s", got)
	}
}

// TestCommentOrder: newest first turns the threads round, not their
// replies; flat lists every comment by date, none indented.
func TestCommentOrder(t *testing.T) {
	cs := []jira.Comment{{ID: "1"}, {ID: "2"}, {ID: "3", ParentID: "1"}, {ID: "4", ParentID: "3"}, {ID: "5"}}
	for _, c := range []struct {
		flat, newest bool
		want         string
	}{
		{false, false, "1:0 3:1 4:2 2:0 5:0"},
		{false, true, "5:0 2:0 1:0 3:1 4:2"},
		{true, false, "1:0 2:0 3:0 4:0 5:0"},
		{true, true, "5:0 4:0 3:0 2:0 1:0"},
	} {
		m := Model{opts: options{flatComments: c.flat, newestFirst: c.newest}}
		var got []string
		for _, tc := range m.commentOrder(cs) {
			got = append(got, fmt.Sprintf("%s:%d", cs[tc.i].ID, tc.depth))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("flat %v newest %v: %s, want %s", c.flat, c.newest, strings.Join(got, " "), c.want)
		}
	}
}

// TestCommentFlatParentRef: a flat reply sits unindented under a cut line
// quoting its parent.
func TestCommentFlatParentRef(t *testing.T) {
	m := loadedJiraModel(t)
	m.opts.flatComments = true
	iss := &jira.Issue{Key: "ABC-1", Comments: []jira.Comment{
		{ID: "1", Author: "Ada", Body: "A question\nthat goes on " + strings.Repeat("and on ", 20)},
		{ID: "2", Author: "Bob", Body: "Unrelated"},
		{ID: "3", ParentID: "1", Author: "Cy", Body: "Answer."},
	}}
	got := ansi.Strip(m.renderJiraIssue(iss, 60))
	if strings.Contains(got, "│ Cy") {
		t.Errorf("flat reply indented:\n%s", got)
	}
	if !regexp.MustCompile(`↪ Ada: A question that goes on [a-z ]*…\nCy`).MatchString(got) {
		t.Errorf("no parent line above the reply:\n%s", got)
	}
	if u, ref := strings.Index(got, "Unrelated"), strings.Index(got, "↪"); ref < u {
		t.Errorf("reply not in date order:\n%s", got)
	}
}

// TestInlineStatusPicker: s drops the transitions under the Status row, not
// in a modal; a click on a row applies it, and the list goes.
func TestInlineStatusPicker(t *testing.T) {
	m := loadedJiraModel(t)
	out, _ := m.Update(keyStr("s"))
	m = out.(Model)
	out, _ = m.Update(jiraPickerLoadedMsg{gen: m.jiraPicker.gen, seq: m.jiraPicker.fetchSeq, kind: jiraPickStatus,
		items: []jiraPickerItem{{id: "11", label: "To Do", current: true}, {id: "21", label: "In Review"}}})
	m = out.(Model)
	v := ansi.Strip(m.View().Content)
	if strings.Contains(v, "Set status") {
		t.Fatal("status picker drawn as a modal")
	}
	if !regexp.MustCompile(`Status: .*\n.*│ +▸ ✓ To Do .*\n.*│ +In Review`).MatchString(v) {
		t.Fatalf("list not under the Status row:\n%s", v)
	}
	y := -1
	for i, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "In Review") {
			y = i
		}
	}
	listW, _ := m.jiraListWidth(m.width)
	out, cmd := m.Update(tea.MouseClickMsg{X: listW + 12, Y: y, Button: tea.MouseLeft})
	m = out.(Model)
	if m.jiraPicker.active || cmd == nil {
		t.Fatalf("click should apply In Review: active %v", m.jiraPicker.active)
	}
	if strings.Contains(ansi.Strip(m.View().Content), "▸ ✓ To Do") {
		t.Error("list still drawn after the pick")
	}
}

// TestInlineCommentComposer: a reply composes under the comment it answers,
// a new comment after the thread; neither is a modal.
func TestInlineCommentComposer(t *testing.T) {
	m := configuredJiraModel(t, "ABC")
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{
		Key: "ABC-1", Summary: "Fix the widget", Status: "To Do",
		Comments: []jira.Comment{{ID: "1", Author: "Ada", Body: "first"}, {ID: "2", Author: "Bob", Body: "second"}},
	}})
	m = out.(Model)
	order := func(v string, words ...string) bool {
		at := 0
		for _, w := range words {
			i := strings.Index(v[at:], w)
			if i < 0 {
				return false
			}
			at += i + len(w)
		}
		return true
	}
	m.openJiraReply(m.jiraIssue.Comments[0])
	out, _ = m.Update(keyMsg(t, "x"))
	m = out.(Model)
	v := m.View()
	c := ansi.Strip(v.Content)
	if strings.Contains(c, "Reply — ABC-1") || !order(c, "first", "│ ┃", "ctrl+s post", "Bob") {
		t.Fatalf("reply should compose under Ada's comment:\n%s", c)
	}
	if v.Cursor == nil {
		t.Error("the terminal cursor should sit in the composer")
	}
	out, _ = m.Update(keyMsg(t, "esc"))
	m = out.(Model)
	m.openJiraCommentInput()
	out, _ = m.Update(keyMsg(t, "x"))
	m = out.(Model)
	if c := ansi.Strip(m.View().Content); strings.Contains(c, "Comment — ABC-1") || !order(c, "first", "second", "┃ x", "ctrl+s post") {
		t.Fatalf("a new comment should compose after the thread:\n%s", c)
	}
}

// TestEmptyStatusPicker: no transitions says so, not "no matches".
func TestEmptyStatusPicker(t *testing.T) {
	m := loadedJiraModel(t)
	gen := m.startJiraPicker(jiraPickStatus, "Set status — ABC-1", false)
	out, _ := m.handleJiraPickerLoaded(jiraPickerLoadedMsg{gen: gen, seq: m.jiraPicker.fetchSeq, kind: jiraPickStatus})
	m = out.(Model)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "no transitions from here") {
		t.Errorf("view:\n%s", view)
	}
	m.jiraPicker.kind, m.jiraPicker.filterable = jiraPickProject, true
	m.jiraPicker.filter.SetValue("zz")
	if got := m.jiraPicker.emptyText(); got != "no matches" {
		t.Errorf("filtered: %q", got)
	}
}

// TestEnterOnHeadingKeepsList: enter on a timesheet's heading keeps it.
func TestEnterOnHeadingKeepsList(t *testing.T) {
	m := loadedJiraModel(t)
	m.startJiraPicker(jiraPickTimesheet, "Today", true)
	m.setJiraPickerItems([]jiraPickerItem{{id: "", label: "── Today"}, {id: "ABC-1", label: "ABC-1 First"}})
	out, _ := m.applyJiraPick()
	if m = out.(Model); !m.jiraPicker.active || m.status != "no issue on this row" {
		t.Errorf("active %v, status %q", m.jiraPicker.active, m.status)
	}
}

// TestCommentEnterIsNewline: enter adds a line to the comment, only ctrl+s
// posts it (a stray enter posted half-written comments).
func TestCommentEnterIsNewline(t *testing.T) {
	m := configuredJiraModel(t, "ABC")
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{Key: "ABC-1", Summary: "Fix the widget"}})
	m = out.(Model)
	m.openJiraCommentInput()
	for _, k := range []string{"a", "enter", "b"} {
		out, _ = m.Update(keyMsg(t, k))
		m = out.(Model)
	}
	if !m.jiraCommentActive || m.jiraCommentInput.Value() != "a\nb" {
		t.Fatalf("after a, enter, b: active %v, text %q", m.jiraCommentActive, m.jiraCommentInput.Value())
	}
	out, cmd := m.Update(keyMsg(t, "ctrl+s"))
	m = out.(Model)
	if m.jiraCommentActive || cmd == nil {
		t.Errorf("ctrl+s should post: active %v, cmd %v", m.jiraCommentActive, cmd != nil)
	}
}
