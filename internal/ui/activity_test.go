package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/cornedor/laneway/internal/jira"
)

// TestActivityTabs: ] and [ walk the tabs (wrapping), History loads on
// first show and draws each change; the tab stays for the next issue.
func TestActivityTabs(t *testing.T) {
	m := loadedJiraModel(t)
	if c := ansi.Strip(m.refView.GetContent()); !strings.Contains(c, "Comments (0)  History  Work log  All") || !strings.Contains(c, "no comments yet") {
		t.Fatalf("comments tab:\n%s", c)
	}
	out, cmd := m.handleRefKey(keyMsg(t, "]"))
	m = out.(Model)
	if m.activityTab != activityHistory || cmd == nil || !strings.Contains(ansi.Strip(m.refView.GetContent()), "loading…") {
		t.Fatalf("tab %d, cmd %v", m.activityTab, cmd != nil)
	}
	when := time.Date(2025, 9, 25, 9, 0, 0, 0, time.Local) // over a week back: the full date
	out, _ = m.handleActivityLoaded(activityLoadedMsg{key: "ABC-1",
		changes: []jira.InboxEntry{{Who: "Bob", When: when, What: "status: To Do → Done · labels: — → ui"}},
		logs:    []jira.Worklog{{Author: "Ann", Started: when.Add(time.Hour), Seconds: 5400, Comment: "review"}}})
	m = out.(Model)
	c := ansi.Strip(m.refView.GetContent())
	if !strings.Contains(c, "Bob · 2025-09-25 09:00") || !strings.Contains(c, "status To Do → Done") || !strings.Contains(c, "labels — → ui") {
		t.Fatalf("history:\n%s", c)
	}
	out, cmd = m.handleRefKey(keyMsg(t, "]"))
	if m = out.(Model); cmd != nil || !strings.Contains(ansi.Strip(m.refView.GetContent()), "logged 1h 30m") {
		t.Fatalf("work log: cmd %v\n%s", cmd != nil, ansi.Strip(m.refView.GetContent()))
	}
	out, _ = m.handleRefKey(keyMsg(t, "]"))
	m = out.(Model)
	c = ansi.Strip(m.refView.GetContent())
	if b, a := strings.Index(c, "Bob ·"), strings.Index(c, "Ann ·"); b < 0 || a < b {
		t.Fatalf("all, oldest first:\n%s", c)
	}
	out, _ = m.handleRefKey(keyMsg(t, "]"))
	if m = out.(Model); m.activityTab != activityComments {
		t.Fatalf("] past All: tab %d", m.activityTab)
	}
	out, _ = m.handleRefKey(keyMsg(t, "["))
	if m = out.(Model); m.activityTab != activityAll {
		t.Fatalf("[ before Comments: tab %d", m.activityTab)
	}
	// Another issue keeps the tab and fetches its own history.
	out, _ = openRefFor(m, "ABC-2")
	m = out.(Model)
	_, cmd = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-2", issue: &jira.Issue{Key: "ABC-2"}})
	if cmd == nil {
		t.Error("the next issue should load its history")
	}
}

// TestCommentsScrollToLatest: opening oldest-first comments scrolls to the
// panel's end, where the latest is; newest first leaves the tab row on top.
func TestCommentsScrollToLatest(t *testing.T) {
	for _, newest := range []bool{false, true} {
		m := loadedJiraModel(t)
		m.opts.newestFirst = newest
		for i := range 40 {
			m.jiraIssue.Comments = append(m.jiraIssue.Comments, jira.Comment{ID: fmt.Sprint(i), Author: "Ada", Body: fmt.Sprintf("comment %d", i)})
		}
		m.switchActivity(activityHistory)
		m.refView.GotoTop()
		m.switchActivity(activityComments)
		if newest != !m.refView.AtBottom() {
			t.Errorf("newest %v: at bottom %v", newest, m.refView.AtBottom())
		}
	}
}

// TestActivityWhileLoading: ] during a reload, as after a logged worklog,
// counts: the issue comes back on that tab, with its history asked.
func TestActivityWhileLoading(t *testing.T) {
	m := loadedJiraModel(t)
	m.loadCurrentRef()
	for range 2 {
		out, _ := m.handleRefKey(keyMsg(t, "]"))
		m = out.(Model)
	}
	out, cmd := m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{Key: "ABC-1"}})
	if m = out.(Model); m.activityTab != activityWorklog || cmd == nil || !m.activity.loading {
		t.Fatalf("tab %d, cmd %v, loading %v", m.activityTab, cmd != nil, m.activity.loading)
	}
}

// TestActivityClick: a click on a tab opens it.
func TestActivityClick(t *testing.T) {
	m := loadedJiraModel(t)
	out, _ := m.handleRefKey(keyMsg(t, "]"))
	m = out.(Model)
	if m.activityLine < 0 {
		t.Fatal("tab row not found")
	}
	lines := strings.Split(m.refView.GetContent(), "\n")
	y := 1 + m.crumbRows() + visualRowsBefore(lines, m.activityLine, m.refView.Width()) - m.refView.YOffset()
	listW, _ := m.jiraListWidth(m.width)
	x := listW + 1 + strings.Index(ansi.Strip(lines[m.activityLine]), "Work log") + 2
	out, _ = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m = out.(Model); m.activityTab != activityWorklog {
		t.Errorf("tab %d after a click on Work log", m.activityTab)
	}
}

func TestActivityTabAt(t *testing.T) {
	line := " Comments (2)  History  Work log  All   [ ]"
	for col, want := range map[int]int{0: -1, 1: 0, 12: 0, 13: -1, 15: 1, 24: 2, 34: 3, 38: -1} {
		if got := activityTabAt(line, col, 2); got != want {
			t.Errorf("col %d: %d, want %d", col, got, want)
		}
	}
}

// TestCommentBylineClick: a click on a comment's byline replies to it, a
// threaded reply's too.
func TestCommentBylineClick(t *testing.T) {
	m := configuredJiraModel(t, "ABC")
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	when := time.Date(2025, 9, 25, 9, 0, 0, 0, time.Local) // over a week back: the full date
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{Key: "ABC-1", Comments: []jira.Comment{
		{ID: "1", Author: "Ann", Created: when, Body: "first"},
		{ID: "2", Author: "Bob", Created: when.Add(time.Hour), Body: "second", ParentID: "1"},
	}}})
	m = out.(Model)
	lines := strings.Split(m.refView.GetContent(), "\n")
	at := -1
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), "│ Bob · ") {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no reply byline:\n%s", ansi.Strip(m.refView.GetContent()))
	}
	y := 1 + m.crumbRows() + visualRowsBefore(lines, at, m.refView.Width()) - m.refView.YOffset()
	listW, _ := m.jiraListWidth(m.width)
	out, _ = m.Update(tea.MouseClickMsg{X: listW + 4, Y: y, Button: tea.MouseLeft})
	if m = out.(Model); !m.jiraCommentActive || m.jiraCommentReplyTo != "Bob" {
		t.Errorf("composer %v, reply to %q", m.jiraCommentActive, m.jiraCommentReplyTo)
	}
}

// TestCommentActions: each comment has a row of actions: reply on
// anyone's, edit and delete (clicked twice) on your own, a threaded reply too.
func TestCommentActions(t *testing.T) {
	var deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/3/myself":
			fmt.Fprint(w, `{"accountId":"me1","displayName":"Me"}`)
		case r.Method == http.MethodDelete:
			deleted = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	m := configuredJiraModel(t, "ABC")
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	if _, err := m.jiraClient.Myself(context.Background()); err != nil {
		t.Fatal(err)
	}
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	when := time.Date(2025, 9, 25, 9, 0, 0, 0, time.Local)
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{Key: "ABC-1", Comments: []jira.Comment{
		{ID: "1", Author: "Ann", AuthorID: "ann", Created: when, Body: "first"},
		{ID: "2", Author: "Me", AuthorID: "me1", Created: when.Add(time.Hour), Body: "second", ParentID: "1", Raw: json.RawMessage(`{"type":"doc","version":1,"content":[]}`)},
	}}})
	m = out.(Model)
	content := ansi.Strip(m.refView.GetContent())
	if strings.Count(content, "↩ reply · ✎ edit · ✕ delete") != 1 || strings.Count(content, "↩ reply") != 2 {
		t.Fatalf("action rows:\n%s", content)
	}
	click := func(label string) tea.Cmd {
		t.Helper()
		lines := strings.Split(m.refView.GetContent(), "\n")
		for i, l := range lines {
			plain := ansi.Strip(l)
			col := strings.Index(plain, label)
			if col < 0 || !strings.Contains(plain, "✎ edit") {
				continue
			}
			y := 1 + m.crumbRows() + visualRowsBefore(lines, i, m.refView.Width()) - m.refView.YOffset()
			listW, _ := m.jiraListWidth(m.width)
			x := listW + 1 + ansi.StringWidth(plain[:col])
			out, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			m = out.(Model)
			return cmd
		}
		t.Fatalf("no %q on screen", label)
		return nil
	}
	if cmd := click("✎ edit"); cmd == nil {
		t.Fatal("edit did nothing")
	} else if msg, ok := cmd().(descLoadedMsg); !ok || msg.comment != "2" {
		t.Errorf("edit = %#v", msg)
	}
	if cmd := click("✕ delete"); cmd != nil || !strings.Contains(ansi.Strip(m.refView.GetContent()), "delete? again") {
		t.Fatalf("first delete click should ask")
	}
	cmd := click("✕ delete")
	if cmd == nil {
		t.Fatal("second click did not delete")
	}
	cmd()
	if deleted != "/rest/api/3/issue/ABC-1/comment/2" {
		t.Errorf("deleted %q", deleted)
	}
}

// TestCommentKeys: } and { select a comment; R replies to it, enter
// edits your own, delete twice deletes it, esc lets it go.
func TestCommentKeys(t *testing.T) {
	var deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/3/myself":
			fmt.Fprint(w, `{"accountId":"me1","displayName":"Me"}`)
		case r.Method == http.MethodDelete:
			deleted = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	m := configuredJiraModel(t, "ABC")
	m.jiraClient = jira.New(jira.Config{BaseURL: srv.URL, Email: "me@x.test", APIToken: "tok"})
	_, _ = m.jiraClient.Myself(context.Background())
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	when := time.Date(2025, 9, 25, 9, 0, 0, 0, time.Local)
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1", issue: &jira.Issue{Key: "ABC-1", Comments: []jira.Comment{
		{ID: "1", Author: "Ann", AuthorID: "ann", Created: when, Body: "first"},
		{ID: "2", Author: "Me", AuthorID: "me1", Created: when.Add(time.Hour), Body: "second", Raw: json.RawMessage(`{"type":"doc","version":1,"content":[]}`)},
	}}})
	m = out.(Model)
	m.focus = focusRef
	press := func(k tea.KeyPressMsg) tea.Cmd {
		t.Helper()
		out, cmd := m.handleRefKey(k)
		m = out.(Model)
		return cmd
	}
	press(keyStr("}"))
	if i, ok := m.selectedComment(); !ok || i != 0 {
		t.Fatalf("} selected %d %v", i, ok)
	}
	if !strings.Contains(m.refView.GetContent(), selectedRow.Render("Ann · ")) && !strings.Contains(m.refView.GetContent(), selectedRow.Render(m.commentByline(m.jiraIssue.Comments[0]))) {
		t.Error("the selected byline is not drawn selected")
	}
	press(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.status != "only your own comments can be deleted" {
		t.Errorf("delete on Ann's: %q", m.status)
	}
	press(keyStr("R"))
	if !m.jiraCommentActive || m.jiraCommentReplyTo != "Ann" {
		t.Fatalf("R: composer %v to %q", m.jiraCommentActive, m.jiraCommentReplyTo)
	}
	m.jiraCommentActive = false
	press(keyStr("}"))
	if cmd := press(keyStr("enter")); cmd == nil {
		t.Fatal("enter on your own did not edit")
	} else if msg, ok := cmd().(descLoadedMsg); !ok || msg.comment != "2" {
		t.Errorf("enter = %#v", msg)
	}
	m.descEdit = nil
	press(tea.KeyPressMsg{Code: tea.KeyDelete})
	cmd := press(tea.KeyPressMsg{Code: tea.KeyDelete})
	if cmd == nil {
		t.Fatal("delete twice did not delete")
	}
	cmd()
	if deleted != "/rest/api/3/issue/ABC-1/comment/2" {
		t.Errorf("deleted %q", deleted)
	}
	press(keyStr("esc"))
	if _, ok := m.selectedComment(); ok || !m.refOpen {
		t.Errorf("esc: selected %v, panel open %v", ok, m.refOpen)
	}
}

// TestStatusLozenge: the panel's status is a lozenge when Jira says its
// category, plain text without one or while the field cursor is on it.
func TestStatusLozenge(t *testing.T) {
	m := configuredJiraModel(t, "ABC")
	out, _ := openRefFor(m, "ABC-1")
	m = out.(Model)
	out, _ = m.handleJiraLoaded(jiraLoadedMsg{gen: m.refGen, key: "ABC-1",
		issue: &jira.Issue{Key: "ABC-1", Status: "In Progress", StatusCategory: "indeterminate"}})
	m = out.(Model)
	if c := ansi.Strip(m.refView.GetContent()); !strings.Contains(c, "Status:    IN PROGRESS ") {
		t.Fatalf("no lozenge:\n%s", c)
	}
	out, _ = m.handleRefKey(keyMsg(t, "tab")) // Summary
	m = out.(Model)
	out, _ = m.handleRefKey(keyMsg(t, "tab")) // Status
	m = out.(Model)
	if c := ansi.Strip(m.refView.GetContent()); !strings.Contains(c, "Status:   In Progress") {
		t.Errorf("selected status should read plain:\n%s", c)
	}
}

func TestRelativeDate(t *testing.T) {
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.Local)
	for d, want := range map[time.Duration]string{
		10 * time.Second:   "just now",
		5 * time.Minute:    "5m ago",
		3 * time.Hour:      "3h ago",
		50 * time.Hour:     "2d ago",
		8 * 24 * time.Hour: "2026-09-18 12:00",
		-2 * time.Hour:     "2026-09-26 14:00",
	} {
		if got := relativeDate(now.Add(-d), now, "2006-01-02 15:04"); got != want {
			t.Errorf("%v ago = %q, want %q", d, got, want)
		}
	}
}

func TestLineDiff(t *testing.T) {
	got := lineDiff("Steps\n1. open\n2. pay\nEnd", "Steps\n1. open cart\n2. pay\nEnd\nNotes", 12)
	want := []string{"- 1. open", "+ 1. open cart", "+ Notes"}
	if !slices.Equal(got, want) {
		t.Errorf("diff = %q", got)
	}
	if got := lineDiff("a", "b\nc\nd", 2); len(got) != 3 || got[2] != "  … 2 more" {
		t.Errorf("capped = %q", got)
	}
}

// TestHistoryDescriptionDiff: a description change shows as the lines it
// changed, other fields as from → to.
func TestHistoryDescriptionDiff(t *testing.T) {
	m := loadedJiraModel(t)
	var b strings.Builder
	m.renderChange(&b, jira.InboxEntry{Who: "Bob", When: time.Now(), Changes: []jira.Change{
		{Field: "status", From: "To Do", To: "Done"},
		{Field: "description", From: "a\nb", To: "a\nc"},
	}})
	out := ansi.Strip(b.String())
	for _, want := range []string{"status To Do → Done", "description changed", "- b", "+ c"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "- a") {
		t.Error("an unchanged line shows")
	}
}

// TestCommentBylineLock: a comment not for everyone says who it is for.
func TestCommentBylineLock(t *testing.T) {
	m := configuredJiraModel(t, "ABC")
	if got := m.commentByline(jira.Comment{Author: "Ann"}); got != "Ann" {
		t.Errorf("everyone: %q", got)
	}
	if got := m.commentByline(jira.Comment{Author: "Ann", Visibility: jira.Visibility{Group: "devs"}}); got != "Ann · 🔒 only devs" {
		t.Errorf("group: %q", got)
	}
}
