package session

import (
	"fmt"
	"strings"
)

// Attachments is an immutable snapshot. Drafts and queued commands may share it.
// Items are ordered by their marker's byte offset in the visible draft.
type Attachments struct {
	Items []Attachment
}

type Attachment struct {
	ID, Start     int
	Text          string `json:",omitempty"`
	Path, Digest  string `json:",omitempty"`
	Width, Height int    `json:",omitempty"`
}

func (a Attachment) Label() string {
	if a.Path != "" {
		return fmt.Sprintf("[Image #%d]", a.ID)
	}
	return fmt.Sprintf("[Text #%d]", a.ID)
}

func (a Attachment) End() int { return a.Start + len(a.Label()) }

func (a *Attachments) List() []Attachment {
	if a == nil {
		return nil
	}
	return a.Items
}

func (a *Attachments) Valid(text string) bool {
	end := 0
	for _, item := range a.List() {
		if item.ID <= 0 || item.Start < end || item.Start > len(text) || !strings.HasPrefix(text[item.Start:], item.Label()) {
			return false
		}
		end = item.End()
	}
	return true
}

// Image bytes travel only on submission. Drafts keep a local path and a digest.
type Image struct {
	MimeType string
	Data     []byte
}
