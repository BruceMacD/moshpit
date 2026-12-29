package uiconfig

import (
	"reflect"
	"strings"
	"testing"
)

func TestMobileUIOverrides(t *testing.T) {
	var base Palette
	base.Accent.R = 8
	cfg, err := Parse([]byte(`{
		"sidebar":{"width":39,"row":[["icon","title"],["project"]],"titleStyle":{"bold":true}},
		"colors":{"agents":{"pi":"#111111"}},
		"rules":[{"when":{"project":"blog"},"reasoning":false}],
		"mobile":{
			"sidebar":{"row":[["title"]],"titleStyle":{"bold":false,"italic":true}},
			"colors":{"selection":"#993322"},
			"rules":[{"when":{"unread":true},"tools":"expanded"}]
		}
	}`), base)
	if err != nil {
		t.Fatal(err)
	}
	d, n := cfg.Desktop, cfg.Mobile
	if d.Sidebar.RowHeight != 1 || n.Sidebar.RowHeight != 3 || n.Sidebar.Width != 39 || len(d.Sidebar.Row) != 2 || !reflect.DeepEqual(n.Sidebar.Row, [][]string{{"title"}}) {
		t.Fatal("layout arrays or device defaults merged incorrectly")
	}
	if !*d.Sidebar.TitleStyle.Bold || *n.Sidebar.TitleStyle.Bold || d.Sidebar.TitleStyle.Italic != nil || !*n.Sidebar.TitleStyle.Italic {
		t.Fatal("mobile style leaked onto desktop")
	}
	if d.Colors.Agents.Pi != n.Colors.Agents.Pi || n.Colors.Agents.Pi.R != 17 || d.Colors.Selection != base.Selection || n.Colors.Selection.R != 153 || n.Colors.Accent != base.Accent {
		t.Fatal("palette inheritance did not preserve existing values")
	}
	if len(n.Rules) != 1 || n.Rules[0].When.Project != "" || n.Rules[0].Reasoning != nil || !*n.Rules[0].When.Unread {
		t.Fatal("mobile rules inherited fields from a different rule")
	}
}

func TestInvalidUI(t *testing.T) {
	for _, data := range []string{
		"null", strings.Repeat(" ", MaxBytes) + "{}", `{"borders":1}`, `{"layout":{}}`, `{"mobile":{"mobile":{}}}`,
		`{"colors":{"accent":"magenta"}}`, `{"sidebar":{"position":"bottom"}}`,
		`{"sidebar":{"rowHeight":0}}`, `{"sidebar":{"width":-5}}`,
		`{"sidebar":{"row":[]}}`, `{"sidebar":{"row":[["status","status"]]}}`,
		`{"chat":{"header":[[],["title"]]}}`, `{"chat":{"header":[["not-a-field"]]}}`,
		`{"chat":{"header":[["title"],["pin"],["age"],["project"]]}}`,
		`{"statusBar":{"fields":["spacer"]}}`, `{"statusBar":{"contextThreshold":101}}`,
		`{"mobile":{"composer":{"placeholder":"abc\u001b[2J"}}}`,
		`{"composer":{"padding":-1}}`, `{"newChat":{"title":"Bad\nline"}}`,
		`{"newChat":{"recentModels":0}}`, `{"transcript":{"tools":"quiet"}}`,
		`{"transcript":{"spacing":999}}`, `{"rules":[{"when":{"harness":"bogus"}}]}`,
		`{"rules":[{"when":{"status":"bogus"}}]}`, `{"reducedMotion":true} true`,
	} {
		if _, err := Parse([]byte(data), Palette{}); err == nil {
			t.Errorf("accepted invalid configuration %.96s", data)
		}
	}
}
