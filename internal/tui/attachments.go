package tui

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
	"moshpit/internal/session"
)

const maxImageBytes = 20 << 20

func imageExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

// Rex pastes dropped files and screenshots as paths, sometimes shell-quoted.
// Only a paste consisting entirely of local image paths can attach files.
func imagePaths(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 32<<10 || !strings.Contains(text, "/") {
		return nil
	}
	// Some terminals paste one literal path, including unescaped spaces.
	if filepath.IsAbs(text) && imageExtension(text) && strings.Contains(text, " ") && !strings.Contains(text, "\n") {
		if info, err := os.Stat(text); err == nil && info.Mode().IsRegular() {
			return []string{text}
		}
	}
	var paths []string
	for text != "" {
		var b strings.Builder
		var quote rune
		for len(text) > 0 {
			r, n := utf8.DecodeRuneInString(text)
			text = text[n:]
			switch {
			case quote == 0 && strings.ContainsRune(" \t\n", r):
				goto done
			case quote == 0 && (r == '\'' || r == '"'):
				quote = r
			case quote != 0 && r == quote:
				quote = 0
			case quote != '\'' && r == '\\' && len(text) > 0:
				r, n = utf8.DecodeRuneInString(text)
				text = text[n:]
				b.WriteRune(r)
			default:
				b.WriteRune(r)
			}
		}
	done:
		path := b.String()
		if strings.HasPrefix(path, "file://") {
			u, err := url.Parse(path)
			if err != nil || u.Host != "" && u.Host != "localhost" {
				return nil
			}
			path = u.Path
		}
		if quote != 0 || !filepath.IsAbs(path) || !imageExtension(path) {
			return nil
		}
		paths = append(paths, path)
		text = strings.TrimSpace(text)
	}
	return paths
}

func readImage(path string) (session.Attachment, session.Image, error) {
	var a session.Attachment
	var img session.Image
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImageBytes {
		return a, img, fmt.Errorf("expected a readable image up to 20 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return a, img, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes {
		return a, img, fmt.Errorf("could not read image within 20 MiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return a, img, fmt.Errorf("invalid or unsupported image")
	}
	a.Path, a.Width, a.Height = path, cfg.Width, cfg.Height
	a.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
	return a, session.Image{MimeType: "image/" + format, Data: data}, nil
}

func (m *model) pasteComposer(text string) {
	m.notice = ""
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var items []session.Attachment
	if m.legacyPaste {
		if len(imagePaths(text)) > 0 {
			m.notice = "Restart the Moshpit server for image attachments"
		}
	} else if paths := imagePaths(text); len(paths) > 0 {
		for _, path := range paths {
			a, _, err := readImage(path)
			if err != nil {
				m.notice = "Pasted as text: " + err.Error()
				items = nil
				break
			}
			items = append(items, a)
		}
	} else if strings.Count(strings.TrimSuffix(text, "\n"), "\n") >= 10 || utf8.RuneCountInString(text) > 1000 {
		items = append(items, session.Attachment{Text: text})
	}
	c := m.chat()
	m.selection.deleteDraft(c)
	if len(items) == 0 {
		c.insert(text)
	}
	for _, a := range items {
		c.attach(a)
	}
	c.Scroll = session.Latest
	m.matchCompletions()
}

func (c *chat) attach(a session.Attachment) {
	a.ID = 1
	for _, other := range c.Attachments.List() {
		a.ID = max(a.ID, other.ID+1)
	}
	a.Start = c.Cursor
	c.insert(a.Label())
	items := slices.Clone(c.Attachments.List())
	i, _ := slices.BinarySearchFunc(items, a.Start, func(item session.Attachment, start int) int { return item.Start - start })
	c.Attachments = &session.Attachments{Items: slices.Insert(items, i, a)}
}

// A marker is an indivisible editing unit. Typed text that happens to look
// like a marker has no attachment and is always ordinary text.
func (c *chat) snap(offset int, right bool) int {
	for _, a := range c.Attachments.List() {
		if offset > a.Start && offset < a.End() {
			if right {
				return a.End()
			}
			return a.Start
		}
	}
	return offset
}

func (c *chat) replace(start, end int, text string) {
	start, end = c.snap(start, false), c.snap(end, true)
	items := c.Attachments.List()
	if len(items) > 0 && start < items[len(items)-1].End() {
		var kept []session.Attachment
		for _, a := range items {
			if a.Start >= end {
				a.Start += len(text) - (end - start)
			} else if a.Start >= start {
				continue
			}
			kept = append(kept, a)
		}
		c.Attachments = nil
		if len(kept) > 0 {
			c.Attachments = &session.Attachments{Items: kept}
		}
	}
	c.Draft = c.Draft[:start] + text + c.Draft[end:]
	c.Cursor = start + len(text)
}

func (c *chat) expandedText(start, end int) string {
	var out strings.Builder
	for _, a := range c.Attachments.List() {
		if a.Path == "" && start <= a.Start && a.End() <= end {
			out.WriteString(c.Draft[start:a.Start])
			out.WriteString(a.Text)
			start = a.End()
		}
	}
	out.WriteString(c.Draft[start:end])
	return out.String()
}

func (c *chat) prompt() (session.Command, error) {
	cmd := session.Command{Kind: session.Prompt, ID: c.ID, RunID: c.RunID, Agent: c.Agent, Model: c.Model, Text: c.Draft}
	interval, start, err := loopArgs(c.Draft)
	if err != nil {
		return session.Command{}, err
	}
	if interval != 0 {
		if c.Loop != nil {
			return session.Command{}, fmt.Errorf("Use /stop before starting another loop in this chat")
		}
		cmd.Kind, cmd.Interval = session.StartLoop, interval
	} else if c.Attachments == nil {
		return cmd, nil
	}
	for _, a := range c.Attachments.List() {
		if a.Path == "" {
			continue
		}
		current, img, err := readImage(a.Path)
		if err != nil || current.Digest != a.Digest {
			return session.Command{}, fmt.Errorf("Image #%d changed or is unavailable. Remove it and paste again", a.ID)
		}
		cmd.Images = append(cmd.Images, img)
	}
	// Preserve the editable form for a rejected submission.
	cmd.Draft = &session.Draft{Text: c.Draft, Cursor: c.Cursor, Attachments: c.Attachments}
	cmd.Text = c.expandedText(start, len(c.Draft))
	return cmd, nil
}

// Restore an unsuccessful prompt before any new typing. Reinsert its markers
// so their numbers don't collide with attachments pasted while waiting.
func (c *chat) restorePrompt(cmd *session.Command) {
	if d := cmd.Draft; d != nil && c.Draft == "" {
		c.Draft, c.Cursor, c.Attachments = d.Text, d.Cursor, d.Attachments
		return
	}
	cursor := c.Cursor
	c.Cursor = 0
	if d := cmd.Draft; d != nil {
		pos := 0
		for _, a := range d.Attachments.List() {
			c.insert(d.Text[pos:a.Start])
			c.attach(a)
			pos = a.End()
		}
		c.insert(d.Text[pos:])
	} else {
		c.insert(cmd.Text)
	}
	c.Cursor += cursor
}
