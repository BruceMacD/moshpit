package harness

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestMCPRegistrationLifetime(t *testing.T) {
	t.Setenv("PIT_RUN_FILE", "outer-run")
	t.Setenv("PIT_MCP_SOCKET", "outer-socket")
	t.Setenv("PIT_MCP_TOKEN", "outer-token")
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
test -z "${PIT_MCP_TOKEN-}" && test -z "${PIT_MCP_SOCKET-}" || exit 1
test -r "$PIT_RUN_FILE"
printf '%s' "$PIT_RUN_FILE" > run-path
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
			runDir := filepath.Dir(readFixture(t, dir, "run-path"))
			if _, err := os.Stat(runDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("session tools directory survived: %v", err)
			}
		})
	}
}

func TestDiscoveryHasNoRunGrant(t *testing.T) {
	t.Setenv("PIT_RUN_FILE", "outer-run")
	t.Setenv("PIT_MCP_SOCKET", "outer-socket")
	t.Setenv("PIT_MCP_TOKEN", "outer-token")
	dir := fixtureCLI(t, "pi", `
test -z "${PIT_RUN_FILE-}${PIT_MCP_SOCKET-}${PIT_MCP_TOKEN-}"
read -r request
echo '{"type":"response","id":"get_commands","success":true,"data":{"commands":[]}}'
`)
	if _, err := SlashCommands(t.Context(), session.Pi, dir); err != nil {
		t.Fatal(err)
	}
}
