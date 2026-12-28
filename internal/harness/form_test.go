package harness

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestACPQuestions(t *testing.T) {
	dir := fixtureCLI(t, "opencode", acpInit+`
echo '{"id":2,"result":{"sessionId":"active"}}'
read -r prompt
cat <<'EVENTS'
{"id":4,"method":"elicitation/create","params":{"sessionId":"other","mode":"form","message":"Wrong session","requestedSchema":{"type":"object","properties":{"name":{"type":"string"}}}}}
{"id":5,"method":"elicitation/create","params":{"sessionId":"active","mode":"url","url":"https://example.com"}}
{"id":6,"method":"elicitation/create","params":{"sessionId":"active","mode":"form","message":"Project settings","requestedSchema":{"type":"object","properties":{"branch":{"type":"string","title":"Branch","enum":["old","new"],"enumNames":["Existing","Create"]},"deploy":{"type":"boolean"},"label":{"type":"string","default":"dev"},"port":{"type":"integer","minimum":1,"maximum":65535},"targets":{"type":"array","items":{"type":"string","anyOf":[{"const":"a","title":"Android"},{"const":"i","title":"iOS"}]}}},"required":["branch","port"]}}}
EVENTS
read -r wrong; read -r url; read -r form
printf '%s\n' "$init" "$wrong" "$url" "$form" > answers
echo '{"id":3,"result":{"stopReason":"end_turn"}}'
`)
	runQuestions(t, session.OpenCode, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if len(qs) != 5 || qs[0].Options[1].Label != "Create" || qs[0].Optional || !qs[1].Optional || qs[2].Prefill != "dev" || qs[3].Number != "integer" || !qs[4].Multiple {
			t.Errorf("bad form %+v", qs)
			return nil
		}
		for _, text := range []string{"3.5", "65536", "NaN", "not a port"} {
			if qs[3].Validate(session.Answer{Text: text}) == nil {
				t.Errorf("accepted port %s", text)
			}
		}
		return []session.Answer{{Selected: []int{1}}, {Selected: []int{1}}, {}, {Text: "8080"}, {Selected: []int{0, 1}}}
	}, `"elicitation":{"form":{}}`, `"action":"accept"`, `"content":{"branch":"new","deploy":false,"port":8080,"targets":["a","i"]}`)
	if got := readFixture(t, dir, "answers"); strings.Count(got, `"action":"cancel"`) != 2 {
		t.Fatal(got)
	}
}

func TestOMPQuestions(t *testing.T) {
	dir := fixtureCLI(t, "omp", `
test "$2" = rpc-ui
echo '{"type":"ready"}'
read -r enable
echo '{"type":"response","id":"set_ask_dialog","success":true,"data":{"enabled":true}}'
read -r state
echo '{"type":"response","id":"get_state","success":true,"data":{"sessionFile":"test.jsonl"}}'
read -r prompt
echo '{"type":"response","id":"prompt","success":true}'
cat <<'EVENTS'
{"type":"extension_ui_request","id":"a","method":"select","approval":true,"title":"Edit","options":["Approve","Deny"]}
{"type":"extension_ui_request","id":"b","method":"ask","questions":[{"id":"items","question":"Choose","options":[{"label":"One"},{"label":"Two"}],"multi":true}]}
{"type":"extension_ui_request","id":"c","method":"form","html":"<form><fieldset><legend>Where?</legend><label><input type='radio' name='db' value='pg' required>Postgres</label><label><input type='radio' name='db' value='sqlite' checked>SQLite</label></fieldset><label for='p'>Project &amp; repo</label><textarea name='memo' id='p'>initial</textarea></form>"}
EVENTS
read -r approval; read -r ask; read -r form
printf '%s\n' "$enable" "$approval" "$ask" "$form" > answers
echo '{"type":"prompt_result","id":"prompt","status":"completed"}'
echo '{"type":"session_settled"}'
`)
	runQuestions(t, session.OMP, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if len(qs) == 1 && qs[0].Multiple && qs[0].AllowOther {
			return []session.Answer{{Selected: []int{0}, Text: "Three"}}
		}
		if len(qs) != 2 || qs[0].Text != "Where?" || qs[0].Optional || !reflect.DeepEqual(qs[0].Selected, []int{1}) || qs[1].Text != "Project & repo" || qs[1].Prefill != "initial" {
			t.Errorf("bad form %+v", qs)
			return nil
		}
		return []session.Answer{{Selected: []int{1}}, {Text: "memo"}}
	}, `"enabled":true`, `"value":"Approve"`, `"answers":[{"customInput":"Three","id":"items","selectedOptions":["One"]}]`, `"data":{"db":"sqlite","memo":"memo"}`)
}

func TestOpenCodeCustomAnswer(t *testing.T) {
	e := elicitation{Mode: "form", Message: "Choose a package manager", RequestedSchema: json.RawMessage(`{
		"type":"object","properties":{
			"pm":{"type":"string","oneOf":[{"const":"bun","title":"Bun"}]},
			"pm_custom":{"type":"string"}
		}
	}`)}
	fields := e.fields(true)
	if len(fields) != 1 || !fields[0].AllowOther || fields[0].Options[0].Label != "Bun" {
		t.Fatal(fields)
	}
	got := formValues(fields, []session.Answer{{Text: "pnpm"}})
	if !reflect.DeepEqual(got, object{"pm_custom": "pnpm"}) {
		t.Fatal(got)
	}
}

func TestHermesClarifyIsNeverApprovedAutomatically(t *testing.T) {
	dir := fixtureCLI(t, "hermes", acpInit+`
echo '{"id":2,"result":{"sessionId":"active"}}'
read -r prompt
cat <<'EVENTS'
{"id":4,"method":"session/request_permission","params":{"sessionId":"active","toolCall":{"toolCallId":"clarify-4","title":"Which city?"},"options":[{"optionId":"choice-0","kind":"allow_once","name":"London"},{"optionId":"choice-1","kind":"allow_once","name":"Tokyo"},{"optionId":"skip","kind":"reject_once","name":"Skip"}]}}
EVENTS
read -r reply
printf '%s' "$reply" > answers
echo '{"id":3,"result":{"stopReason":"end_turn"}}'
`)
	runQuestions(t, session.Hermes, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if len(qs) != 1 || qs[0].Options[0].Label != "London" {
			t.Errorf("bad choices %+v", qs)
			return nil
		}
		return []session.Answer{{Selected: []int{0}}}
	}, `"optionId":"choice-0"`)
}

func TestFormFields(t *testing.T) {
	fields := ompForm(`<form><label><input type="checkbox" name="os" value="mac">Mac</label><label><input type="checkbox" name="os" value="linux">Linux</label>
<select name="region"><option disabled>Ignore</option><option value="na">America</option><option selected value="eu">Europe</option></select>
<input type="number" name="size" min="1" value="8"></form>`)
	if len(fields) != 3 || !fields[0].Multiple || !fields[0].AllowOther || fields[1].Options[1].Label != "Europe" || fields[2].Number != "number" {
		t.Fatalf("bad fields %+v", fields)
	}
	got := formValues(fields, []session.Answer{{Selected: []int{0, 1}}, {Selected: []int{1}}, {Text: "12"}})
	if !reflect.DeepEqual(got, object{"os": []string{"mac", "linux"}, "region": "eu", "size": float64(12)}) {
		t.Fatal(got)
	}
	if len(ompForm(`<form><input name="password" type="password" value="secret"></form>`)) != 0 {
		t.Fatal("should decline secret fields")
	}
	e := elicitation{Mode: "form", RequestedSchema: json.RawMessage(`{"type":"object","properties":{"auth":{"type":"string","format":"password"}}}`)}
	if len(e.fields(false)) != 0 {
		t.Fatal("should decline password schema")
	}
}
