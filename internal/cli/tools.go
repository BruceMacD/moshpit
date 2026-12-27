package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"moshpit/internal/server"
)

func runTools(ctx context.Context, name string, args []string, in io.Reader, out io.Writer) error {
	usage := fmt.Sprintf(`Usage: %[1]s tools [list] [--search QUERY] [--json]
       %[1]s tools schema NAME [--json]
       %[1]s tools call NAME [JSON | --stdin] [--json]`, name)
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		_, err := fmt.Fprintf(out, `%s

List tools and inspect schemas from any shell. Calls require an active Moshpit
agent run. Pass a JSON object as an argument or use --stdin. Omit it for {}.
Use --json for the full MCP result. The singular "tool" also works.

  %[2]s tools list --search session
  %[2]s tools schema read_session
  %[2]s tools call whoami
  %[2]s tools call read_session '{"session_id":12,"limit":3}'
`, usage, name)
		return err
	}
	action := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	var positional []string
	var search string
	var asJSON, stdin bool
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch {
		case arg == "--json":
			asJSON = true
		case action == "list" && (arg == "--search" || arg == "-s"):
			if len(args) == 0 {
				return errors.New("--search requires a query")
			}
			search, args = args[0], args[1:]
		case action == "list" && strings.HasPrefix(arg, "--search="):
			search = strings.TrimPrefix(arg, "--search=")
		case action == "call" && (arg == "--stdin" || arg == "-"):
			stdin = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown option %q\n%s", arg, usage)
		default:
			positional = append(positional, arg)
		}
	}
	var target string
	var input json.RawMessage
	switch action {
	case "list":
		if len(positional) != 0 {
			return errors.New(usage)
		}
	case "schema":
		if len(positional) != 1 || positional[0] == "" {
			return errors.New(usage)
		}
		target = positional[0]
	case "call":
		if len(positional) < 1 || len(positional) > 2 || positional[0] == "" || stdin && len(positional) > 1 {
			return errors.New(usage)
		}
		target = positional[0]
		if !stdin {
			value := "{}"
			if len(positional) == 2 {
				value = positional[1]
			}
			in = strings.NewReader(value)
		}
		var err error
		if input, err = toolInput(in); err != nil {
			return err
		}
	default:
		return errors.New(usage)
	}

	client, err := server.ToolClient(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if !asJSON {
		enc.SetIndent("", "  ")
	}
	if action == "call" {
		return callTool(ctx, client, &mcp.CallToolParams{Name: target, Arguments: input}, enc, asJSON)
	}

	tools := []*mcp.Tool{}
	search = strings.ToLower(search)
	for tool, err := range client.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		if action == "schema" {
			if tool.Name == target {
				return enc.Encode(tool)
			}
			continue
		}
		if strings.Contains(strings.ToLower(tool.Name+" "+tool.Description), search) {
			tools = append(tools, tool)
		}
	}
	if action == "schema" {
		return fmt.Errorf("unknown tool %q. Run %s tools list", target, name)
	}
	if asJSON {
		return enc.Encode(map[string]any{"tools": tools})
	}
	if len(tools) == 0 {
		_, err := fmt.Fprintln(out, "No matching tools.")
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, tool := range tools {
		summary, _, _ := strings.Cut(tool.Description, ". ")
		fmt.Fprintf(w, "%s\t%s\n", tool.Name, strings.TrimSuffix(summary, "."))
	}
	return w.Flush()
}

func toolInput(in io.Reader) (json.RawMessage, error) {
	const maxInput = 1 << 20
	data, err := io.ReadAll(io.LimitReader(in, maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxInput {
		return nil, errors.New("tool input exceeds 1 MiB")
	}
	data = bytes.TrimSpace(data)
	if !json.Valid(data) || data[0] != '{' {
		return nil, errors.New("tool arguments must be one JSON object")
	}
	return data, nil
}

func callTool(ctx context.Context, client *mcp.ClientSession, params *mcp.CallToolParams, enc *json.Encoder, asJSON bool) error {
	result, err := client.CallTool(ctx, params)
	if err != nil {
		return err
	}
	if result.IsError {
		for _, item := range result.Content {
			if text, ok := item.(*mcp.TextContent); ok {
				return errors.New(text.Text)
			}
		}
		return errors.New("tool call failed")
	}
	if !asJSON && result.StructuredContent != nil {
		return enc.Encode(result.StructuredContent)
	}
	return enc.Encode(result)
}
