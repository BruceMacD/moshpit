package harness

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestMCPRegistrationLifetime(t *testing.T) {
	for _, tc := range []struct {
		agent                           int
		name, flag, registration, reply string
	}{
		{session.Claude, "claude", "--mcp-config", `"mcpServers":{"moshpit"`, `echo '{"type":"result","subtype":"success","result":"ok"}'`},
		{session.Pi, "pi", "--extension", `pi.registerMcpServer("moshpit"`, `
echo '{"type":"response","id":"prompt","success":true}'
read -r state
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixtureCLI(t, tc.name, `
while [ "$1" != "`+tc.flag+`" ]; do shift; done
cat "$2" > registration
read -r prompt
`+tc.reply)
			req := Request{Agent: tc.agent, Prompt: "hello", Directory: dir, MCP: &MCP{Token: "test-token", Socket: "test-socket"}}
			if err := (Local{}).Run(t.Context(), req, func(Event) {}); err != nil {
				t.Fatal(err)
			}
			raw := readFixture(t, dir, "registration")
			for _, part := range []string{tc.registration, `"args":["mcp"]`, `"PIT_MCP_TOKEN":"test-token"`, `"PIT_MCP_SOCKET":"test-socket"`} {
				if !strings.Contains(raw, part) {
					t.Fatalf("missing %s in registration", part)
				}
			}
			args := readFixture(t, dir, "args")
			if strings.Contains(args, "test-token") {
				t.Fatal("grant leaked into process args")
			}
			lines := strings.Split(args, "\n")
			path := lines[slices.Index(lines, tc.flag)+1]
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("temporary config survived: %v", err)
			}
		})
	}
}
