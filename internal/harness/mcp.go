package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MCP is issued by the engine for one live run, never title or model discovery.
type MCP struct {
	Socket string `json:"socket"`
	Token  string `json:"token"`
}

type runDirKey struct{}

// Keep the grant out of command arguments and the shell environment. The
// aliases point at this engine's executable even for a development build.
func (m *MCP) cliDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "moshpit-run-*")
	if err != nil {
		return "", err
	}
	for _, name := range []string{"pit", "moshpit"} {
		if err := os.Symlink(exe, filepath.Join(dir, name)); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "run.json"), data, 0600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func cliEnv(ctx context.Context, env []string) []string {
	// A nested server or discovery process must not inherit a parent's grant.
	env = slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return name == "PIT_RUN_FILE" || name == "PIT_MCP_SOCKET" || name == "PIT_MCP_TOKEN"
	})
	if dir, ok := ctx.Value(runDirKey{}).(string); ok {
		path := dir
		if old := os.Getenv("PATH"); old != "" {
			path += string(os.PathListSeparator) + old
		}
		env = append(env, "PIT_RUN_FILE="+filepath.Join(dir, "run.json"), "PATH="+path)
	}
	return env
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
