# Delegate work to other agents

[← All docs](README.md)

Moshpit connects Claude Code, Codex, Pi, Omp, OpenCode, Hermes and Antigravity to its local [MCP server](mcp.md) automatically.

To consult an existing chat in the same project, try this prompt.

> Ask the session that implemented the API which response fields changed and wait for its answer.

To start new chats in parallel, name the agent and task for each one.

> Have Codex review the current diff and Pi run the tests. Start both in separate chats and summarize their results here.

## Background results

When an agent creates a child session, it can end its turn and let the child work in the background. Moshpit shows **Waiting for child results** and resumes the parent with the result when it’s free, even with the UI closed. A result already collected by an explicit wait won’t start another turn. These follow-ups use the parent’s current model and permissions and can incur provider charges.

Press `Esc` in a waiting parent to stop automatic delivery and keep the children running. You can still open each child to check its work or cancel it. Messages to existing sessions use explicit waits.

## Shared context

Each agent can read prompts and replies from other saved conversations in the project. Unsent drafts stay private. Children share the current checkout unless you request a separate [Git worktree](new-chat.md#git-worktrees). Each harness uses its own permissions and provider account.

## Session tools

Run `pit tools` to list the [available tools](mcp.md), or `pit tools schema send_message` to inspect one. These work from any terminal. During an active turn, the agent can also call the tools from its shell.

```sh
pit tools call whoami
pit tools call list_sessions
pit tools call read_session '{"session_id":12,"limit":3}'
```

The CLI and the `pit mcp` stdio bridge use the same session permissions. An ordinary terminal cannot act as the selected chat. See [CLI examples](mcp.md#command-line-tools) for JSON output and reading arguments from stdin.
