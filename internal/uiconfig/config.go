// Package uiconfig validates local, declarative terminal layouts for the
// TUI, command line and agent tools without initializing a terminal.
package uiconfig

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"moshpit/internal/session"
)

const (
	RecentLimit     = 3
	MobileRowHeight = 3
)

func BuiltIn(colors Palette) Config {
	return Config{defaultLayout(colors, false), defaultLayout(colors, true)}
}

// Layouts are immutable after decoding. The two views are resolved once per
// edit, never by merging overrides while a frame is being drawn.
type Config struct {
	Desktop, Mobile Layout
}

type Layout struct {
	Colors        Palette
	Borders       bool
	ReducedMotion bool
	Icons         string
	Spinner       string
	Sidebar       struct {
		Position   string
		Width      int
		Logo       bool
		Sections   bool
		RowHeight  int
		Row        [][]string
		TitleStyle *Style
	}
	Chat struct {
		Header     [][]string
		TitleStyle *Style
	}
	Transcript struct {
		MaxWidth    int
		Margin      *int
		Spacing     int
		UserPadding int
		UserStyle   *Style
		Reasoning   bool
		Tools       string
	}
	Composer struct {
		Placeholder        string
		Padding            int
		Compact            bool
		AttachmentPreviews bool
		Style              *Style
	}
	StatusBar struct {
		Hints            bool
		Fields           []string
		ContextThreshold int
		Elapsed          bool
	}
	NewChat struct {
		Title        string
		Animation    bool
		RecentModels int
	}
	Rules []Rule
}

type Rule struct {
	When struct {
		Harness, Project, Status string
		Pinned, Unread, Child    *bool
	}
	TitleStyle *Style
	Reasoning  *bool
	Tools      string
}

type Style struct {
	Color, Background            *Ink
	Bold, Italic, Dim, Underline *bool
}

func defaultLayout(colors Palette, narrow bool) Layout {
	l := Layout{Colors: colors, Borders: true, Icons: "auto", Spinner: "auto"}
	l.Sidebar.Position, l.Sidebar.Logo, l.Sidebar.Sections = "left", true, true
	l.Sidebar.RowHeight = 1
	if narrow {
		l.Sidebar.RowHeight = MobileRowHeight
	}
	l.Transcript.Spacing, l.Transcript.UserPadding = 1, 1
	l.Transcript.Reasoning, l.Transcript.Tools = true, "summary"
	l.Composer.Placeholder, l.Composer.Padding, l.Composer.AttachmentPreviews = "Message…", 2, true
	l.StatusBar.Hints, l.StatusBar.Elapsed = true, true
	l.NewChat.Title, l.NewChat.Animation, l.NewChat.RecentModels = "New chat", true, RecentLimit
	return l
}

func Parse(data []byte, colors Palette) (*Config, error) {
	if len(data) > MaxBytes {
		return nil, errTooLarge
	}
	// Decode independently so slices, styles and rule pointers are never
	// shared with the desktop when a mobile field is replaced.
	decode := func(narrow bool) (Layout, error) {
		cfg := struct {
			Layout
			Mobile json.RawMessage
		}{Layout: defaultLayout(colors, narrow)}
		if err := Decode(data, &cfg); err != nil {
			return Layout{}, err
		}
		if narrow && cfg.Mobile != nil {
			// Decode a replacement list into fresh elements. Otherwise the
			// JSON decoder would merge old and new rules by index.
			base := cfg.Rules
			cfg.Rules = nil
			if err := Decode(cfg.Mobile, &cfg.Layout); err != nil {
				return Layout{}, err
			}
			if cfg.Rules == nil {
				cfg.Rules = base
			}
		}
		return cfg.Layout, cfg.validate()
	}
	desktop, err := decode(false)
	if err != nil {
		return nil, err
	}
	mobile, err := decode(true)
	if err != nil {
		return nil, fmt.Errorf("mobile: %w", err)
	}
	return &Config{desktop, mobile}, nil
}

func (l *Layout) validate() error {
	s, t, c, b, n := l.Sidebar, l.Transcript, l.Composer, l.StatusBar, l.NewChat
	switch {
	case l.Icons != "auto" && l.Icons != "text":
		return fmt.Errorf("icons must be auto or text")
	case l.Spinner != "auto" && l.Spinner != "dots" && l.Spinner != "line" && l.Spinner != "static":
		return fmt.Errorf("spinner must be auto, dots, line or static")
	case s.Position != "left" && s.Position != "right":
		return fmt.Errorf("sidebar.position must be left or right")
	case s.Width != 0 && (s.Width < 23 || s.Width > 200):
		return fmt.Errorf("sidebar.width must be 0 or 23–200")
	case s.RowHeight < 1 || s.RowHeight > 6:
		return fmt.Errorf("sidebar.rowHeight must be 1–6")
	case s.Row != nil && len(s.Row) == 0:
		return fmt.Errorf("sidebar.row needs at least one line")
	case t.MaxWidth != 0 && (t.MaxWidth < 24 || t.MaxWidth > 500):
		return fmt.Errorf("transcript.maxWidth must be 0 or 24–500")
	case t.Margin != nil && (*t.Margin < 0 || *t.Margin > 20):
		return fmt.Errorf("transcript.margin must be 0–20")
	case t.Spacing < 0 || t.Spacing > 3 || t.UserPadding < 0 || t.UserPadding > 3:
		return fmt.Errorf("transcript.spacing and userPadding must be 0–3")
	case !validTools(t.Tools):
		return fmt.Errorf("transcript.tools must be summary, expanded or hidden")
	case c.Padding < 0 || c.Padding > 8:
		return fmt.Errorf("composer.padding must be 0–8")
	case !uiLabel(c.Placeholder):
		return fmt.Errorf("composer.placeholder must be one line of up to 128 characters")
	case b.ContextThreshold < 0 || b.ContextThreshold > 100:
		return fmt.Errorf("statusBar.contextThreshold must be 0–100")
	case !uiLabel(n.Title) || strings.TrimSpace(n.Title) == "":
		return fmt.Errorf("newChat.title must be a nonempty line of up to 128 characters")
	case n.RecentModels < 1 || n.RecentModels > RecentLimit:
		return fmt.Errorf("newChat.recentModels must be 1–%d", RecentLimit)
	case len(l.Rules) > 32:
		return fmt.Errorf("at most 32 UI rules are allowed")
	}
	for i, r := range l.Rules {
		w := r.When
		if w.Harness != "" {
			found := false
			for _, a := range session.Agents {
				found = found || strings.EqualFold(a.Name, w.Harness)
			}
			if !found {
				return fmt.Errorf("rules[%d]: unknown harness %q", i, w.Harness)
			}
		}
		switch w.Status {
		case "", "ready", "working", "waiting", "done", "error", "cancelled", "question", "approval":
		default:
			return fmt.Errorf("rules[%d]: unknown status %q", i, w.Status)
		}
		if r.Tools != "" && !validTools(r.Tools) {
			return fmt.Errorf("rules[%d].tools must be summary, expanded or hidden", i)
		}
	}
	if err := validateRows("sidebar.row", s.Row); err != nil {
		return err
	}
	if err := validateRows("chat.header", l.Chat.Header); err != nil {
		return err
	}
	if len(b.Fields) > 0 {
		return validateRows("statusBar.fields", [][]string{b.Fields})
	}
	return nil
}

func uiLabel(s string) bool {
	return len([]rune(s)) <= 128 && strings.IndexFunc(s, unicode.IsControl) == -1
}

func validTools(v string) bool {
	return v == "summary" || v == "expanded" || v == "hidden"
}

func validateRows(name string, rows [][]string) error {
	if len(rows) > 3 {
		return fmt.Errorf("%s supports up to 3 lines", name)
	}
	for i, row := range rows {
		if len(row) == 0 || len(row) > 10 {
			return fmt.Errorf("%s line %d needs 1–10 fields", name, i+1)
		}
		seen := map[string]bool{}
		for _, field := range row {
			switch field {
			case "title", "harness", "model", "project", "thinking", "fast", "age", "pin", "draft", "tokens", "context", "cost", "elapsed":
			case "icon", "status", "spacer":
				if name == "statusBar.fields" {
					return fmt.Errorf("%s does not support %q", name, field)
				}
			default:
				return fmt.Errorf("%s: unknown field %q", name, field)
			}
			if seen[field] {
				return fmt.Errorf("%s line %d repeats %q", name, i+1, field)
			}
			seen[field] = true
		}
		if seen["spacer"] && len(row) == 1 {
			return fmt.Errorf("%s line %d needs a field beside spacer", name, i+1)
		}
	}
	return nil
}
