package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/cornedor/adf"
)

// Description fetches the issue's description as its ADF document.
func (c *Client) Description(ctx context.Context, key string) (json.RawMessage, error) {
	return c.RawField(ctx, key, "description")
}

// RawField fetches one field of the issue as Jira has it: a rich-text one
// as its ADF document, null when empty.
func (c *Client) RawField(ctx context.Context, key, id string) (json.RawMessage, error) {
	if !c.Enabled() {
		return nil, errNotConfigured
	}
	var resp struct {
		Fields map[string]json.RawMessage `json:"fields"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/api/3/issue/"+url.PathEscape(key)+"?fields="+url.QueryEscape(id), key, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Fields[id], nil
}

// SetDescription writes markdown as the issue's description, placeholder
// lines put back from kept; blank clears it. base is as SetDoc's.
func (c *Client) SetDescription(ctx context.Context, key, md string, kept []json.RawMessage, base string) error {
	return c.SetDoc(ctx, key, "description", md, kept, base)
}

// ErrDocChanged is a save refused because the document changed in Jira
// since the editor opened on it.
var ErrDocChanged = errors.New("it changed in Jira since you opened it")

// DocChangedError is ErrDocChanged with the document Jira has now.
type DocChangedError struct{ Raw json.RawMessage }

func (e *DocChangedError) Error() string   { return ErrDocChanged.Error() }
func (e *DocChangedError) Is(t error) bool { return t == ErrDocChanged }

// SetDoc writes markdown as field id of key (the description, a rich-text
// field), placeholder lines put back from kept; blank clears it. With a
// base (adf.Fingerprint) it reads the field first and, when it is no longer that
// document, fails with a *DocChangedError, writing nothing. Jira has no
// conditional write for an issue, so the moment between the two is open.
// When Jira can't be reached the check is skipped: the write is queued.
func (c *Client) SetDoc(ctx context.Context, key, id, md string, kept []json.RawMessage, base string) error {
	return c.writeDoc(ctx, key, id, base, func() (any, error) {
		if strings.TrimSpace(md) == "" {
			return nil, nil
		}
		return adf.FromMarkdownKept(c.EmbedImages(ctx, md), kept), nil
	})
}

// SetDocADF is SetDoc with the document as ADF; one with no content clears
// the field.
func (c *Client) SetDocADF(ctx context.Context, key, id string, doc json.RawMessage, base string) error {
	v, err := adf.Check(doc)
	if err != nil {
		return err
	}
	return c.writeDoc(ctx, key, id, base, func() (any, error) {
		if v == nil {
			return nil, nil
		}
		return v, nil
	})
}

func (c *Client) writeDoc(ctx context.Context, key, id, base string, doc func() (any, error)) error {
	if !c.Enabled() {
		return errNotConfigured
	}
	if base != "" {
		raw, err := c.RawField(ctx, key, id)
		switch {
		case err != nil && !unreached(err):
			return err
		case err == nil && adf.Fingerprint(raw) != base:
			return &DocChangedError{Raw: raw}
		}
	}
	v, err := doc()
	if err != nil {
		return err
	}
	body := map[string]any{"fields": map[string]any{id: v}}
	if err := c.do(ctx, http.MethodPut, "/rest/api/3/issue/"+url.PathEscape(key), key, body, nil); err != nil {
		return err
	}
	c.Invalidate(key)
	return nil
}

// ToggleTask checks or unchecks the description's nth action item (from
// 1, in reading order, those in tables not counted, as the panel draws
// them), leaving the rest of the document as it is. It fails, writing
// nothing, when the description no longer has total items or the nth
// isn't in the state the panel showed.
func (c *Client) ToggleTask(ctx context.Context, key string, n, total int, done bool) error {
	raw, err := c.Description(ctx, key)
	if err != nil {
		return err
	}
	doc, err := adf.ToggleTask(raw, n, total, done)
	if err != nil {
		return err
	}
	body := map[string]any{"fields": map[string]any{"description": doc}}
	if err := c.do(ctx, http.MethodPut, "/rest/api/3/issue/"+url.PathEscape(key), key, body, nil); err != nil {
		return err
	}
	c.Invalidate(key)
	return nil
}

// SetComment replaces comment id's body with markdown, placeholder lines
// put back from kept.
func (c *Client) SetComment(ctx context.Context, key, id, md string, kept []json.RawMessage) error {
	if strings.TrimSpace(md) == "" {
		return fmt.Errorf("jira: empty comment")
	}
	raw, _ := json.Marshal(adf.FromMarkdownKept(c.EmbedImages(ctx, md), kept))
	return c.SetCommentADF(ctx, key, id, raw)
}

// SetCommentADF replaces comment id's body with doc, an ADF document.
func (c *Client) SetCommentADF(ctx context.Context, key, id string, doc json.RawMessage) error {
	if !c.Enabled() {
		return errNotConfigured
	}
	v, err := adf.Check(doc)
	if err != nil {
		return err
	}
	if v == nil {
		return fmt.Errorf("jira: empty comment")
	}
	path := "/rest/api/3/issue/" + url.PathEscape(key) + "/comment/" + url.PathEscape(id)
	if err := c.do(ctx, http.MethodPut, path, key, map[string]any{"body": v}, nil); err != nil {
		return err
	}
	c.Invalidate(key)
	return nil
}

// DeleteComment deletes comment id on key.
func (c *Client) DeleteComment(ctx context.Context, key, id string) error {
	if !c.Enabled() {
		return errNotConfigured
	}
	path := "/rest/api/3/issue/" + url.PathEscape(key) + "/comment/" + url.PathEscape(id)
	if err := c.do(ctx, http.MethodDelete, path, key, nil, nil); err != nil {
		return err
	}
	c.Invalidate(key)
	return nil
}

// DeleteIssue deletes key, and its subtasks with it when subtasks is set;
// Jira refuses an issue with subtasks otherwise.
func (c *Client) DeleteIssue(ctx context.Context, key string, subtasks bool) error {
	if !c.Enabled() {
		return errNotConfigured
	}
	path := "/rest/api/3/issue/" + url.PathEscape(key) + "?deleteSubtasks=" + strconv.FormatBool(subtasks)
	if err := c.do(ctx, http.MethodDelete, path, key, nil, nil); err != nil {
		return err
	}
	c.Invalidate(key)
	return nil
}
