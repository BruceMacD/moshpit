package harness

import (
	"moshpit/internal/session"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

type Event struct {
	Approval              *session.Approval
	Kind, Text, SessionID string
	ToolID, Step          string // Live activity only, not part of the transcript.
}

type Input struct {
	Text   string
	Images []session.Image
}

type Request struct {
	Steer                               <-chan Input
	Images                              []session.Image
	ApprovalMode                        session.ApprovalMode
	MCP                                 *MCP
	AskApproval                         func(session.Approval) bool
	Agent                               int
	Prompt, Model, Directory, SessionID string
	Thinking                            string
	// A supporting harness calls Suggest once after a successful turn.
	// The caller can finish the turn before reading the optional prediction.
	Suggest func(read func() string)
}

// The adapters only offer one-time decisions. This also covers harnesses
// that delegate permissions to the host instead of offering a launch flag.
func (r Request) Approve(detail session.Approval) bool {
	return r.ApprovalMode == session.NoApprovals || r.AskApproval != nil && r.AskApproval(detail)
}

type Runner interface {
	Run(context.Context, Request, func(Event)) error
	// Title returns an empty string if the first prompt cannot be summarized.
	Title(ctx context.Context, agent int, provider, prompt string) string
}

type Local struct{}

func executable(agent int) string {
	name := strings.ToLower(session.Agents[agent].Name)
	if agent == session.Antigravity {
		if _, err := exec.LookPath("agy"); err == nil {
			return "agy"
		}
		if _, err := exec.LookPath("agy_acp_server"); err == nil {
			return "agy_acp_server"
		}
		return "agy"
	}
	if agent == session.OpenCode {
		// The OpenCode installer may only update the interactive shell's PATH.
		if _, err := exec.LookPath(name); err != nil {
			if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
				if path, err := exec.LookPath(filepath.Join(home, ".opencode", "bin", name)); err == nil {
					return path
				}
			}
		}
	}
	return name
}

func Installed(agent int) bool {
	_, err := exec.LookPath(executable(agent))
	return err == nil
}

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
	// A cold Hermes profile may also need to start its local gateway.
	timeout := 10 * time.Second
	if agent == session.Hermes {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch agent {
	case session.Claude:
		return claudeModels(ctx, dir), nil
	case session.Codex:
		ids, err := codexModels(ctx, dir)
		return ModelCatalog{IDs: ids}, err
	case session.Pi, session.OMP:
		ids, err := piModels(ctx, dir, strings.ToLower(session.Agents[agent].Name))
		return ModelCatalog{IDs: ids}, err
	case session.OpenCode, session.Hermes, session.Antigravity:
		return acpModels(ctx, agent, dir)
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
	if req.MCP != nil {
		dir, err := req.MCP.cliDir()
		if err != nil {
			return fmt.Errorf("prepare session tools: %w", err)
		}
		defer os.RemoveAll(dir)
		ctx = context.WithValue(ctx, runDirKey{}, dir)
	}
	if req.Model == session.DefaultModel {
		req.Model = ""
	}
	switch req.Agent {
	case session.Claude:
		return runClaude(ctx, req, emit)
	case session.Codex:
		return runCodex(ctx, req, emit)
	case session.OMP:
		return runOMP(ctx, req, emit)
	case session.OpenCode, session.Hermes, session.Antigravity:
		return runACP(ctx, req, emit)
	case session.Pi:
		return runPi(ctx, req, emit)
	default:
		return errors.New("unsupported harness")
	}
}

type object = map[string]any

type wire struct {
	approve func(session.Approval) bool
	suggest func(func() string)
	live    *Request
	read    func(any) error
	stdin   io.Closer
	*json.Encoder
	*json.Decoder
}

func (w wire) Decode(v any) error {
	if w.read != nil {
		return w.read(v)
	}
	return w.Decoder.Decode(v)
}

// Only the protocol loop writes to stdin, including approvals. Move the
// blocking read to one worker while steering is enabled. Request one frame
// at a time so a suggestion or subsequent RPC never loses its first frame.
func (w *wire) listen(emit func(Event), send func(Request) error) func() {
	if w.live == nil || w.live.Steer == nil {
		return func() {}
	}
	req := *w.live
	in := req.Steer
	read := make(chan any)
	done := make(chan error)
	go func() {
		for dst := range read {
			done <- w.Decoder.Decode(dst)
		}
	}()
	w.read = func(dst any) error {
		read <- dst
		for {
			select {
			case err := <-done:
				return err
			case msg, ok := <-in:
				if !ok {
					in = nil
					continue
				}
				req.Prompt, req.Images = msg.Text, msg.Images
				if err := send(req); err != nil {
					emit(Event{Kind: "steer_error", Text: err.Error()})
				}
			}
		}
	}
	return func() { close(read) }
}

// A CLI owns its tools too. Kill the whole process group on cancellation,
// including when the child is blocked waiting for input or a tool to exit.
func runCLI(ctx context.Context, dir, name string, args []string, talk func(wire) error, env ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(cliEnv(ctx, cmd.Environ()), env...)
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

// Preserve unrecognized tool arguments, including paths and edit contents.
func approvalFields(fields map[string]json.RawMessage) string {
	var rows []string
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		value := fields[key]
		if string(value) == "null" {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) != nil {
			text = string(value)
		}
		rows = append(rows, strings.ReplaceAll(key, "_", " ")+"  "+text)
	}
	return strings.Join(rows, "\n")
}
