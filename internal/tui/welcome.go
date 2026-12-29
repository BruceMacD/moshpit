package tui

import (
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

type welcomeFrameMsg struct{}

func welcomeTick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return welcomeFrameMsg{} })
}

const (
	projectField = iota
	comboField
	fastField
	worktreeField
	startField

	agentField
	modelField
	thinkingField
	applyField
)

const recentLimit = uiconfig.RecentLimit

func (m model) recentChoices() []combo {
	return m.form.recent[:min(len(m.form.recent), m.layout().NewChat.RecentModels)]
}

// A resize or preview can reduce the visible count mid-form. Keep the
// current choice in view without changing the model the user will start.
func (m *model) fitRecents() {
	f := &m.form
	pair := f.combo
	if f.previous != nil {
		pair = *f.previous
	}
	if i := f.pairIndex(pair); i >= len(m.recentChoices()) {
		selected := f.recent[i]
		copy(f.recent[1:i+1], f.recent[:i])
		f.recent[0] = selected
	}
}

func (m *model) openForm() {
	m.form = sessionForm{open: true, recent: make([]combo, 0, recentLimit), fast: m.fastDefaults}
	m.notice = ""
	// Snapshot once so updates from other terminals don't move the selection.
	f := &m.form
	for _, c := range m.recentHarnesses() {
		if c == nil {
			break
		}
		name := m.recentModel(c.Agent, c.Model)
		m.addModel(c.Agent, name)
		if c.Agent == session.Claude {
			m.requestModels(c.Agent)
		}
		f.recent = append(f.recent, combo{
			agent:    c.Agent,
			model:    slices.Index(m.models[c.Agent], name),
			thinking: max(0, slices.Index(session.ThinkingLevels[c.Agent], c.Thinking)),
		})
	}
	if len(f.recent) > 0 {
		m.selectRecent(0)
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
		name := m.recentModel(c.Agent, c.Model)
		dup := slices.IndexFunc(recent[:], func(other *chat) bool {
			return other != nil && other.Agent == c.Agent && m.recentModel(other.Agent, other.Model) == name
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

// Keep the recent choices stationary when switching between harnesses.
func (f *sessionForm) reserveFastRow() bool {
	return slices.ContainsFunc(f.recent, func(c combo) bool { return session.SupportsFastMode(c.agent) })
}

func (m *model) fastAvailable() bool {
	return m.modelSupportsFast(m.form.agent, m.selectedModel())
}

func (m *model) fastSelected() bool {
	return m.form.fast[m.form.agent] && m.fastAvailable()
}

func (m *model) selectRecent(i int) {
	f := &m.form
	f.combo = f.recent[i]
	m.requestFastModels()
}

func (m *model) requestFastModels() {
	if m.form.open && m.updateDialog == nil && session.SupportsFastMode(m.form.agent) {
		m.requestModels(m.form.agent)
	}
}

func (m *model) customize() {
	f := &m.form
	if f.previous != nil {
		return
	}
	previous := f.combo
	f.more = false
	f.previous, f.field = &previous, agentField
	m.fitModels()
	m.requestModels(f.agent)
}

func (m *model) moveForm(direction int, wrap bool) {
	f := &m.form
	f.more = false
	first, last := projectField, startField
	if f.previous != nil {
		if !m.installed[f.agent] {
			return // Only the harness row is interactive.
		}
		first, last = agentField, applyField
	}
	if wrap {
		f.field = first + wrapIndex(f.field-first+direction, last-first+1)
	} else {
		f.field = min(last, max(first, f.field+direction))
	}
	if f.field == fastField && !m.fastAvailable() {
		f.field += direction
	}
}

// Models from chat history may be visible before the harness responds.
type catalogState int

const (
	catalogIdle catalogState = iota
	catalogLoading
	catalogReady
)

func (m *model) requestModels(agent int) {
	if !m.installed[agent] || m.catalog[agent] != catalogIdle {
		return
	}
	var path string
	if m.form.open {
		path = m.projects[m.form.project].Path
	} else {
		path = m.chat().ProjectPath
	}
	m.catalog[agent] = catalogLoading
	m.queue(session.Command{Kind: session.Discover, Agent: agent, Path: path})
}

func (m model) selectedModel() string {
	models := m.models[m.form.agent]
	if len(models) == 0 {
		return ""
	}
	return models[m.form.model]
}

func (m *model) selectAgent(i int) {
	if i != m.form.agent {
		m.form.combo = combo{agent: i}
		m.fitModels()
		m.requestModels(i)
	}
}

// Both the strip and the picker use this order for navigation and clicks.
func (m *model) harnesses() []int {
	agents := make([]int, 0, session.AgentCount)
	for _, installed := range []bool{true, false} {
		for i, available := range m.installed {
			if available == installed {
				agents = append(agents, i)
			}
		}
	}
	return agents
}

// The last stop is an action, not a value. Focusing it must not change
// the selected pair or model.
func (f *sessionForm) nextChoice(current, count, direction int) int {
	if f.more {
		current = count
	}
	next := wrapIndex(current+direction, count+1)
	f.more = next == count
	return next
}

func (m *model) changeForm(direction int) {
	f := &m.form
	switch f.field {
	case comboField:
		index := f.nextChoice(f.pairIndex(f.combo), len(m.recentChoices()), direction)
		if !f.more {
			m.selectRecent(index)
		}
	case agentField:
		agents := m.harnesses()
		index := slices.Index(agents, f.agent)
		m.selectAgent(agents[wrapIndex(index+direction, len(agents))])
	case projectField:
		f.project = wrapIndex(f.project+direction, len(m.projects))
	case modelField:
		count := len(m.models[f.agent])
		if count == 0 {
			m.requestModels(f.agent)
			return
		}
		if m.narrow() {
			f.model = wrapIndex(f.model+direction, count)
			return
		}
		current := slices.IndexFunc(f.modelItems, func(item stripItem) bool { return item.index == f.model })
		if current < 0 {
			current = len(f.modelItems)
		}
		if next := f.nextChoice(current, len(f.modelItems), direction); !f.more {
			f.model = f.modelItems[next].index
		}
	case thinkingField:
		f.thinking = wrapIndex(f.thinking+direction, len(session.ThinkingLevels[f.agent]))
	case fastField:
		if m.fastAvailable() {
			f.fast[f.agent] = !f.fast[f.agent]
		}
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
		f.previous, f.field, f.more = nil, comboField, false
		m.fitRecents()
		return
	}
	f.creating = true
	// A recent model can be selected before the CLI reports its capabilities.
	// Don't silently start at standard speed while checking a saved Fast choice.
	if f.fast[f.agent] && m.catalog[f.agent] == catalogLoading {
		f.waitingForFast = true
		return
	}
	var speed session.Speed
	if session.SupportsFastMode(f.agent) {
		speed = session.Standard
		if m.fastSelected() {
			speed = session.Fast
		}
	}
	m.queue(session.Command{
		Kind: session.Create, Agent: f.agent, Model: name, Thinking: f.thinkingLevel(), Speed: speed,
		Path: m.projects[f.project].Path, Worktree: f.worktree, RememberSpeed: m.fastAvailable(),
	})
}

func (m *model) handleWelcomeKey(key string) bool {
	m.notice = ""
	switch key {
	case "ctrl+c":
		return true
	case "esc", "q":
		if m.form.previous != nil {
			m.form.combo = *m.form.previous
			m.form.previous, m.form.field, m.form.more = nil, comboField, false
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
	case "/":
		if m.form.previous != nil {
			m.openModelSearch("")
		}
	case "n":
		if m.form.previous == nil {
			m.form.field, m.form.more = projectField, false
		}
	case "j", "down":
		m.moveForm(1, true)
	case "k", "up":
		m.moveForm(-1, true)
	case "left":
		m.changeForm(-1)
	case "right":
		m.changeForm(1)
	case "enter", "space":
		switch m.form.field {
		case agentField, modelField, thinkingField:
			if m.form.field == modelField && m.form.more {
				m.openModelSearch("")
			} else if key == "enter" {
				m.moveForm(1, false)
			} else {
				m.openPicker()
			}
		case projectField:
			m.openPicker()
		case comboField:
			if m.form.more || len(m.form.recent) == 0 || key == "space" {
				m.customize()
			} else {
				m.moveForm(1, false)
			}
		case fastField, worktreeField:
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
	title, project, combo, fast, worktree, footer int
	harness, model, thinking                      int
	recent                                        [recentLimit]rect
}

func (m model) welcomeLayout() welcomeLayout {
	art := 0
	if m.showMosh() {
		art = 8
	}
	left := m.conversationX()
	room := m.conversationRight() - left
	inset := 2
	if room < 40 {
		inset = 1
	}
	width := max(0, min(welcomeWidth, room-2*inset))
	r := rect{x: left + (room-width)/2, width: width}
	var l welcomeLayout
	top := 0
	if m.narrow() {
		l = m.mobileWelcomeLayout(r, art)
		top = m.mobileHeaderHeight()
	} else {
		l = m.desktopWelcomeLayout(r, art)
		if m.framed() {
			top = 1
		}
	}
	// Borrow a row above the animation without moving the form controls.
	if art > 0 && l.y > top {
		l.y--
		l.height++
	}
	return l
}

func (m model) desktopWelcomeLayout(r rect, art int) welcomeLayout {
	available := m.statusY() + 1
	if m.showSidebar() {
		available-- // The footer spans both panes.
	}
	minimum := 7 + art
	// Put any odd row inside the form, not in one of its margins.
	padding := max(panePadding, (available-12-art)/2)
	r.y, r.height = padding, available-2*padding
	if r.height < minimum {
		r.y, r.height = 0, min(available, minimum)
	}
	h := r.height - art
	l := welcomeLayout{rect: r, title: r.y + art, footer: r.y + r.height - 1}
	fastRows := 0
	if m.form.reserveFastRow() && h >= 8 {
		fastRows = 1
		h--
	}
	l.worktree = l.footer - 1
	if h >= 9 {
		l.worktree--
	}
	l.fast = l.worktree - fastRows
	l.combo = l.fast - 2 // Harness name, then model.
	if h >= 10 {
		l.combo--
	}
	l.project = l.combo - 2 // Leave a row for the Harness heading.
	if h >= 8 {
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

func (m model) showMosh() bool {
	if !m.layout().NewChat.Animation || m.layout().ReducedMotion {
		return false
	}
	// On phones leave room for the touch controls before adding the animation.
	minHeight := 22
	if m.narrow() {
		if m.form.picking && !m.form.choosingProject() {
			return false
		}
		minHeight = m.mobileHeaderHeight() + 25
	}
	return m.width >= 24 && m.statusY()+1 >= minHeight
}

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
		m.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
		return
	}
	l := m.welcomeLayout()
	for _, action := range m.welcomeActions(l) {
		if !action.contains(x, y) {
			continue
		}
		m.notice = ""
		switch action.key {
		case "confirm":
			m.confirmForm()
		case "enter":
			m.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "esc":
			m.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
		}
		return
	}
	if y < l.y || y >= l.y+l.height {
		return
	}
	m.notice = ""
	f := &m.form
	if !m.narrow() && y == l.title && len(m.chats) > 0 && f.previous == nil && !f.choosingProject() && x >= l.x+l.width-10 && x < l.x+l.width {
		m.handleWelcomeKey("esc")
		return
	}
	switch {
	case f.dir != nil:
		m.clickPath(x, y)
		return
	case f.choosingProject():
		m.clickPicker(x, y)
		return
	case m.narrow():
		m.clickMobileWelcome(l, x, y)
		return
	case f.previous != nil:
		if !m.installed[f.agent] && y != l.harness {
			return
		}
		switch y {
		case l.harness:
			f.field = agentField
		case l.model:
			f.field = modelField
			left, right := l.modelBounds()
			if x < left || (x > right && x < l.x+l.width) {
				m.openModelSearch("")
				return
			}
		case l.thinking:
			f.field = thinkingField
		default:
			if l.stackModelLabel() && y == l.model-1 && x < l.x+stripInset {
				m.openModelSearch("")
			}
			return
		}
		f.more = false
		if f.field != modelField && x < l.x+stripInset {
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
	case y >= l.project && y < l.combo-1:
		f.field, f.more = projectField, false
	case y == l.combo-1:
		f.field, f.more = comboField, false
		return
	case y == l.combo || y == l.combo+1:
		f.field, f.more = comboField, false
		if x >= l.x+l.width-moreWidth && x < l.x+l.width {
			m.customize()
			return
		}
		for _, item := range m.choiceStrip(l, comboField) {
			if x >= item.x && x < item.x+item.width {
				m.selectRecent(item.index)
				return
			}
		}
		return
	case y == l.fast && session.SupportsFastMode(f.agent) && l.fastTarget(x, y):
		if !m.fastAvailable() {
			return
		}
		f.field, f.more = fastField, false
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
	if m.narrow() && m.form.picking && m.form.field != projectField {
		return // The picker gets the whole screen on phones.
	}
	l := m.welcomeLayout()
	put := func(y int, text, role string) {
		c.put(y, l.x, fit(text, l.width, true), role, l.width, 0)
	}
	if m.showMosh() {
		m.welcomeMosh(c, l.rect)
	}
	f := m.form
	title := m.layout().NewChat.Title
	if f.choosingProject() {
		title = "Choose project"
		if f.dir != nil {
			title = "Add project"
		}
		title = fittingHint(min(l.width, m.width-4), "Moshpit / "+title, title)
	} else if f.previous != nil {
		title = "Moshpit / Harness"
	}
	if m.mobileHeaderHeight() > 0 {
		m.mobileSessionHeader(c, title)
	} else if f.previous != nil || f.choosingProject() {
		put(l.title, title, "title")
	} else {
		width := l.width
		if len(m.chats) > 0 {
			width -= len(" Esc Back")
		}
		heading := "◇  Moshpit  /  " + title
		if ansi.StringWidth(heading) <= width {
			put(l.title, heading, "title")
			c.put(l.title, l.x, "◇", "accent", 1, 0)
		} else {
			put(l.title, fit("Moshpit / "+title, width, true), "title")
		}
		if len(m.chats) > 0 {
			c.put(l.title, l.x+l.width-8, "Esc Back", "muted", 8, 0)
		}
	}

	if f.dir != nil {
		m.pathView(c)
	} else if f.choosingProject() {
		m.projectView(c)
	} else if m.narrow() {
		m.mobileSessionFields(c, l)
	} else if f.previous != nil && !m.installed[f.agent] {
		m.welcomeStrip(c, l, l.harness, agentField, "Harness")
		m.unavailableHarness(c, l)
	} else if f.previous != nil {
		m.welcomeStrip(c, l, l.harness, agentField, "Harness")
		m.welcomeStrip(c, l, l.model, modelField, "Model")
		m.welcomeStrip(c, l, l.thinking, thinkingField, "Thinking")
		left, right := l.modelBounds()
		if len(m.models[f.agent]) == 0 {
			name := m.modelStatus(f.agent)
			w := min(ansi.StringWidth(name), max(0, right-left))
			c.put(l.model, right-w, name, "muted", w, 0)
		}
		role := "accent"
		if f.more && m.welcomeFocus(modelField) {
			role = "selected"
		}
		c.put(l.model, l.x+l.width-len(seeAll), seeAll, role, len(seeAll), 0)
	} else {
		project := m.projects[f.project]
		m.welcomeOption(c, l, l.project, projectField, "Project", project.Name)
		if l.combo-l.project >= 3 {
			c.put(l.project+1, l.x+2, fit(project.Path, l.width-2, true), "muted", l.width-2, 0)
		}
		m.welcomeRecents(c, l)
	}
	if f.previous == nil && !f.choosingProject() {
		m.sessionOptions(c, l)
		if !m.installed[f.agent] {
			put(l.footer, "Add an agent to PATH.", "notice")
			return
		}
	}
	if f.creating {
		label := "Creating chat…"
		if f.waitingForFast {
			label = "Checking Fast mode…"
		} else if f.worktree {
			label = "Creating worktree…"
		}
		put(l.footer, label, "accent")
		return
	}
	for _, a := range m.welcomeActions(l) {
		if a.button {
			c.mobileButton(a.x, l.footer, a.width, a.label, a.height == 3)
			if a.key == "confirm" && (m.welcomeFocus(startField) || m.welcomeFocus(applyField)) {
				c.put(l.footer, a.x+(a.width-len(a.label))/2, a.label, "focus", len(a.label), 0)
			}
			continue
		}
		role := "muted"
		if a.key == "confirm" || a.key == "enter" {
			role = "accent"
			if m.welcomeFocus(startField) || m.welcomeFocus(applyField) {
				role = "focus"
			}
		}
		c.put(l.footer, a.x, a.label, role, a.width, 0)
	}
}

func checkbox(on bool) string {
	if on {
		return "[x]"
	}
	return "[ ]"
}

func (l welcomeLayout) checkboxSplit() int {
	// Give Worktree room even in a 24-column terminal.
	return max(0, min(l.width/2, l.width-len("[ ] Worktree")))
}

func (l welcomeLayout) fastTarget(x, y int) bool {
	if l.fast == l.worktree {
		return y >= l.worktree-1 && x < l.x+l.checkboxSplit()
	}
	return y >= l.fast-1 && y <= (l.fast+l.worktree)/2
}

func (m *model) fastHint(room int) string {
	agent := m.form.agent
	if m.catalog[agent] == catalogLoading {
		return "Loading…"
	}
	ids := m.fastModels[agent]
	hint := fittingHint(room, "Unavailable", "N/A")
	if len(ids) == 0 {
		return hint
	}
	first := m.modelLabel(agent, ids[0])
	if len(ids) == 2 {
		second := m.modelLabel(agent, ids[1])
		if ansi.StringWidth(first) > ansi.StringWidth(second) {
			first, second = second, first
		}
		return fittingHint(room, "Use "+first+" or "+second, "Use "+first, hint)
	}
	return fittingHint(room, "Use "+first, hint)
}

func (m *model) sessionOptions(c *canvas, l welcomeLayout) {
	f := &m.form
	showFast := m.installed[f.agent] && session.SupportsFastMode(f.agent)
	if showFast && l.fast == l.worktree {
		split := l.checkboxSplit()
		put := func(x, width, field int, text string) {
			role := "text"
			if field == fastField && !m.fastAvailable() {
				role = "disabled"
			} else if m.welcomeFocus(field) {
				role = "focus"
			}
			c.put(l.worktree, x, text, role, width, 0)
		}
		put(l.x, split, fastField, checkbox(m.fastSelected())+fittingHint(split-3, " Fast mode", " Fast"))
		put(l.x+split, l.width-split, worktreeField, checkbox(f.worktree)+" Worktree")
		return
	}

	m.welcomeOption(c, l, l.worktree, worktreeField, "Worktree", checkbox(f.worktree)+" Create")
	if !showFast {
		return
	}
	const label = "Fast mode"
	room := l.width - len(label) - 3
	if !m.fastAvailable() {
		hint := m.fastHint(room)
		w := ansi.StringWidth(hint)
		c.put(l.fast, l.x+2, label, "disabled", len(label), 0)
		c.put(l.fast, l.x+l.width-w, hint, "muted", w, 0)
		return
	}
	box := checkbox(f.fast[f.agent])
	m.welcomeOption(c, l, l.fast, fastField, label, fittingHint(room, "Higher usage   "+box+" Enable", box+" Enable", box))
}

const disabledApply = "[ Apply ]"
const mobileCancel = "[ Cancel ]"

// Leave room for Cancel on the left and Apply on the right.
func (m *model) unavailableFooter(width int) (back, message string, inline bool) {
	message = session.Agents[m.form.agent].Name + " is not installed"
	room := width - len(message) - len(disabledApply) - 4
	if m.narrow() {
		return mobileCancel, message, room >= len(mobileCancel)
	}
	if room >= len("Esc") {
		return fittingHint(room, "Esc Cancel", "Esc"), message, true
	}
	return fittingHint(width-len(disabledApply)-1, "Esc Cancel", "Esc"), message, false
}

func (m *model) unavailableHarness(c *canvas, l welcomeLayout) {
	_, message, inline := m.unavailableFooter(l.width)
	right := l.x + l.width
	c.put(l.footer, right-len(disabledApply), disabledApply, "disabled", len(disabledApply), 0)
	if inline {
		c.put(l.footer, right-len(disabledApply)-2-len(message), message, "muted", len(message), 0)
	} else if len(message) <= l.width {
		c.put(l.footer-1, right-len(message), message, "muted", len(message), 0)
	} else {
		c.put(l.footer-2, l.x, session.Agents[m.form.agent].Name, "muted", l.width, 0)
		c.put(l.footer-1, l.x, "is not installed", "muted", l.width, 0)
	}
	if inline || l.thinking < l.footer-2 {
		m.welcomeOption(c, l, l.model, modelField, "Model", "—")
		m.welcomeOption(c, l, l.thinking, thinkingField, "Thinking", "—")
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

func (m *model) harnessRole(agent int, selected bool) string {
	if !m.installed[agent] {
		if selected {
			return "disabledSelected"
		}
		return "disabled"
	}
	if selected {
		return "selected"
	}
	return "text"
}

// A graphic logo replaces the mark and one space. Keep the gap before the
// name and the padding on both sides of the selection separate from it.
func (m model) harnessChoice(agent int) string {
	a := session.Agents[agent]
	a.Name += m.updateBadge(agent)
	if m.trueColor && m.images != nil && m.images.logos != nil {
		return a.Mark + "  " + a.Name
	}
	return a.Mark + " " + a.Name
}

const (
	stripInset = len("  Thinking ")
	moreLabel  = " More "
	moreWidth  = len(moreLabel)
	seeAll     = "[see all]"
)

// Move the label up on small terminals to leave room for the model name.
func (l welcomeLayout) stackModelLabel() bool {
	return l.width-stripInset-len(seeAll)-1 < 12
}

func (l welcomeLayout) modelBounds() (left, right int) {
	left = l.x + stripInset
	if l.stackModelLabel() {
		left = l.x
	}
	return left, l.x + l.width - len(seeAll) - 1
}

func (m *model) modelStatus(agent int) string {
	if m.catalog[agent] == catalogLoading {
		return "Loading…"
	}
	return "No models"
}

func (m *model) recentDetail(pair combo, room int) string {
	models := m.models[pair.agent]
	if len(models) == 0 {
		return m.modelStatus(pair.agent)
	}
	name := m.modelLabel(pair.agent, models[pair.model])
	if level := pair.thinkingLevel(); level != "" {
		if text := name + " · " + thinkingLabel(level); ansi.StringWidth(text) <= room {
			return text
		}
	}
	return name
}

func (m *model) welcomeRecents(c *canvas, l welcomeLayout) {
	if m.welcomeFocus(comboField) {
		c.put(l.combo-1, l.x, "❯ Harness", "title", 9, 0)
	} else {
		c.put(l.combo-1, l.x+2, "Harness", "muted", 7, 0)
	}
	for _, item := range m.choiceStrip(l, comboField) {
		if item.role == "accent" {
			c.put(l.combo, item.x, item.label, item.role, 1, 0)
			continue
		}
		pair := m.form.recent[item.index]
		tile, nameRole, modelRole := c, "text", "muted"
		if item.role == "selected" {
			tile, nameRole, modelRole = c.on(selectionBG), "title", "accent"
		}
		// The final cell separates adjacent tiles, including the + button.
		width := item.width - 1
		room := width - 2
		if room < 1 {
			continue
		}
		name := m.fitHarness(m.harnessChoice(pair.agent), pair.agent, room)
		detail := m.recentDetail(pair, room)
		tile.put(l.combo, item.x, " "+name, nameRole, width, 0)
		tile.agentIcon(l.combo, item.x+1)
		tile.put(l.combo+1, item.x, " "+fitEnd(detail, room), modelRole, width, 0)
	}

	button, role := c.on(inputBG), "accent"
	if (m.form.more || len(m.form.recent) == 0) && m.welcomeFocus(comboField) {
		button, role = c, "selected"
	}
	x := l.x + l.width - moreWidth
	button.put(l.combo, x, "  +", role, moreWidth, 0)
	button.put(l.combo+1, x, moreLabel, role, moreWidth, 0)
}

type stripItem struct {
	index, x, width int
	label, role     string
}

// Reserve room for a model chosen in the full picker, then fill the row
// in catalog order. Inline navigation never changes the set of names.
func (m *model) fitModels() {
	f := &m.form
	f.modelItems = f.modelItems[:0]
	if m.narrow() {
		f.more = false
		return
	}
	models := m.models[f.agent]
	if len(models) == 0 {
		return
	}
	left, right := m.welcomeLayout().modelBounds()
	const gap = 2
	room := right - left
	selected := m.modelLabel(f.agent, models[f.model])
	width := ansi.StringWidth(selected)
	if width <= room {
		room -= width + gap
	}
	insert := 0
	for i, name := range models {
		if room <= 0 {
			break
		}
		if i == f.model {
			continue
		}
		name = m.modelLabel(f.agent, name)
		w := ansi.StringWidth(name)
		if w <= room {
			f.modelItems = append(f.modelItems, stripItem{index: i, label: name, width: w})
			room -= w + gap
			if i < f.model {
				insert++
			}
		}
	}
	if width <= right-left {
		f.modelItems = slices.Insert(f.modelItems, insert, stripItem{index: f.model, label: selected, width: width})
	}
	for i := len(f.modelItems) - 1; i >= 0; i-- {
		item := &f.modelItems[i]
		item.x = right - item.width
		right = item.x - gap
	}
}

// Only the other rows scroll. Their arrows target the first hidden choice.
func (m *model) choiceStrip(l welcomeLayout, field int) []stripItem {
	if field == modelField {
		return m.form.modelItems
	}
	left, right := l.x+stripInset, l.x+l.width
	var selected, count int
	var agents []int
	if field == comboField {
		left = l.x + 2
		right -= moreWidth
		selected, count = m.form.pairIndex(m.form.combo), len(m.recentChoices())
	} else if field == agentField {
		agents = m.harnesses()
		selected, count = slices.Index(agents, m.form.agent), len(agents)
	} else {
		selected, count = m.form.thinking, len(session.ThinkingLevels[m.form.agent])
	}
	if count == 0 || right <= left {
		return nil
	}
	itemAt := func(index int) stripItem {
		var label string
		role := "muted"
		if field == comboField {
			// Equal columns until a name would no longer fit, then scroll.
			width := min(right-left, max(13, (right-left)/count))
			return stripItem{index: index, width: width, role: "muted"}
		} else if field == agentField {
			label = m.harnessChoice(agents[index])
			role = m.harnessRole(agents[index], index == selected)
		} else {
			label = thinkingLabel(session.ThinkingLevels[m.form.agent][index])
		}
		return stripItem{index: index, label: label, width: ansi.StringWidth(label) + 2, role: role}
	}
	// Grow toward the start first so the row stays still until the
	// selection crosses its edge. Each hidden side needs one arrow cell.
	items := make([]stripItem, 0, min(count, 6))
	current := itemAt(selected)
	if field != agentField && (field != m.form.field || !m.form.more) {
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
		if field != comboField {
			if item.width <= available {
				item.label = " " + item.label
			} else if field == agentField && item.width-2 > available {
				// Drop the icon before clipping the name on very narrow screens.
				agent := agents[item.index]
				item.label = m.fitHarness(session.Agents[agent].Name, agent, available)
			} else if excess := item.width - 2 - available; excess > 0 {
				item.label = ansi.TruncateLeft(item.label, excess+1, "…")
			}
		}
		item.width = min(item.width, available)
		x += item.width
	}
	return items
}

func (m *model) welcomeStrip(c *canvas, l welcomeLayout, y, field int, label string) {
	items := m.choiceStrip(l, field)
	labelY := y
	if field == modelField && l.stackModelLabel() {
		labelY--
	}
	if m.welcomeFocus(field) {
		c.put(labelY, l.x, "❯ "+label, "title", stripInset-1, 0)
	} else {
		c.put(labelY, l.x+2, label, "muted", stripInset-3, 0)
	}
	for _, item := range items {
		if field == modelField {
			item.role = "muted"
			if item.index == m.form.model && !m.form.more {
				item.role = "selected"
			}
		}
		c.put(y, item.x, item.label, item.role, item.width, 0)
		if field == agentField && item.width >= 2 {
			x := item.x
			if item.label[0] == ' ' { // Narrow rows can drop the outer padding.
				x++
			}
			c.agentIcon(y, x)
		}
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
		marker := "❯"
		if m.narrow() {
			marker = ""
		}
		c.put(y, l.x, marker, "focus", l.width, 0)
		labelRole, valueRole = "focus", "focus"
	}
	c.put(y, l.x+2, label, labelRole, len(label), 0)
	right := l.x + l.width
	available := max(0, l.width-3-len(label))
	cycle := field == projectField && len(m.projects) > 1 && !m.narrow()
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
	rect
	label, key string
	button     bool
}

// Keep the entire button, including its outline, tappable. A secondary
// action shares the row with the primary one.
func (l welcomeLayout) buttons(back, primary, key string, tall bool) []welcomeAction {
	r := rect{l.x, l.footer, l.width, 1}
	if tall {
		r.y, r.height = l.footer-1, 3
	}
	if back == "" {
		return []welcomeAction{{r, primary, key, true}}
	}
	left := r
	left.width = (r.width - 1) / 2
	r.x, r.width = left.x+left.width+1, r.width-left.width-1
	return []welcomeAction{{left, back, "esc", true}, {r, primary, key, true}}
}

func (m model) welcomeActions(l welcomeLayout) []welcomeAction {
	f := m.form
	width := l.width
	text := func(x int, label, key string) welcomeAction {
		return welcomeAction{rect{l.x + x, l.footer, len(label), 1}, label, key, false}
	}
	if f.choosingProject() {
		back, action := "Cancel", "Select"
		if f.dir != nil {
			back, action = "Back", "Add"
			if f.dir.selected >= 0 {
				action = "Open"
			}
		} else if f.choice == -1 {
			action = "Add"
		}
		if m.narrow() && width >= 21 {
			// Directory listings and the page count use the row above.
			return l.buttons(back, action, "enter", false)
		}
		back = "Esc " + back
		label := fittingHint(width-len(back)-1, "[ Enter "+action+" ]", "Enter "+action, action)
		return []welcomeAction{text(0, back, "esc"), text(width-len(label), label, "enter")}
	}
	if !m.installed[f.agent] {
		if f.previous == nil {
			return nil
		}
		back, _, _ := m.unavailableFooter(width)
		return []welcomeAction{text(0, back, "esc")}
	}
	back, primary := "", "Start"
	if f.previous != nil {
		back, primary = "Cancel", "Apply"
	}
	if len(m.models[f.agent]) == 0 {
		if m.catalog[f.agent] == catalogLoading {
			if back == "" {
				return nil
			}
			if m.narrow() {
				return []welcomeAction{text(0, mobileCancel, "esc")}
			}
			return []welcomeAction{text(0, "Esc Cancel", "esc")}
		}
		primary = "Retry"
	}
	if m.narrow() && width >= 21 {
		tall := l.footer-l.worktree >= 2 && l.footer+1 < m.statusY()
		return l.buttons(back, primary, "confirm", tall)
	}
	var actions []welcomeAction
	if back != "" {
		actions = append(actions, text(0, "Esc "+back, "esc"))
	}
	if width >= 44 && (f.field == startField || f.field == applyField) {
		primary = "Enter " + primary
	}
	if width >= 21 {
		primary = "[ " + primary + " ]"
	}
	return append(actions, text(width-len(primary), primary, "confirm"))
}
