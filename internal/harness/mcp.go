package harness

import (
	"encoding/json"
	"os"
)

// MCP is issued by the engine for one live run, never title or model discovery.
type MCP struct {
	Socket, Token string
}

func (m *MCP) config() (object, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return object{
		"command": path, "args": []string{"mcp"},
		"env": map[string]string{"PIT_MCP_SOCKET": m.Socket, "PIT_MCP_TOKEN": m.Token},
	}, nil
}

// Claude and Pi accept file paths. Keep the grant out of command lines and
// persistent harness settings. Codex receives the config over its stdin.
func (m *MCP) file(pi bool) (string, error) {
	config, err := m.config()
	if err != nil {
		return "", err
	}
	pattern := "moshpit-*.json"
	if pi {
		pattern = "moshpit-*.ts"
		config["exposure"] = "direct"
	} else {
		config = object{"mcpServers": object{"moshpit": config}}
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	if pi {
		data = []byte(`export default function (pi) { pi.registerMcpServer("moshpit", ` + string(data) + `); }`)
	}
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
