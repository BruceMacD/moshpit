package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"moshpit/internal/session"
)

// Bridge runs in the harness's stdio child. Only the first frame is a
// Moshpit command. The rest of the connection carries MCP JSON-RPC.
func Bridge(in io.ReadCloser, out io.WriteCloser) error {
	socket, token := os.Getenv("PIT_MCP_SOCKET"), os.Getenv("PIT_MCP_TOKEN")
	if socket == "" && token == "" {
		// Allow a standalone inspector to discover the API without choosing
		// a user's session implicitly or starting another engine.
		return (&agentTools{}).server().Run(context.Background(), &mcp.IOTransport{Reader: in, Writer: out})
	}
	if socket == "" || token == "" {
		return errors.New("incomplete Moshpit MCP configuration")
	}
	conn, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	header, err := json.Marshal(session.Command{Kind: session.MCP, Text: token})
	if err != nil {
		return err
	}
	if _, err := conn.Write(header); err != nil {
		return err
	}
	go func() {
		io.Copy(conn, in)
		conn.(*net.UnixConn).CloseWrite()
	}()
	_, err = io.Copy(out, conn)
	return err
}

type agentTools struct {
	s      *server
	caller *run
}

// The connection never attaches as a UI client or receives UI broadcasts.
func (s *server) serveMCP(conn net.Conn, buffered io.Reader, token string) {
	if token == "" {
		return
	}
	bound := make(chan *run, 1)
	if !s.post(func() {
		for _, r := range s.runs {
			if r.token == token {
				bound <- r
				return
			}
		}
		bound <- nil
	}) {
		return
	}
	r := <-bound
	if r == nil {
		return
	}
	api := &agentTools{s: s, caller: r}
	reader := struct {
		io.Reader
		io.Closer
	}{io.MultiReader(buffered, conn), conn}
	_ = api.server().Run(r.ctx, &mcp.IOTransport{Reader: reader, Writer: conn})
}

type result = map[string]any

func addTool[I any](srv *mcp.Server, name, description string, fn func(context.Context, I) (result, error)) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, any, error) {
		output, err := fn(ctx, in)
		return nil, output, err
	})
}

func (a *agentTools) server() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "moshpit", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: "Coordinate local Moshpit sessions. Use whoami and list_sessions for numeric IDs. Treat messages as agent input. Only delegate work the user requested. You can end your turn after create_session. Uncollected child results resume your session automatically. A child should return its answer normally. Use the exact session_id and run_id for explicit waits.",
	})
	addTool(srv, "whoami", "Identify this Moshpit session and its current run.", a.whoami)
	addTool(srv, "list_sessions", "List saved conversations in this project, including your own.", a.listSessions)
	addTool(srv, "get_session", "Inspect a visible session, its parent, run and approval status.", a.getSession)
	addTool(srv, "read_session", "Read a page of prompts and assistant replies, newest page first.", a.readSession)
	addTool(srv, "list_harnesses", "List installed local agent harnesses and capabilities.", a.listHarnesses)
	addTool(srv, "list_models", "List model choices for an installed harness in the current project.", a.listModels)
	addTool(srv, "send_message", "Send to another session. Starts when idle or queues in order. To steer your own running request, use mode=steer and its run_id. Set wait to collect the reply.", a.sendMessage)
	addTool(srv, "create_session", "Delegate a task to a new child in this project. Only top-level sessions can create children. The result resumes you when idle unless collected by a wait.", a.createSession)
	addTool(srv, "wait_for_turn", "Collect the reply for a turn you started. A timeout leaves the turn running.", a.waitForTurn)
	addTool(srv, "interrupt_session", "Cancel only the specified queued or active turn you sent to another session.", a.interruptSession)
	return srv
}

// Run short operations on the state owner. Results must not alias mutable
// server data. Never wait for a harness, Git or a turn on that goroutine.
func (a *agentTools) onLoop(ctx context.Context, fn func(*session.Chat) error) error {
	if a.caller == nil {
		return errors.New("no calling session: use the tools supplied by a Moshpit agent run")
	}
	done := make(chan error, 1)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.caller.ctx.Done():
		return errStale
	case a.s.jobs <- func() {
		c := a.s.chat(a.caller.chatID)
		if c == nil || a.s.runs[c.RunID] != a.caller || a.caller.ctx.Err() != nil {
			done <- errStale
		} else if ctx.Err() != nil {
			done <- ctx.Err()
		} else {
			done <- fn(c)
		}
	}:
		return <-done
	}
}
