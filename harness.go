package main

import (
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

type harnessEvent struct {
	reply     chan bool
	kind      string
	text      string
	sessionID string
}

type harnessRequest struct {
	approve                             func(string) bool
	runID                               int
	agent                               int
	prompt, model, directory, sessionID string
}

type harness interface {
	run(context.Context, harnessRequest, func(harnessEvent)) error
}

type localHarness struct{}

func (localHarness) run(ctx context.Context, req harnessRequest, emit func(harnessEvent)) error {
	if req.model == defaultModel {
		req.model = ""
	}
	switch req.agent {
	case claude:
		return runClaude(ctx, req, emit)
	case codex:
		return runCodex(ctx, req, emit)
	case pi:
		return runPi(ctx, req, emit)
	default:
		return errors.New("unsupported harness")
	}
}

type object = map[string]any

type wire struct {
	approve func(string) bool
	*json.Encoder
	*json.Decoder
}

// A CLI owns its tools too. Kill the whole process group on cancellation,
// including when the child is blocked waiting for input or a tool to exit.
func runCLI(ctx context.Context, dir, name string, args []string, talk func(wire) error) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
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
	err = talk(wire{Encoder: json.NewEncoder(in), Decoder: json.NewDecoder(out)})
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

func toolCall(name string, input json.RawMessage) harnessEvent {
	var args struct {
		Description, Command, Path, Pattern, URL string
		FilePath                                 string `json:"file_path"`
	}
	_ = json.Unmarshal(input, &args)
	for _, value := range []string{args.Description, args.FilePath, args.Path, args.Command, args.Pattern, args.URL} {
		if value != "" {
			return harnessEvent{kind: "tool", text: name + " " + value}
		}
	}
	return harnessEvent{kind: "tool", text: name}
}

func toolResult(text string, failed bool) harnessEvent {
	text = strings.TrimSpace(strings.ReplaceAll(ansi.Strip(text), "\t", "    "))
	if len(text) > 8192 {
		text = strings.ToValidUTF8(text[:8192], "") + "\n…"
	}
	if failed {
		text = "Failed: " + text
	}
	return harnessEvent{kind: "result", text: text}
}

// Some versions send only completed blocks, others stream deltas first.
// Only append a final block's missing suffix.
type partials map[string]*strings.Builder

func (p partials) delta(key, kind, text string, emit func(harnessEvent)) {
	if text != "" {
		if p[key] == nil {
			p[key] = &strings.Builder{}
		}
		p[key].WriteString(text)
		emit(harnessEvent{kind: kind, text: text})
	}
}

func (p partials) complete(key, kind, text string, emit func(harnessEvent)) {
	var prefix string
	if p[key] != nil {
		prefix = p[key].String()
	}
	if suffix, ok := strings.CutPrefix(text, prefix); ok && suffix != "" {
		emit(harnessEvent{kind: kind, text: suffix})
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
