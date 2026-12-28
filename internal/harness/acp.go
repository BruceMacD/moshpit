package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"moshpit/internal/session"
)

// ACP v1 uses one newline-delimited JSON-RPC connection per CLI process.
// Only forward updates during session/prompt. session/load can replay the
// entire conversation, including old tool calls and approval prompts.
type acpClient struct {
	wire
	ctx       context.Context
	writeMu   sync.Mutex
	id        int
	sessionID string
	emit      func(Event)
	tools     map[string]bool
	caps      struct {
		LoadSession         bool
		SessionCapabilities struct{ Resume, Close, Delete *struct{} }
		PromptCapabilities  struct{ Image bool }
	}
}

type acpOption struct {
	ID, Category string
	CurrentValue json.RawMessage
	Options      []acpChoice
}

type acpChoice struct {
	Value   string
	Options []acpChoice // ACP permits grouped model choices.
}

type acpSession struct {
	SessionID     string
	ConfigOptions []acpOption
	Models        struct {
		CurrentModelID  string
		AvailableModels []struct{ ModelID string }
	}
}

func (s acpSession) option(category string) *acpOption {
	for i := range s.ConfigOptions {
		opt := &s.ConfigOptions[i]
		if opt.Category == category || opt.ID == category {
			return opt
		}
	}
	return nil
}

func choiceValues(entries []acpChoice) []string {
	var values []string
	for _, item := range entries {
		if item.Value != "" {
			values = append(values, item.Value)
		}
		values = append(values, choiceValues(item.Options)...)
	}
	return values
}

func (s acpSession) models() []string {
	var ids []string
	var current string
	if opt := s.option("model"); opt != nil {
		_ = json.Unmarshal(opt.CurrentValue, &current)
		ids = choiceValues(opt.Options)
	}
	if len(ids) == 0 {
		current = s.Models.CurrentModelID
		for _, m := range s.Models.AvailableModels {
			if m.ModelID != "" {
				ids = append(ids, m.ModelID)
			}
		}
	}
	if current != "" && !slices.Contains(ids, current) {
		ids = append(ids, current)
	}
	preferModel(ids, current)
	return ids
}

func acpModels(ctx context.Context, agent int, dir string) (ModelCatalog, error) {
	var catalog ModelCatalog
	err := withACP(ctx, Request{Agent: agent, Directory: dir}, func(c *acpClient, s acpSession) error {
		catalog.IDs = s.models()
		// Catalogs are session-scoped in ACP. Only delete the empty session
		// created for this lookup, and only if the server supports deletion.
		method := ""
		if c.caps.SessionCapabilities.Delete != nil {
			method = "session/delete"
		} else if c.caps.SessionCapabilities.Close != nil {
			method = "session/close"
		}
		if method != "" {
			_ = c.call(method, object{"sessionId": c.sessionID}, nil)
		}
		if len(catalog.IDs) == 0 {
			return errors.New("ACP returned no models. Check the CLI sign-in and provider settings")
		}
		return nil
	})
	return catalog, err
}

func withACP(ctx context.Context, r Request, fn func(*acpClient, acpSession) error) error {
	name := executable(r.Agent)
	args := []string{"acp"}
	if name == "agy_acp_server" {
		args = nil
	} else if r.Agent == session.Antigravity && r.ApprovalMode == session.NoApprovals {
		args = append(args, "--dangerously-skip-permissions")
	}
	// Let the agent cancel any work hosted outside the CLI process group.
	// Bound the grace period even if a pipe or the agent is unresponsive.
	process, kill := context.WithCancel(context.WithoutCancel(ctx))
	defer kill()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(time.Second, kill) })()
	err := runCLI(process, r.Directory, name, args, func(w wire) error {
		c := &acpClient{wire: w, ctx: ctx, tools: make(map[string]bool)}
		var init struct {
			ProtocolVersion   int
			AgentCapabilities json.RawMessage
		}
		caps := object{}
		if r.AskQuestions != nil {
			caps["elicitation"] = object{"form": object{}}
		}
		if err := c.call("initialize", object{"protocolVersion": 1, "clientCapabilities": caps, "clientInfo": object{"name": "moshpit", "version": "1"}}, &init); err != nil {
			return err
		}
		if init.ProtocolVersion != 1 {
			return fmt.Errorf("unsupported ACP version %d", init.ProtocolVersion)
		}
		if err := json.Unmarshal(init.AgentCapabilities, &c.caps); err != nil {
			return err
		}
		if len(r.Images) > 0 && !c.caps.PromptCapabilities.Image {
			return errors.New("this ACP server does not support image prompts")
		}
		servers := []object{}
		if r.MCP != nil {
			cfg, err := r.MCP.config()
			if err != nil {
				return err
			}
			cfg["name"] = "moshpit"
			cfg["env"] = []object{{"name": "PIT_MCP_SOCKET", "value": r.MCP.Socket}, {"name": "PIT_MCP_TOKEN", "value": r.MCP.Token}}
			servers = append(servers, cfg)
		}
		method := "session/new"
		params := object{"cwd": r.Directory, "mcpServers": servers}
		if r.SessionID != "" {
			params["sessionId"] = r.SessionID
			switch {
			case c.caps.SessionCapabilities.Resume != nil:
				method = "session/resume"
			case c.caps.LoadSession:
				method = "session/load"
			default:
				return errors.New("ACP server cannot resume this session")
			}
		}
		var state acpSession
		if err := c.call(method, params, &state); err != nil {
			return err
		}
		c.sessionID = r.SessionID
		if c.sessionID == "" {
			c.sessionID = state.SessionID
		}
		if c.sessionID == "" {
			return errors.New("ACP server returned no session ID")
		}
		return fn(c, state)
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func runACP(ctx context.Context, r Request, emit func(Event)) error {
	return withACP(ctx, r, func(c *acpClient, s acpSession) error {
		emit(Event{Kind: "session", SessionID: c.sessionID})
		if r.Model != "" {
			if opt := s.option("model"); opt != nil {
				if err := c.configure(&s, opt, r.Model); err != nil {
					return err
				}
			} else if r.Model != s.Models.CurrentModelID {
				if err := c.call("session/set_model", object{"sessionId": c.sessionID, "modelId": r.Model}, nil); err != nil {
					return err
				}
			}
		}
		if r.Thinking != "" {
			opt := s.option("thought_level")
			if opt == nil {
				return errors.New("this model has no ACP thinking setting")
			}
			if err := c.configure(&s, opt, r.Thinking); err != nil {
				return err
			}
		}
		blocks := []object{{"type": "text", "text": r.textPrompt()}}
		for _, img := range r.Images {
			blocks = append(blocks, object{"type": "image", "mimeType": img.MimeType, "data": img.Data})
		}
		c.emit, c.approve, c.live = emit, r.Approve, &r
		var result struct {
			StopReason string
			Usage      json.RawMessage
		}
		if err := c.call("session/prompt", object{"sessionId": c.sessionID, "prompt": blocks}, &result); err != nil {
			return err
		}
		if tokens := acpTokens(result.Usage); tokens != nil {
			// Hermes returns session counters in the v1 prompt response.
			if r.Agent == session.Hermes {
				UsageUpdate{Total: tokens}.send(emit)
			} else {
				UsageUpdate{Turn: tokens}.send(emit)
			}
		}
		switch result.StopReason {
		case "end_turn":
			return nil
		case "cancelled":
			return context.Canceled
		default:
			return fmt.Errorf("ACP turn stopped: %s", result.StopReason)
		}
	})
}

func (c *acpClient) configure(s *acpSession, opt *acpOption, value string) error {
	var current string
	_ = json.Unmarshal(opt.CurrentValue, &current)
	if value == current {
		return nil
	}
	if choices := choiceValues(opt.Options); len(choices) > 0 && !slices.Contains(choices, value) {
		return fmt.Errorf("unavailable %s %q for this session", opt.ID, value)
	}
	var result acpSession
	if err := c.call("session/set_config_option", object{"sessionId": c.sessionID, "configId": opt.ID, "value": value}, &result); err != nil {
		return err
	}
	// A model change may replace the available effort options.
	if len(result.ConfigOptions) > 0 {
		s.ConfigOptions = result.ConfigOptions
	}
	return nil
}

type acpUpdate struct {
	SessionUpdate, ToolCallID, Status, Title, Kind string
	RawInput, Content                              json.RawMessage
	Usage, CumulativeUsage, Used, Size, Cost       json.RawMessage
}

type acpParams struct {
	elicitation
	SessionID        string
	Update, ToolCall acpUpdate
	Options          []struct{ OptionID, Kind, Name string }
}

func (c *acpClient) send(frame object) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.Encode(frame)
}

func (c *acpClient) call(method string, params object, out any) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	c.id++
	if err := c.send(object{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params}); err != nil {
		return err
	}
	if method == "session/prompt" {
		defer context.AfterFunc(c.ctx, func() {
			_ = c.send(object{"jsonrpc": "2.0", "method": "session/cancel", "params": object{"sessionId": c.sessionID}})
		})()
	}
	for {
		var msg struct {
			ID, Result json.RawMessage
			Method     string
			Params     acpParams
			Error      *struct {
				Code    int
				Message string
			}
		}
		if err := c.Decode(&msg); err != nil {
			return err
		}
		if msg.Method != "" {
			if len(msg.ID) > 0 {
				reply := object{"jsonrpc": "2.0", "id": msg.ID}
				if msg.Method == "elicitation/create" {
					form := msg.Params.elicitation
					if msg.Params.SessionID != c.sessionID || c.live == nil {
						form = elicitation{}
					}
					if err := c.elicit(msg.ID, form, c.send); err != nil {
						return err
					}
					continue
				}
				if msg.Method == "session/request_permission" {
					if c.live != nil && c.live.Agent == session.Hermes && strings.HasPrefix(msg.Params.ToolCall.ToolCallID, "clarify-") {
						if err := c.hermesQuestion(msg.ID, msg.Params); err != nil {
							return err
						}
						continue
					}
					reply["result"] = object{"outcome": c.permission(msg.Params)}
				} else {
					reply["error"] = object{"code": -32601, "message": "Method not supported"}
				}
				if err := c.send(reply); err != nil {
					return err
				}
			} else if msg.Method == "session/update" && c.emit != nil && msg.Params.SessionID == c.sessionID {
				c.update(msg.Params.Update)
			}
			continue
		}
		if string(msg.ID) != strconv.Itoa(c.id) {
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("%s: %s (%d)", method, msg.Error.Message, msg.Error.Code)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(msg.Result, out)
	}
}

// Hermes can fall back to a permission card for clarify. Its allow_once
// entries are actual answers and must never go through automatic approval.
func (c *acpClient) hermesQuestion(id json.RawMessage, p acpParams) error {
	q := session.Question{Text: p.ToolCall.Title}
	var ids []string
	for _, o := range p.Options {
		if o.Kind == "allow_once" && strings.HasPrefix(o.OptionID, "choice-") {
			ids = append(ids, o.OptionID)
			q.Options = append(q.Options, session.Option{Label: o.Name})
		}
	}
	var questions []session.Question
	if p.SessionID == c.sessionID && len(ids) > 0 {
		questions = []session.Question{q}
	}
	return c.ask(string(id), 0, questions, func(a []session.Answer) error {
		outcome := object{"outcome": "cancelled"}
		if len(a) > 0 {
			outcome = object{"outcome": "selected", "optionId": ids[a[0].Selected[0]]}
		}
		return c.send(object{"jsonrpc": "2.0", "id": id, "result": object{"outcome": outcome}})
	})
}

func (c *acpClient) permission(p acpParams) object {
	cancel := object{"outcome": "cancelled"}
	if p.SessionID != c.sessionID || c.approve == nil {
		return cancel
	}
	var allow, deny string
	for _, o := range p.Options {
		switch o.Kind {
		case "allow_once":
			allow = o.OptionID
		case "reject_once":
			deny = o.OptionID
		}
	}
	// Never select a persistent permission, even when it is the only choice.
	if allow == "" {
		return cancel
	}
	t := p.ToolCall
	title := t.Title
	if title == "" {
		title = "Allow this tool call?"
	}
	details := string(t.RawInput)
	if details == "null" || details == "{}" {
		details = ""
	}
	id := deny
	if c.approve(session.Approval{Title: title, Text: details, Context: acpToolText(t.Content)}) {
		id = allow
	}
	if id == "" {
		return cancel
	}
	return object{"outcome": "selected", "optionId": id}
}

func acpToolText(raw json.RawMessage) string {
	var blocks []struct {
		Type, Path, NewText string
		Content             struct{ Type, Text string }
	}
	_ = json.Unmarshal(raw, &blocks)
	var lines []string
	for _, b := range blocks {
		switch b.Type {
		case "content":
			if b.Content.Type == "text" {
				lines = append(lines, b.Content.Text)
			}
		case "diff":
			lines = append(lines, b.Path, b.NewText)
		}
	}
	return strings.Join(lines, "\n")
}

func (c *acpClient) update(u acpUpdate) {
	switch u.SessionUpdate {
	case "usage_update":
		u.usageUpdate().send(c.emit)
	case "token_usage":
		UsageUpdate{Call: acpTokens(u.Usage)}.send(c.emit)
	case "agent_message_chunk", "agent_thought_chunk":
		var part struct{ Type, Text string }
		if json.Unmarshal(u.Content, &part) != nil || part.Type != "text" || part.Text == "" {
			return
		}
		kind := "text"
		if u.SessionUpdate == "agent_thought_chunk" {
			kind = "thinking"
		}
		c.emit(Event{Kind: kind, Text: part.Text})
	case "tool_call", "tool_call_update":
		id := u.ToolCallID
		if !c.tools[id] {
			name := u.Title
			if name == "" {
				name = u.Kind
			}
			if name == "" {
				name = "Tool"
			}
			c.emit(toolCall(id, name, u.RawInput))
			c.tools[id] = true
		}
		if u.Status == "completed" || u.Status == "failed" {
			c.emit(toolResult(id, acpToolText(u.Content), u.Status == "failed"))
			delete(c.tools, id)
		}
	}
}
