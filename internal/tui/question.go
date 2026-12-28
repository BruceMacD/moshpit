package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

// Partial answers belong to this terminal. Switching chats preserves them,
// but another terminal's response or a withdrawal discards them immediately.
type questionForm struct {
	*session.QuestionSet
	fields         []questionField
	page, scroll   int
	deferred, sent bool
	notice         string
}

type questionField struct {
	choice   int
	selected []int
	input    chat // Reuse the draft editor without changing the chat's saved draft.
}

func (m *model) syncQuestion(c *session.Chat) {
	q := c.Question
	previous := m.questions[c.ID]
	if previous == nil && q == nil || previous != nil && q != nil && previous.ID == q.ID {
		return
	}
	// A release after a remote decision must not activate the next
	// question or the composer underneath the dismissed panel.
	if len(m.chats) > 0 && m.chat().ID == c.ID {
		m.selection = textSelection{}
	}
	if q == nil || len(q.Questions) == 0 {
		delete(m.questions, c.ID)
		return
	}
	if m.questions == nil {
		m.questions = make(map[int]*questionForm)
	}
	d := &questionForm{QuestionSet: q, fields: make([]questionField, len(q.Questions))}
	for i, q := range q.Questions {
		f := &d.fields[i]
		f.input.insert(approvalText(q.Prefill))
		f.selected = slices.Clone(q.Selected)
		if len(f.selected) > 0 {
			f.choice = f.selected[0]
		} else if !q.Multiple && len(q.Options) > 0 {
			f.selected = []int{0}
		}
	}
	// Don't intercept a partially typed follow-up. Once opened, the
	// question owns the input until it is answered, skipped or withdrawn.
	d.deferred = c.Draft != "" || c.Attachments != nil
	m.questions[c.ID] = d
}

func (m model) activeQuestion() *questionForm {
	if len(m.chats) == 0 || m.focus != focusComposer && m.focus != focusChat || m.dialogOpen() {
		return nil
	}
	c := m.chats[m.selected]
	if d := m.questions[c.ID]; d != nil && !d.deferred && c.Approval == nil {
		return d
	}
	return nil
}

func (m *model) openQuestion() {
	if d := m.questions[m.chat().ID]; d != nil {
		d.deferred = false
		m.focus = focusComposer
		m.completion, m.waitingSlash = nil, nil
	}
}

func (d *questionForm) current() (session.Question, *questionField) {
	return d.Questions[d.page], &d.fields[d.page]
}

func (d *questionForm) choose(i int, toggle bool) {
	q, f := d.current()
	if i < 0 || i > len(q.Options) || i == len(q.Options) && !q.AllowOther {
		return
	}
	d.notice, d.scroll = "", -1
	f.choice = i
	if i == len(q.Options) {
		if !q.Multiple {
			f.selected = nil
		}
		return
	}
	at, present := slices.BinarySearch(f.selected, i)
	if toggle && present && (q.Multiple || q.Optional) {
		f.selected = slices.Delete(f.selected, at, at+1)
	} else if !q.Multiple {
		f.selected = []int{i}
	} else if toggle && !present {
		f.selected = slices.Insert(f.selected, at, i)
	}
}

func (d *questionForm) paste(text string) {
	if d.sent {
		return
	}
	q, f := d.current()
	if len(q.Options) > 0 {
		if !q.AllowOther {
			return
		}
		d.choose(len(q.Options), false)
	}
	d.notice, d.scroll = "", -1
	f.input.insert(approvalText(strings.ReplaceAll(text, "\r\n", "\n")))
}

func (d *questionForm) answer(i int) session.Answer {
	q, f := d.Questions[i], &d.fields[i]
	a := session.Answer{Selected: f.selected}
	if q.Multiple || f.choice == len(q.Options) {
		a.Text = f.input.Draft
	}
	return a
}

func (d *questionForm) back() {
	if d.page == 0 {
		return
	}
	d.page--
	d.scroll, d.notice = 0, ""
}

func (m *model) submitQuestion(d *questionForm, skip bool) {
	if d.sent {
		return
	}
	c := m.chat()
	cmd := session.Command{Kind: session.Respond, ID: c.ID, RunID: c.RunID, QuestionID: d.ID}
	if !skip {
		if err := d.Questions[d.page].Validate(d.answer(d.page)); err != nil {
			d.notice = err.Error()
			return
		}
		if d.page+1 < len(d.fields) {
			d.page++
			d.scroll, d.notice = 0, ""
			return
		}
		for i := range d.fields {
			cmd.Answers = append(cmd.Answers, d.answer(i))
		}
	}
	d.sent = true
	d.notice = "Sending…"
	if skip {
		d.notice = "Skipping…"
	}
	m.queue(cmd)
}

func (m *model) questionKey(d *questionForm, key tea.KeyPressMsg) bool {
	switch key.String() {
	case "ctrl+c":
		return true
	case "tab":
		m.focus = focusSidebar
		return false
	}
	if d.sent {
		return false
	}
	q, f := d.current()
	d.notice = ""
	switch key.String() {
	case "esc", "ctrl+n":
		m.submitQuestion(d, true)
	case "shift+tab":
		d.back()
	case "enter":
		m.submitQuestion(d, false)
	case "pgup", "pgdown":
		l := m.questionLayout(d)
		delta := max(1, l.height-1)
		if key.String() == "pgup" {
			delta = -delta
		}
		l.scroll(d, delta)
	case "up", "down":
		d.scroll = -1
		if f.choice == len(q.Options) {
			rows := f.input.wrapDraft(m.questionInputWidth())
			if key.Code == tea.KeyDown || f.input.cursorRow(rows) > 0 {
				f.input.moveLine(rows, key.Code == tea.KeyUp)
				break
			}
		}
		if key.Code == tea.KeyDown {
			d.choose(f.choice+1, false)
		} else {
			d.choose(f.choice-1, false)
		}
	default:
		if f.choice == len(q.Options) {
			d.scroll = -1
			f.input.editKey(key)
		} else {
			switch k := key.String(); k {
			case "space":
				d.choose(f.choice, true)
			case "j":
				d.choose(f.choice+1, false)
			case "k":
				d.choose(f.choice-1, false)
			case "1", "2", "3", "4", "5", "6", "7", "8", "9":
				d.choose(int(k[0]-'1'), true)
			default:
				if key.Text != "" && q.AllowOther {
					d.paste(key.Text)
				}
			}
		}
	}
	return false
}
