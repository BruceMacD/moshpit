package tui

import (
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"pit/internal/session"
)

type welcomeFrameMsg struct{}

func welcomeTick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return welcomeFrameMsg{} })
}

const (
	projectField = iota
	comboField
	worktreeField
	startField

	agentField
	modelField
	thinkingField
	applyField
)

const recentLimit = 3

func (m *model) openForm() {
	m.form = sessionForm{open: true, recent: make([]combo, 0, recentLimit)}
	m.notice = ""
	// Snapshot once so updates from other terminals don't move the selection.
	f := &m.form
	for _, c := range m.recentHarnesses() {
		if c == nil {
			break
		}
		m.addModel(c.Agent, c.Model)
		f.recent = append(f.recent, combo{
			agent:    c.Agent,
			model:    slices.Index(m.models[c.Agent], c.Model),
			thinking: max(0, slices.Index(session.ThinkingLevels[c.Agent], c.Thinking)),
		})
	}
	if len(f.recent) > 0 {
		f.combo = f.recent[0]
		return
	}
	for i, installed := range m.installed {
		if installed {
			f.agent = i
			f.recent = append(f.recent, f.combo)
			m.requestModels(i)
			break
		}
	}
}

// Chats can arrive out of order (for example, after worktree creation).
// Keep only the newest chat ID per harness/model, independent of pin order.
func (m *model) recentHarnesses() (recent [recentLimit]*chat) {
	for i := range m.chats {
		c := &m.chats[i]
		if !m.installed[c.Agent] || !namedModel(c.Model) {
			continue
		}
		pos := 0
		for pos < len(recent) && recent[pos] != nil && recent[pos].ID > c.ID {
			pos++
		}
		if pos == len(recent) {
			continue
		}
		dup := slices.IndexFunc(recent[:], func(other *chat) bool {
			return other != nil && other.Agent == c.Agent && other.Model == c.Model
		})
		if dup < 0 {
			dup = len(recent) - 1
		}
		if dup >= pos {
			copy(recent[pos+1:dup+1], recent[pos:dup])
			recent[pos] = c
		}
	}
	return recent
}

func (f *sessionForm) pairIndex(pair combo) int {
	return slices.IndexFunc(f.recent, func(c combo) bool {
		return c.agent == pair.agent && c.model == pair.model
	})
}

func (m *model) customize() {
	f := &m.form
	if f.previous != nil || !m.installed[f.agent] {
		return
	}
	previous := f.combo
	f.more = false
	f.previous, f.field = &previous, agentField
	m.requestModels(f.agent)
}

func (f *sessionForm) move(direction int, wrap bool) {
	f.more = false
	first, last := projectField, startField
	if f.previous != nil {
		first, last = agentField, applyField
	}
	if wrap {
		f.field = first + wrapIndex(f.field-first+direction, last-first+1)
	} else {
		f.field = min(last, max(first, f.field+direction))
	}
}

func (m *model) requestModels(agent int) {
	if agent != session.Claude && m.installed[agent] && !m.catalogRequested[agent] {
		m.catalogRequested[agent] = true
		m.queue(session.Command{Kind: session.Discover, Agent: agent, Path: m.projects[m.form.project].Path})
	}
}

func (m model) selectedModel() string {
	models := m.models[m.form.agent]
	if len(models) == 0 {
		return ""
	}
	return models[m.form.model]
}

func (m *model) selectAgent(i int) {
	if m.installed[i] && i != m.form.agent {
		m.form.combo = combo{agent: i}
		m.requestModels(i)
	}
}

func (m *model) harnesses() []int {
	agents := make([]int, 0, session.AgentCount)
	for i, installed := range m.installed {
		if installed {
			agents = append(agents, i)
		}
	}
	return agents
}

func (m *model) changeForm(direction int) {
	f := &m.form
	switch f.field {
	case comboField:
		index := f.pairIndex(f.combo)
		if f.more {
			index = len(f.recent)
		}
		index = wrapIndex(index+direction, len(f.recent)+1)
		f.more = index == len(f.recent)
		if !f.more {
			f.combo = f.recent[index]
		}
	case agentField:
		agents := m.harnesses()
		if len(agents) > 1 {
			index := slices.Index(agents, f.agent)
			m.selectAgent(agents[wrapIndex(index+direction, len(agents))])
		}
	case projectField:
		f.project = wrapIndex(f.project+direction, len(m.projects))
	case modelField:
		if count := len(m.models[f.agent]); count > 0 {
			f.model = wrapIndex(f.model+direction, count)
		} else {
			m.requestModels(f.agent)
		}
	case thinkingField:
		f.thinking = wrapIndex(f.thinking+direction, len(session.ThinkingLevels[f.agent]))
	case worktreeField:
		f.worktree = !f.worktree
	}
}

func (m *model) confirmForm() {
	f := &m.form
	if !m.installed[f.agent] {
		return
	}
	name := m.selectedModel()
	if name == "" {
		m.requestModels(f.agent)
		return
	}
	if f.previous != nil {
		if i := f.pairIndex(f.combo); i >= 0 {
			f.recent[i] = f.combo
		} else {
			f.recent = slices.Insert(f.recent[:min(len(f.recent), recentLimit-1)], 0, f.combo)
		}
		f.previous, f.field = nil, comboField
		return
	}
	f.creating = true
	m.queue(session.Command{
		Kind: session.Create, Agent: f.agent, Model: name, Thinking: f.thinkingLevel(),
		Path: m.projects[f.project].Path, Worktree: f.worktree,
	})
}

func (m *model) handleWelcomeKey(key string) bool {
	if m.form.picking {
		return m.handlePickerKey(key)
	}
	m.notice = ""
	switch key {
	case "ctrl+c":
		return true
	case "esc", "q":
		if m.form.previous != nil {
			m.form.combo = *m.form.previous
			m.form.previous, m.form.field = nil, comboField
		} else if len(m.chats) > 0 {
			m.form.open = false
		} else if key == "q" {
			return true
		} else {
			m.showQuit = true
		}
	case "?":
		m.showHelp = true
		m.helpScroll = 0
	case "+", "c":
		m.customize()
	case "n":
		if m.form.previous == nil {
			m.form.field, m.form.more = projectField, false
		}
	case "tab", "j", "down":
		m.form.move(1, true)
	case "shift+tab", "k", "up":
		m.form.move(-1, true)
	case "left":
		m.changeForm(-1)
	case "right":
		m.changeForm(1)
	case "enter", "space":
		switch m.form.field {
		case agentField, modelField, thinkingField:
			if key == "enter" {
				m.form.move(1, false)
			} else {
				m.openPicker()
			}
		case projectField:
			m.openPicker()
		case comboField:
			if m.form.more || key == "space" {
				m.customize()
			} else {
				m.form.move(1, false)
			}
		case worktreeField:
			m.changeForm(1)
		case startField, applyField:
			m.confirmForm()
		}
	}
	return false
}

const welcomeWidth = 56

// Use the same rows for drawing and hit testing. Reserve the controls first;
// extra height goes to the project path, spacing and the mosh pit.
type welcomeLayout struct {
	rect
	title, project, combo, worktree, footer int
	harness, model, thinking                int
}

func (m model) welcomeLayout() welcomeLayout {
	art := 0
	if m.showMosh() {
		art = 8
	}
	left := m.conversationX()
	room := m.width - left
	inset := 2
	if room < 40 {
		inset = 1
	}
	width := max(0, min(welcomeWidth, room-2*inset))
	r := rect{x: left + (room-width)/2, width: width}
	header := m.mobileHeaderHeight()
	available := m.height - header
	if m.showSidebar() {
		available-- // The footer spans both panes.
	}
	minimum := 5 + art
	if header > 0 {
		minimum-- // The title is already in the mobile header.
	}
	// Put any odd row inside the form, not in one of its margins.
	padding := max(panePadding, (available-12-art)/2)
	r.y, r.height = header+padding, available-2*padding
	if r.height < minimum {
		r.y, r.height = header, min(available, minimum)
	}
	h := r.height - art
	l := welcomeLayout{rect: r, title: r.y + art, footer: r.y + r.height - 1}
	if header > 0 {
		l.title = min(2, header-1)
		h++ // The title already has its own row in the header.
	}
	l.worktree = l.footer - 1
	if h >= 7 {
		l.worktree--
	}
	l.combo = l.worktree - 1
	if h >= 10 {
		l.combo--
	}
	l.project = l.combo - 1
	if h >= 6 {
		l.project-- // Project path.
	}
	if h >= 11 {
		l.project--
	}
	// Keep the actions stationary and space the three custom rows evenly.
	step := (l.worktree - l.project) / 2
	l.harness, l.model, l.thinking = l.project, l.project+step, l.project+2*step
	return l
}

func (m model) showMosh() bool { return m.height >= 22 && m.width >= 24 }

const (
	crowd = iota
	pit
	lime
	ember
	moshColors
)

// Braille gives each terminal cell two by four drawing positions.
var moshBits = [2][4]rune{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

type moshCell struct {
	dots rune
	ink  int
}

type moshField [8][welcomeWidth]moshCell

func (f *moshField) dot(x, y, ink int) {
	cell := &f[y/4][x/2]
	cell.dots |= moshBits[x%2][y%4]
	// Keep the brighter color when two people share a cell.
	cell.ink = max(cell.ink, ink)
}

func (m model) welcomeMosh(c *canvas, r rect) {
	var field moshField
	t := float64(m.welcomeFrame%320) * (2 * math.Pi / 320)
	cx := r.width - 1
	count := 2 * r.width
	for i := range count {
		// The outer crowd sways in place. Inside it, a faster circle pit
		// opens and closes as small groups surge toward the middle.
		angle := float64(i) * 2.399963229728653 // golden angle
		phase := float64(i*37%101) * (2 * math.Pi / 101)
		bounce := math.Sin(6*t + phase)
		radius := .81 + .1*math.Cos(phase) + .06*bounce
		ink := crowd
		if i%3 == 0 {
			angle += t + .12*math.Sin(3*t+phase)
			radius = .56 + .09*bounce + .06*math.Sin(3*angle-2*t)
			ink = pit
			if i%12 == 0 {
				radius -= .42 * math.Pow(.5+.5*math.Cos(3*t+phase), 4)
				ink = lime
				if i%24 == 0 {
					ink = ember
				}
			}
		} else {
			angle += .04 * math.Sin(4*t+phase)
		}
		sin, cos := math.Sincos(angle)
		x := cx + int(math.Round(float64(cx)*radius*cos))
		y := 14 + int(math.Round(14*radius*sin))
		field.dot(x, y, ink)
		if ink >= lime {
			field.dot(x, y+1, ink)
		}
	}
	for y := range field {
		for x, cell := range field[y][:r.width] {
			if cell.dots != 0 {
				c.put(r.y+y, r.x+x, string(0x2800+cell.dots), "mosh", 1, cell.ink)
			}
		}
	}
}

func (m *model) clickWelcome(x, y int) {
	if y < m.mobileHeaderHeight() {
		m.handleWelcomeKey("esc")
		return
	}
	l := m.welcomeLayout()
	if y < l.y || y >= l.y+l.height {
		return
	}
	m.notice = ""
	f := &m.form
	if !m.narrow() && y == l.title && len(m.chats) > 0 && f.previous == nil && x >= l.x+l.width-10 && x < l.x+l.width {
		m.handleWelcomeKey("esc")
		return
	}
	if y == l.footer && m.installed[f.agent] {
		for _, action := range m.welcomeActions(l.width) {
			if x >= l.x+action.x && x < l.x+action.x+runewidth.StringWidth(action.label) {
				if action.key == "confirm" {
					m.confirmForm()
				} else {
					m.handleWelcomeKey(action.key)
				}
				return
			}
		}
		return
	}
	switch {
	case f.previous != nil:
		switch y {
		case l.harness:
			f.field = agentField
		case l.model:
			f.field = modelField
		case l.thinking:
			f.field = thinkingField
		default:
			return
		}
		if x < l.x+stripInset || m.choiceCount() == 0 {
			m.openPicker()
			return
		}
		for _, item := range m.choiceStrip(l, f.field) {
			if x >= item.x && x < item.x+item.width {
				m.choose(item.index)
				break
			}
		}
		return
	case y >= l.project && y < l.combo:
		f.field, f.more = projectField, false
	case y == l.combo:
		f.field, f.more = comboField, false
		if x >= l.x+l.width-len(moreButton) && x < l.x+l.width {
			m.customize()
			return
		}
		for _, item := range m.choiceStrip(l, comboField) {
			if x >= item.x && x < item.x+item.width {
				f.combo = f.recent[item.index]
				return
			}
		}
		return
	case y == l.worktree:
		f.field, f.more = worktreeField, false
	default:
		return
	}
	// Only the chevrons cycle inline. A click elsewhere acts like Space.
	if y == l.project && len(m.projects) > 1 {
		controls := runewidth.StringWidth(chevrons(l.width))
		if col := x - l.x; col >= l.width-controls && col < l.width {
			if col < l.width-controls/2 {
				m.changeForm(-1)
			} else {
				m.changeForm(1)
			}
			return
		}
	}
	m.handleWelcomeKey("space")
}

func (m model) welcomeView(c *canvas) {
	l := m.welcomeLayout()
	put := func(y int, text, role string) {
		c.put(y, l.x, fit(text, l.width, true), role, l.width, 0)
	}
	if m.showMosh() {
		m.welcomeMosh(c, l.rect)
	}
	f := m.form
	title := "New session"
	if f.previous != nil {
		title = "Pit / Harness"
	}
	if m.mobileHeaderHeight() > 0 {
		m.mobileHeader(c, title)
	} else if f.previous != nil {
		put(l.title, title, "title")
	} else {
		put(l.title, "◇  Pit  /  "+title, "title")
		c.put(l.title, l.x, "◇", "accent", 1, 0)
		if len(m.chats) > 0 {
			c.put(l.title, l.x+l.width-8, "Esc Back", "muted", 8, 0)
		}
	}

	if f.previous != nil {
		m.welcomeStrip(c, l, l.harness, agentField, "Harness")
		m.welcomeStrip(c, l, l.model, modelField, "Model")
		m.welcomeStrip(c, l, l.thinking, thinkingField, "Thinking")
		if len(m.models[f.agent]) == 0 {
			name := m.modelStatus(f.agent)
			w := min(runewidth.StringWidth(name), max(0, l.width-stripInset))
			c.put(l.model, l.x+l.width-w, name, "muted", w, 0)
		}
	} else {
		project := m.projects[f.project]
		m.welcomeOption(c, l, l.project, projectField, "Project", project.Name)
		if l.combo-l.project >= 2 {
			c.put(l.project+1, l.x+2, fit(project.Path, l.width-2, true), "muted", l.width-2, 0)
		}
		m.welcomeStrip(c, l, l.combo, comboField, "Harness")
		if m.installed[f.agent] {
			role := "accent"
			if f.more && m.welcomeFocus(comboField) {
				role = "selected"
			}
			c.put(l.combo, l.x+l.width-len(moreButton), moreButton, role, len(moreButton), 0)
		}
		check := "[ ] Create"
		if f.worktree {
			check = "[x] Create"
		}
		m.welcomeOption(c, l, l.worktree, worktreeField, "Worktree", check)
	}
	if !m.installed[f.agent] {
		put(l.footer, "Add an agent to PATH.", "notice")
		return
	}
	if f.creating {
		label := "Creating session…"
		if f.worktree {
			label = "Creating worktree…"
		}
		put(l.footer, label, "accent")
		return
	}
	for _, a := range m.welcomeActions(l.width) {
		role := "muted"
		if a.key == "confirm" {
			role = "accent"
			if m.welcomeFocus(startField) || m.welcomeFocus(applyField) {
				role = "focus"
			}
		}
		c.put(l.footer, l.x+a.x, a.label, role, runewidth.StringWidth(a.label), 0)
	}
}

func (m model) welcomeFocus(field int) bool {
	return m.form.field == field && !m.form.picking && !m.form.creating &&
		!m.showHelp && !m.showQuit
}

func harnessLabel(agent, width int) string {
	a := session.Agents[agent]
	if width < 24 {
		return a.Name
	}
	if agent == session.Claude && width >= 30 {
		return a.Mark + " Claude Code"
	}
	return a.Mark + " " + a.Name
}

const (
	stripInset = len("  Thinking ")
	moreButton = "[+]"
)

func (m *model) modelStatus(agent int) string {
	if m.catalogRequested[agent] {
		return "Loading…"
	}
	return "No models"
}

func (m *model) recentLabel(pair combo, room int) string {
	if len(m.models[pair.agent]) == 0 {
		return m.modelStatus(pair.agent)
	}
	name := m.models[pair.agent][pair.model]
	label := session.Agents[pair.agent].Mark + " " + name
	if len(m.form.recent) == 1 {
		if full := modelLabel(pair.agent, name); ansi.StringWidth(full) <= room {
			label = full
		}
	}
	if level := pair.thinkingLevel(); level != "" {
		if detail := label + " · " + thinkingLabel(level); ansi.StringWidth(detail) <= room {
			label = detail
		}
	}
	if ansi.StringWidth(label) > room && ansi.StringWidth(name) <= room {
		return name
	}
	return label
}

type stripItem struct {
	index, x, width int
	label, role     string
}

// Measure only the visible neighborhood, even for a large model catalog.
// Arrow hit targets select the first hidden choice on their side.
func (m *model) choiceStrip(l welcomeLayout, field int) []stripItem {
	left, right := l.x+stripInset, l.x+l.width
	selected, count := m.form.model, len(m.models[m.form.agent])
	var agents []int
	if field == comboField {
		left = l.x + len("  Harness ")
		right -= len(moreButton)
		selected, count = m.form.pairIndex(m.form.combo), len(m.form.recent)
	} else if field == agentField {
		agents = m.harnesses()
		selected, count = slices.Index(agents, m.form.agent), len(agents)
	} else if field == thinkingField {
		selected, count = m.form.thinking, len(session.ThinkingLevels[m.form.agent])
	}
	if count == 0 || right <= left {
		return nil
	}
	itemAt := func(index int) stripItem {
		var label string
		if field == comboField {
			label = m.recentLabel(m.form.recent[index], right-left)
		} else if field == agentField {
			a := session.Agents[agents[index]]
			label = a.Mark + " " + a.Name
		} else if field == thinkingField {
			label = thinkingLabel(session.ThinkingLevels[m.form.agent][index])
		} else {
			label = m.models[m.form.agent][index]
		}
		return stripItem{index: index, label: label, width: ansi.StringWidth(label) + 2, role: "muted"}
	}
	// Grow toward the start first so the row stays still until the
	// selection crosses its edge. Each hidden side needs one arrow cell.
	items := make([]stripItem, 0, min(count, 6))
	current := itemAt(selected)
	if field != comboField || !m.form.more {
		current.role = "selected"
	}
	items = append(items, current)
	used := current.width
	first, end := selected, selected+1
	fits := func(start, end, width int) bool {
		if start > 0 {
			width++
		}
		if end < count {
			width++
		}
		return width <= right-left
	}
	for first > 0 {
		item := itemAt(first - 1)
		if !fits(first-1, end, used+item.width) {
			break
		}
		first--
		used += item.width
		items = append(items, item)
	}
	if first > 0 {
		items = append(items, stripItem{index: first - 1, x: left, width: 1, label: "‹", role: "accent"})
	}
	slices.Reverse(items)
	for end < count {
		item := itemAt(end)
		if !fits(first, end+1, used+item.width) {
			break
		}
		end++
		used += item.width
		items = append(items, item)
	}
	if first > 0 {
		left++
	}
	if end < count {
		right--
		items = append(items, stripItem{index: end, x: right, width: 1, label: "›", role: "accent"})
	}
	x := right - used
	if first > 0 || end < count {
		x = left + (right-left-used)/2
	}
	x = max(left, x)
	for i := range items {
		item := &items[i]
		if item.index < first || item.index >= end {
			continue
		}
		item.x = x
		available := max(0, right-x)
		if item.width <= available {
			item.label = " " + item.label
		} else if excess := item.width - 2 - available; excess > 0 {
			// Keep the distinguishing end of long provider/model IDs.
			item.label = ansi.TruncateLeft(item.label, excess+1, "…")
		}
		item.width = min(item.width, available)
		x += item.width
	}
	return items
}

func (m *model) welcomeStrip(c *canvas, l welcomeLayout, y, field int, label string) {
	if m.welcomeFocus(field) {
		c.put(y, l.x, "❯ "+label, "title", stripInset-1, 0)
	} else {
		c.put(y, l.x+2, label, "muted", stripInset-3, 0)
	}
	for _, item := range m.choiceStrip(l, field) {
		c.put(y, item.x, item.label, item.role, item.width, 0)
	}
}

func chevrons(width int) string {
	if width < 26 {
		return " ‹ ›"
	}
	return "  ‹  ›"
}

func (m model) welcomeOption(c *canvas, l welcomeLayout, y, field int, label, value string) {
	labelRole, valueRole := "muted", "text"
	if m.welcomeFocus(field) {
		c.band(y, m.conversationX(), l.x, "❯", "focus")
		labelRole, valueRole = "focus", "focus"
	}
	c.put(y, l.x+2, label, labelRole, 8, 0)
	right := l.x + l.width
	available := max(0, l.width-3-len(label))
	cycle := field == projectField && len(m.projects) > 1
	if cycle {
		available = max(0, available-runewidth.StringWidth(chevrons(l.width)))
	}
	value = fit(value, available, true)
	if cycle {
		value += chevrons(l.width)
	}
	w := runewidth.StringWidth(value)
	c.put(y, right-w, value, valueRole, w, 0)
}

type welcomeAction struct {
	x          int
	label, key string
}

func (m model) welcomeActions(width int) []welcomeAction {
	f := m.form
	primary := "Start"
	var actions []welcomeAction
	if f.previous != nil {
		actions = append(actions, welcomeAction{0, "Esc Cancel", "esc"})
		primary = "Apply"
	}
	if len(m.models[f.agent]) == 0 {
		if m.catalogRequested[f.agent] {
			return actions
		}
		primary = "Retry"
	}
	if width >= 44 && (f.field == startField || f.field == applyField) {
		primary = "Enter " + primary
	}
	if width >= 21 {
		primary = "[ " + primary + " ]"
	}
	return append(actions, welcomeAction{width - len(primary), primary, "confirm"})
}
