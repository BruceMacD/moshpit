# Delegate work to other agents

[← All docs](README.md)

Moshpit connects each agent to its [MCP tools](mcp.md) automatically. You can ask an agent to consult another chat in the same project.

> Ask the chat that implemented the API which response fields changed. Wait for its answer.

You can also ask the agent to start separate chats for parallel tasks.

> Have Codex review the current diff and Pi run the tests. Summarize both results here.

## Background results

Each new task runs in a child chat. The original chat resumes with the results, even if you close the terminal.

While the original chat shows **Waiting for child results**, press `Esc` to stop the wait. The child chats continue. To stop a child, open its chat and press `Esc`.

## What agents share

- Agents can read saved prompts and replies in the same project. Unsent drafts stay private.
- Child chats share the current checkout unless you request separate [Git worktrees](new-chat.md#git-worktrees).
- Child chats start in [**No approvals**](approvals.md#tool-approvals), even if the original chat uses **Ask**.
- Each child and each automatic follow-up can count toward provider usage.
