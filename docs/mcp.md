# MCP tools

[← All docs](README.md)

Moshpit connects agents to its local [Model Context Protocol](https://modelcontextprotocol.io/) server automatically. Agents can [delegate work](delegation.md), read chats in the same project and preview [layout changes](settings.md#customize-the-interface).

## Command-line tools

Run these commands in any terminal to list tools or inspect their arguments.

```sh
pit tools
pit tools list --search session --json
pit tools schema send_message
```

Only an agent in an active Moshpit turn can call tools. The agent can use MCP directly or run `pit tools call` in its shell.

```sh
pit tools call list_sessions
pit tools call read_session '{"session_id":12,"limit":3}'
```

Use an ID from `list_sessions` in place of `12`. Pass arguments as a JSON object or use `--stdin` to read them from a pipe.

## Tool reference

| Tool | Purpose |
| --- | --- |
| `whoami` | Identify the current chat and turn |
| `list_sessions` | List saved chats in this project |
| `get_session` | Check a chat’s status, model and pending requests |
| `read_session` | Read prompts and replies |
| `list_harnesses` | List installed agent CLIs and their capabilities |
| `list_models` | List models for a harness |
| `send_message` | Send a prompt to another chat or steer a turn |
| `create_session` | Start a child chat |
| `wait_for_turn` | Collect the result of a turn you started |
| `interrupt_session` | Cancel a queued or active turn you started |
| `get_ui` | Read the current layout and available options |
| `preview_ui` | Show a proposed layout in Moshpit |

## Ask another chat

Use `send_message` with `wait` set to `true` to get a reply in the same call.

```json
{
  "session_id": 12,
  "text": "Which API fields changed?",
  "wait": true
}
```

If the chat is busy, Moshpit queues the message. To steer a turn you started, include its `run_id` and set `mode` to `"steer"`. Check `live_steering` in `list_harnesses` for support.

## Delegate a new task

Only a top-level chat can call `create_session`. The child uses the same harness, model and checkout by default. This example gives the child a [separate worktree](new-chat.md#git-worktrees).

```json
{
  "prompt": "Review the API tests and report missing cases.",
  "worktree": true
}
```

To use a different harness, choose one from `list_harnesses`. Supply its name in `harness` and a model ID from `list_models` in `model`.

Children start in [**No approvals**](approvals.md#tool-approvals). The first result returns to the parent automatically unless the parent already collected it. For later messages, use `wait` or `wait_for_turn`.

## Collect a result

`send_message` and `create_session` return a `session_id` and a `run_id`. Use both values with `wait_for_turn` or `interrupt_session`.

```json
{ "session_id": 12, "run_id": 93 }
```

- For `timed_out`, wait again with the same IDs. Sending the prompt again creates another turn.
- For `awaiting_approval` or `awaiting_input`, wait for the user to [respond in Moshpit](approvals.md).

## Preview a UI change

Read the current layout with `get_ui`. Pass the complete layout to `preview_ui`, including any existing settings you want to keep. The user selects **Keep** or **Revert** in Moshpit.
