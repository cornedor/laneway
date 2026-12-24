package jira

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/cornedor/adf"
	"github.com/cornedor/laneway/internal/safeterm"
)

// mentioned is each person a's description and comments mention, once per
// name a mention reads.
func mentioned(a apiIssue) []User {
	raws := []json.RawMessage{a.Fields.Description}
	if a.Fields.Comment != nil {
		for _, ac := range a.Fields.Comment.Comments {
			raws = append(raws, ac.Body)
		}
	}
	var out []User
	var walk func(n adf.Node)
	walk = func(n adf.Node) {
		if n.Type == "mention" {
			id, _ := n.Attrs["id"].(string)
			text, _ := n.Attrs["text"].(string)
			name := safeterm.Line(strings.TrimPrefix(text, "@"))
			if name != "" && !slices.ContainsFunc(out, func(u User) bool { return u.DisplayName == name }) {
				out = append(out, User{AccountID: id, DisplayName: name})
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	for _, raw := range raws {
		var doc adf.Node
		if bytes.Contains(raw, []byte(`"mention"`)) && json.Unmarshal(raw, &doc) == nil {
			walk(doc)
		}
	}
	return out
}
