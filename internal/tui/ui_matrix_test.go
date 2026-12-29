package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

func TestCustomUILayoutBounds(t *testing.T) {
	for j, data := range []string{uiconfig.Example, rightLayout,
		`{
			"borders": false,
			"sidebar": {"width": 200, "position": "right", "rowHeight": 6, "row": [["title", "pin", "status"], ["project", "age", "harness"], ["model", "elapsed"]]},
			"composer": {"padding": 8, "compact": true},
			"transcript": {"margin": 20, "maxWidth": 24, "spacing": 0, "userPadding": 0},
			"chat": {"header": [["icon", "project", "model", "title", "age"], ["draft"], ["harness"]]},
			"newChat": {"title": "📦　长长的标题📦　长长的标题📦　长长的标题"}
		}`,
		`{
			"sidebar": {"position": "right", "width": 23, "logo": false, "sections": false, "row": [["title", "icon", "status", "pin", "age", "project", "harness", "model", "elapsed", "draft"]]},
			"composer": {"padding": 0, "compact": true},
			"transcript": {"margin": 0, "tools": "expanded", "reasoning": false},
			"chat": {"header": []}
		}`,
	} {
		m := withUI(t, testModel(), data)
		m.chat().Title = "Fix 安全 🔧 regression on resize and mouse drag"
		m.chat().ProjectPath = "/work/终端测试"
		m.chat().insert(strings.Repeat("this is a ☘️ 中文 test text ", 3))
		m.chat().Scroll = session.Latest
		for _, w := range []int{20, 38, 69, 70, 112, 220} {
			for _, h := range []int{7, 10, 12, 13, 17, 30} {
				cur := resized(m, w, h)
				for state := range 5 {
					q := cur
					q.focus = focusComposer
					switch state {
					case 1:
						q.focus = focusSidebar
					case 2:
						q.openForm()
					case 3:
						q.preview = &uiFiles{}
					case 4:
						q.openForm()
						q.preview = &uiFiles{}
					}
					view := q.View()
					name := fmt.Sprintf("layout %d %dx%d state %d", j, w, h, state)
					rows := strings.Split(ansi.Strip(view.Content), "\n")
					if len(rows) != h {
						t.Fatalf("%s height %d", name, len(rows))
					}
					for y, r := range rows {
						if width := ansi.StringWidth(r); width != w {
							t.Fatalf("%s y %d width %d %q", name, y, width, r)
						}
					}
					if c := view.Cursor; c != nil && (c.X < 0 || c.X >= w || c.Y < 0 || c.Y >= h) {
						t.Fatalf("%s cursor %+v", name, c)
					}
					if q.showSidebar() {
						for _, row := range q.sidebarRows() {
							if row.height > 0 && (row.y < q.sidebarListY() || row.y+row.height > q.newChatAction().y) {
								t.Fatalf("%s overlaps actions %+v", name, row)
							}
						}
					}
				}
			}
		}
	}
}
