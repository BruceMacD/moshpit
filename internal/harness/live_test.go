package harness

import (
	"moshpit/internal/session"

	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt-in: two short model calls per installed CLI, in an empty project.
func TestLiveHarness(t *testing.T) {
	if os.Getenv("PIT_LIVE") != "1" {
		t.Skip("set PIT_LIVE=1 to exercise authenticated CLIs")
	}
	for agent, info := range session.Agents {
		t.Run(info.Name, func(t *testing.T) {
			if !Installed(agent) {
				t.Skip("CLI is not installed")
			}
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			req := Request{Directory: t.TempDir(), Agent: agent, Model: session.DefaultModel}
			for _, prompt := range []string{"Do not use any tools. Reply with only the word ORCHID.", "Do not use tools. Repeat the word from your preceding reply, and nothing else."} {
				req.Prompt = prompt
				var response strings.Builder
				start := time.Now()
				prev := req.SessionID
				err := (Local{}).Run(ctx, req, func(e Event) {
					if e.Kind == "session" {
						req.SessionID = e.SessionID
					}
					if e.Kind == "text" {
						response.WriteString(e.Text)
					}
				})
				t.Logf("%s, text=%q", time.Since(start), response.String())
				if err != nil {
					t.Fatal(err)
				}
				if req.SessionID == "" || (prev != "" && req.SessionID != prev) || strings.TrimSpace(response.String()) != "ORCHID" {
					t.Fatal("unexpected answer or session identity")
				}
			}
		})
	}
}
