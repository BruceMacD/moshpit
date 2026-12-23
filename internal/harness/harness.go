package harness

import (
	"moshpit/internal/session"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

type Event struct {
	Kind, Text, SessionID string
	ToolID, Step          string // Live activity only, not part of the transcript.
}

type Request struct {
	AutoReview                          bool
	MCP                                 *MCP
	Approve                             func(string) bool
	Agent                               int
	Prompt, Model, Directory, SessionID string
	Thinking                            string
	// A supporting harness calls Suggest once after a successful turn.
	// The caller can finish the turn before reading the optional prediction.
	Suggest func(read func() string)
}

type Runner interface {
	Run(context.Context, Request, func(Event)) error
	// Title returns an empty string if the first prompt cannot be summarized.
	Title(ctx context.Context, agent int, provider, prompt string) string
}

type Local struct{}

func Models(ctx context.Context, agent int, dir string) ([]string, error) {
	catalog, err := DiscoverModels(ctx, agent, dir)
	return catalog.IDs, err
}

// IDs are the values passed to --model. Optional names are for presentation
// and for resolving older shortcuts when composing a new chat.
type ModelCatalog struct {
	IDs     []string
	Labels  map[string]string
	Aliases map[string]string
}

func DiscoverModels(ctx context.Context, agent int, dir string) (ModelCatalog, error) {
	switch agent {
	case session.Claude:
		return claudeModels(ctx, dir), nil
	case session.Codex:
		ids, err := codexModels(ctx, dir)
		return ModelCatalog{IDs: ids}, err
	case session.Pi:
		ids, err := piModels(ctx, dir)
		return ModelCatalog{IDs: ids}, err
	default:
		return ModelCatalog{}, errors.New("model discovery not supported for this harness")
	}
}

// The first catalog entry is preselected. Never add a model the harness
// didn't offer, and preserve the relative order of the other choices.
func preferModel(models []string, name string) {
	if i := slices.Index(models, name); i > 0 {
		copy(models[1:i+1], models[:i])
		models[0] = name
	}
}

func (Local) Run(ctx context.Context, req Request, emit func(Event)) error {
	if req.Model == session.DefaultModel {
		req.Model = ""
	}
	switch req.Agent {
	case session.Claude:
		return runClaude(ctx, req, emit)
	case session.Codex:
		return runCodex(ctx, req, emit)
	case session.Pi:
		return runPi(ctx, req, emit)
	default:
		return errors.New("unsupported harness")
	}
}

type object = map[string]any

type wire struct {
	approve func(string) bool
	suggest func(func() string)
	stdin   io.Closer
	*json.Encoder
	*json.Decoder
}

// A CLI owns its tools too. Kill the whole process group on cancellation,
// including when the child is blocked waiting for input or a tool to exit.
func runCLI(ctx context.Context, dir, name string, args []string, talk func(wire) error, env ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &limitedLog{&stderr}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", name, err)
	}
	err = talk(wire{stdin: in, Encoder: json.NewEncoder(in), Decoder: json.NewDecoder(out)})
	// RPC processes listen for more turns until stdin closes. Give them time
	// to flush their native session before reaping an unresponsive process.
	in.Close()
	timer := time.AfterFunc(time.Second, func() { _ = cmd.Cancel() })
	waitErr := cmd.Wait()
	timer.Stop()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, io.EOF) || errors.Is(err, syscall.EPIPE) {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return errors.New(detail)
		}
		if waitErr != nil {
			return waitErr
		}
		return errors.New("stream closed before the turn finished")
	}
	return err
}

type limitedLog struct{ log *strings.Builder }

func (l *limitedLog) Write(data []byte) (int, error) {
	const limit = 4096
	l.log.Write(data[:min(len(data), limit-l.log.Len())])
	return len(data), nil
}

func toolCall(id, name string, input json.RawMessage) Event {
	var args struct {
		Description, Command, Path, Pattern, URL, Query string
		FilePath                                        string `json:"file_path"`
		Intent                                          string `json:"i"`
	}
	_ = json.Unmarshal(input, &args)
	e := Event{Kind: "tool", ToolID: id, Text: name, Step: args.Intent}
	if e.Step == "" {
		e.Step = args.Description
	}
	for _, value := range []string{args.Description, args.FilePath, args.Path, args.Command, args.Pattern, args.URL, args.Query} {
		if value != "" {
			e.Text += " " + value
			break
		}
	}
	return e
}

func toolResult(id, text string, failed bool) Event {
	text = strings.TrimSpace(strings.ReplaceAll(ansi.Strip(text), "\t", "    "))
	if len(text) > 8192 {
		text = strings.ToValidUTF8(text[:8192], "") + "\n…"
	}
	if failed {
		text = "Failed: " + text
	}
	return Event{Kind: "result", ToolID: id, Text: text}
}

// Some versions send only completed blocks, others stream deltas first.
// Only append a final block's missing suffix.
type partials map[string]*strings.Builder

func (p partials) delta(key, kind, text string, emit func(Event)) {
	if text != "" {
		if p[key] == nil {
			p[key] = &strings.Builder{}
		}
		p[key].WriteString(text)
		emit(Event{Kind: kind, Text: text})
	}
}

func (p partials) complete(key, kind, text string, emit func(Event)) {
	var prefix string
	if p[key] != nil {
		prefix = p[key].String()
	}
	if suffix, ok := strings.CutPrefix(text, prefix); ok && suffix != "" {
		emit(Event{Kind: kind, Text: suffix})
	}
	delete(p, key)
}

// Keep the prompt readable without dropping command arguments, paths or edits.
func approvalDetail(name string, raw json.RawMessage) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return name + "\n" + string(raw)
	}
	rows := []string{name}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		value := fields[key]
		if string(value) == "null" || key == "threadId" || key == "turnId" || key == "itemId" {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) != nil || strings.ContainsAny(text, "\r\x1b") {
			text = string(value)
		}
		rows = append(rows, strings.ReplaceAll(key, "_", " ")+"  "+strings.ReplaceAll(text, "\t", "    "))
	}
	return strings.Join(rows, "\n")
}
