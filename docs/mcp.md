# Session messaging and delegation over MCP

Moshpit connects Claude Code, Codex and Pi to ten local [Model Context Protocol](https://modelcontextprotocol.io/) tools. An agent can ask an existing session about work it already did, delegate a new task to a different harness, and collect replies. Each session keeps its own conversation and provider resume state.

## Try it

Start a fresh turn in an updated Moshpit server. No global MCP configuration is needed. Ask an agent something like this.

> List the sessions in this project. Find the one that implemented the API, ask which response fields changed, and wait for its answer.

For parallel work, ask the agent to start independent child sessions first, record the IDs from each result, then wait for each turn. Request separate worktrees if they will edit the same files.

**Scope.** Agents can see saved conversations in the same project, including its worktrees. Draft-only chats, unsent drafts, reasoning, tool output, credentials and provider resume IDs are excluded from the session tools. Each harness still runs with its own local settings and permissions. A delegated turn can use tools and incur provider charges like any other turn. Only a user can answer approvals in the terminal.

## Tool reference

Use numeric Moshpit session IDs from `list_sessions`. A **receipt** is the pair `session_id` and `run_id` returned by `send_message` or `create_session`. It identifies exactly one turn, even when the target has since answered another prompt.

| Tool | Arguments | Result |
| --- | --- | --- |
| `whoami` | None | Your session ID, parent ID, current run, title, project, working directory, harness, model, status and approval state. |
| `list_sessions` | None | Sessions in this project, including your own. |
| `get_session` | `session_id` | The same fields as `whoami` for a visible session. A parent ID of zero means a top-level session. |
| `read_session` | `session_id`, optional `limit` and `offset` | Prompts and assistant messages in chronological order. Skip `offset` newest messages first. Default 10, maximum 50. Each entry is clipped at 8 KiB. Check `has_more` for older pages. |
| `list_harnesses` | None | Locally installed harnesses, thinking levels, steering support and whether the caller can create a child. Installation does not guarantee sign-in. |
| `list_models` | `harness` | Model IDs from the selected CLI in the caller's directory. Claude Code falls back to Sonnet, Opus and Haiku aliases if discovery fails. |
| `send_message` | `session_id` and `text`, optional `wait` and `timeout_secs` | Start another idle session's next turn. Return session metadata and a receipt. |
| `create_session` | `prompt` and optional settings below | Start a child. Return its metadata, directory and first receipt. |
| `wait_for_turn` | `session_id` and `run_id`, optional `timeout_secs` | Collect the status and final assistant message for a turn you sent. Replies are clipped at 64 KiB. |
| `interrupt_session` | `session_id` and `run_id` | Request cancellation of the specific active turn you sent. Use `wait_for_turn` to confirm its outcome. |

### Ask a peer

Suppose `whoami` returned session 12. Call `send_message` with these arguments.

```json
{
  "session_id": 27,
  "text": "Which fields changed in the project response?",
  "wait": false
}
```

Session 27 sees a prompt labeled `[From Moshpit session 12]`. Its draft and working directory stay intact. The prompt in `read_session` also includes `sender_id` and `run_id`. The recipient can answer normally. It does not need to send a separate message back.

If the response included `run_id` 93, call `wait_for_turn` with the following receipt.

```json
{"session_id": 27, "run_id": 93, "timeout_secs": 30}
```

The result contains `status` and, when available, `reply` or a failure `notice`. A completed reply remains available to the sending session across later turns and server restarts while the target is saved.

- `wait` defaults to false. Set it to true on either sending tool to collect the result in the same call. A wait defaults to 30 seconds and accepts up to 300 seconds.
- `timed_out` leaves the target running. Wait again with the same receipt. Sending the prompt again would request another turn.
- `awaiting_approval` means the user needs to approve or decline in the target chat. Wait again after the decision.
- Final outcomes are `done`, `error`, `cancelled` or `interrupted`. An engine crash interrupts unfinished work. Moshpit does not replay the prompt.
- A prompt must be nonblank and at most 64 KiB. Self-sends and messages to busy targets fail immediately. No message is held for later. An old receipt cannot interrupt a newer run.

### Delegate a new task

A top-level Codex session in a Git project could call `create_session` with these arguments.

```json
{
  "harness": "claude",
  "model": "Sonnet",
  "prompt": "Review the API tests and report any missing cases.",
  "worktree": true,
  "branch": "review/api-tests",
  "wait": true
}
```

- `prompt` is required. `harness` defaults to the caller's harness. Choose `claude`, `codex` or `pi`. The same harness inherits the model by default. Supply a model when switching harnesses. Optional `thinking` uses a level from `list_harnesses`.
- `project` can be the current project's name or absolute path. `parent_id` defaults to the caller and must match it. Children cannot create further sessions.
- By default the child shares the parent's checkout, including any worktree. With `worktree: true`, Moshpit creates a new worktree from the registered project's `HEAD`. The default branch is `moshpit/<worktree-name>`, for example `moshpit/silver-fox-a3f92c`. Set `branch` to choose a different new branch. The directory keeps its generated name. Moshpit leaves worktrees in place.
- The child appears in the regular chat list. Closing the UI, ending the parent turn or interrupting a wait leaves accepted child work running. To stop a child turn, use its receipt or cancel it in the terminal. Global shutdown remains a user action.

## Implementation

`moshpit mcp` and `pit mcp` run the same stdio bridge. Moshpit registers it for each normal agent run. From a standalone shell the bridge advertises the tool schemas for inspection, but calls require an active run. There is no implicit choice of chat.

```text
Claude Code ── stdio ── pit mcp ──┐
Codex ──────── stdio ── pit mcp ──┼── private Unix socket ── pit server ── SQLite
Pi ─────────── stdio ── pit mcp ──┤                              │
Terminal UI ──────────────────────┘                        harness runners
```

The [harness adapters](../internal/harness/mcp.go) supply a temporary Claude MCP config, Codex thread configuration on start and resume, or a temporary Pi extension using `registerMcpServer`. Existing external MCP settings stay with the harness. The bridge runs the same executable as the engine. Air retains its last development binary under `.moshpit-air.bin/` so detached servers can launch it after the watcher exits.

The [server](../internal/server/mcp.go) binds the socket connection to a random grant valid for one live run. The engine derives the sender from this binding. The [read tools](../internal/server/mcp_read.go) use the project path for visibility. This is an application-level scope within one OS account. It does not sandbox other tools the CLI can run.

The [turn tools](../internal/server/mcp_turn.go) reuse [session creation](../internal/server/session.go) and the [prompt handler](../internal/server/agent.go). The engine saves the prompt and receipt before launching the harness. A waiter listens for approval or completion outside the state loop. [SQLite](../internal/store/store.go) stores the parent link and each receipt's sender, run ID, status and transcript range. Replies come from that range, so later messages cannot replace an earlier result.

Run `go test -race ./...` to exercise the real stdio bridge, local engine, Git worktrees, persistence and fixture harnesses without sending prompts to paid providers.

## Future work

Background wake-ups and live steering are separate from these ten tools. Today the sender explicitly collects results. A future engine could track undelivered results, resume an idle parent once and skip results already collected by a wait. Ordered mailboxes could handle busy sessions, with live steering only where a harness acknowledges it.

## Shared MCP server management

**Deferred.** Each harness currently manages its own configuration and credentials for external MCP servers.

Later, a user could configure a server such as GitHub once in Moshpit and choose which harnesses can use it. Claude Code, Codex, Pi and eventually OMP could then discover and call the same tools through the local engine.

Zeron's `list_mcp_servers` and `request_mcp_change` separate inspection from changes. A future Moshpit design could follow that approach.

- Show configured servers, connection status and sign-in requirements without exposing credentials.
- Let agents request that a server be added, removed, enabled or disabled. Apply changes only after the user approves them in the terminal.
- Have the engine manage authentication and reuse connections across authorized sessions while preserving each session's tool permissions.
- Handle servers already configured in a harness so users can opt in without duplicate tools or overwritten settings.

## What Zeron does

Zeron gives agents access to its engine through tools. The engine knows the calling chat and the destination chat. Each harness keeps its own conversation. The same routing works between providers.

| Capability | Zeron tools | Behaviour |
| --- | --- | --- |
| Discovery | `whoami`, `list_devices`, `list_projects`, `list_harnesses`, `list_models` | Identify the caller and find available targets. |
| Inspection | `list_chats`, `get_chat`, `read_chat` | Find a chat by ID, unique prefix or exact title, inspect its state and read a window of messages. |
| Messaging | `send_message`, `send_messages`, `wait_for_turn` | Contact one or several existing chats and collect replies. |
| Delegation | `create_chat`, `create_chats` | Start subagents, side conversations or standalone chats. Child chats cannot create further chats. |
| Control | `respond_to_input`, `interrupt_chat`, `archive_chat` | Answer a pending question, stop a turn or archive a chat. Tool approvals stay with the user. |

Zeron also offers remote commands, device monitoring, plugins, themes and templates. Those features are outside this local session design. Moshpit may support [shared MCP server management](#shared-mcp-server-management) in the future.

### Two ways to get an answer

- **Peer message.** The recipient sees the sender's title and ID and can use `send_message` to reply. A caller can also request the result of the target turn directly with `wait: true`, or collect it later with `wait_for_turn`. In delegation mode, acting on an unrelated chat requires `peer: true`. Reading a chat is a separate operation. See [sender attribution][attribution] and [peer handling][peers].
- **Delegated task.** The engine records the task before dispatch. A parent can end its turn and show as waiting. When the child finishes, the engine delivers its final answer to the parent and resumes it. The child need not send a second message. The engine tracks which results a blocking wait already returned. See [background delegation][delegation].

For [automatic delivery][delivery], Zeron starts an idle chat or sends a working chat new input at the next point its harness supports. A pending question needs an answer. Explicit queue mode holds the message for later. [Zeron's MCP documentation][zeron-mcp] covers harness integration and the full tool set.

[zeron-mcp]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/docs/mcp.md
[attribution]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/proto/src/agent_messages.rs#L3-L19
[peers]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/mcp/src/tools/delegation.rs#L144-L178
[delivery]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/mcp/src/tools.rs#L2325-L2428
[delegation]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/docs/delegation.md
