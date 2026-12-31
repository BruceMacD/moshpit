# Session messaging, delegation and UI previews over MCP

[← All docs](README.md)

Moshpit connects Claude Code, Codex, Pi, Omp, OpenCode, Hermes and Antigravity to local [Model Context Protocol](https://modelcontextprotocol.io/) tools. An agent can ask an existing session about work it already did, delegate a new task to a different harness, collect replies and preview interface changes. Each session keeps its own conversation and provider resume state.

## Try it

Start a fresh turn in an updated Moshpit server. No global MCP configuration is needed. Ask an agent something like this.

> List the sessions in this project. Find the one that implemented the API, ask which response fields changed, and wait for its answer.

For parallel work, ask the agent to [delegate tasks](delegation.md) to independent child sessions and end its turn. Moshpit resumes it automatically with the results. Request [separate worktrees](new-chat.md#git-worktrees) if the children will edit the same files.

**Scope.** Agents can see saved conversations in the same project, including its worktrees. Draft-only chats, unsent drafts, reasoning, tool output, credentials and provider resume IDs are excluded from the session tools. A delegated turn can use tools and incur provider charges like any other turn.

New child sessions start in [**No approvals**](approvals.md#tool-approvals), even if the parent uses Ask. Existing sessions keep their saved mode. Agents cannot change the approval mode or answer a pending request through MCP.

## Command-line tools

Run these commands in any shell to browse the tool catalog. They work without a running server. `pit tools` is short for `pit tools list`. Both `moshpit` and `pit` accept `tools` or `tool`.

```sh
pit tools
pit tools list --search session --json
pit tools schema send_message
```

**Calls require an active Moshpit agent turn.** The agent can use the following commands from its shell. The server identifies the caller from that turn, regardless of the terminal's selected chat or the current directory.

```sh
pit tools call whoami
pit tools call list_sessions
pit tools call read_session '{"session_id":12,"limit":3}'
printf '%s\n' '{"session_id":12,"text":"Which tests passed?","wait":true}' |
  pit tools call send_message --stdin
```

Use a session ID from `list_sessions` in place of 12. Pass one JSON object inline or through `--stdin`. Omitting the arguments sends `{}`. The default call output is the tool's JSON result. With `--json`, calls print the full MCP response including `structuredContent`, listings print a `tools` array inside an object, and schemas print the compact MCP tool definition. Errors go to stderr with a nonzero exit status.

Moshpit adds both command names to the harness's `PATH` and sets `PIT_RUN_FILE` to a private file for that run. The server rejects the grant when the turn ends. Moshpit removes the file when the harness exits. If a harness sandbox blocks access to the file or socket, use the registered MCP tools.

## Tool reference

Use numeric Moshpit session IDs from `list_sessions`. A **receipt** is the pair `session_id` and `run_id` returned by `send_message` or `create_session`. It identifies exactly one turn, even when the target has since answered another prompt.

| Tool | Arguments | Result |
| --- | --- | --- |
| `whoami` | None | Your session ID, parent ID, current run, title, project, working directory, harness, model, status, `approval_pending` and `question_pending`. |
| `list_sessions` | None | Sessions in this project, including your own. |
| `get_session` | `session_id` | The same fields as `whoami` for a visible session. A parent ID of zero means a top-level session. |
| `read_session` | `session_id`, optional `limit` and `offset` | Prompts and assistant messages in chronological order. Skip `offset` newest messages first. Default 10, maximum 50. Each entry is clipped at 8 KiB. Check `has_more` for older pages. |
| `list_harnesses` | None | Locally installed harnesses, thinking levels, steering support and whether the caller can create a child. Installation does not guarantee sign-in. |
| `list_models` | `harness` | Model IDs from the selected CLI in the caller's directory. `fast_models` lists IDs that support Fast mode when available. Claude Code falls back to Sonnet, Opus and Haiku aliases if discovery fails. |
| `send_message` | `session_id` and `text`, optional `mode`, `run_id`, `wait` and `timeout_secs` | Start a turn, queue a follow-up or steer a turn you started. Return session metadata and a receipt. |
| `create_session` | `prompt` and optional settings below | Start a child. Return its metadata, directory and first receipt. Uncollected results resume the parent automatically. |
| `wait_for_turn` | `session_id` and `run_id`, optional `timeout_secs` | Collect the status and final assistant message for a turn you sent. Replies are clipped at 64 KiB. |
| `interrupt_session` | `session_id` and `run_id` | Remove a queued message or cancel an active turn you sent. Use `wait_for_turn` to confirm its outcome. |
| `get_ui` | None | Saved UI overrides, preview status, customization guide and example. |
| `preview_ui` | `layout` | Validate a complete JSON layout and offer a live preview in the user's terminals. |

### Preview a UI change

Call `get_ui` and edit its `layout` object, keeping unrelated overrides. Pass the complete object as `layout` to `preview_ui`. For example, starting from the default layout, this hides the animation only on narrow screens.

```json
{ "layout": { "mobile": { "newChat": { "animation": false } } } }
```

The [layout settings](../internal/uiconfig/guide.md) apply across projects on the same machine. One preview can be open at a time. The user chooses **Keep** or **Revert** in Moshpit. A successful tool call means the preview is ready for review. It does not save the proposed settings. An empty `layout` object previews the defaults.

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
- `awaiting_input` means the user has a [question](approvals.md#agent-questions) to answer or skip in the target chat. Keep the same receipt. Only the terminal can answer.
- Final outcomes are `done`, `error`, `cancelled` or `interrupted`. An engine crash interrupts the active turn. On restart, Moshpit starts messages still in the queue. Explicit shutdown with `pit close` or `/quit-all` cancels them.
- A prompt must be nonblank and at most 64 KiB. Self-sends fail. An old receipt cannot interrupt a newer run.

### Queue a follow-up or steer the active turn

The default `mode` is `queue`. Omit `run_id`. An idle session starts immediately. A busy one returns `status: "queued"` and a new receipt. The `queued` field counts pending messages. The session processes them in order, including messages from the terminal. Only delivered prompts appear in `read_session`. Waiting on a queued receipt covers both time in the queue and the turn itself. An earlier turn may need an answer or approval before the queue can advance.

To correct an active turn you started, call `send_message` with its exact receipt.

```json
{"session_id": 27, "run_id": 93, "mode": "steer", "text": "Include the new pagination fields."}
```

The call waits for the harness to accept the input and returns `delivery: "steered"` with the same receipt. With `wait: true`, confirmation and the reply share the timeout. If confirmation times out, the result includes `delivery: "unconfirmed"`. Check the transcript before retrying. Moshpit never queues a failed correction. Check `live_steering` in `list_harnesses` before steering. ACP sessions support queued follow-ups. Steering requires an active turn with no pending question, approval or unconfirmed correction.

Moshpit uses [Omp steering](https://omp.sh/docs/rpc), [Codex turn steering](https://developers.openai.com/codex/app-server/#steer-an-active-turn), [Pi’s steer command](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc-commands.md#steer) and [Claude Code streaming input](https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode) with [user message replay](https://code.claude.com/docs/en/cli-reference#cli-flags).

### Delegate a new task

A top-level Codex session in a Git project could call `create_session` with these arguments.

```json
{
  "harness": "claude",
  "model": "Sonnet",
  "prompt": "Review the API tests and report any missing cases.",
  "worktree": true,
  "branch": "review/api-tests",
  "wait": false
}
```

- `prompt` is required. `harness` defaults to the caller's harness. Choose `claude`, `codex` or `pi`. The same harness inherits the model by default. Supply a model when switching harnesses. Optional `thinking` uses a level from `list_harnesses`.
- For Claude and Codex, set `speed` to `standard` or `fast`. Fast can increase usage. Choose a model from `fast_models` in `list_models`. Omitting `speed` leaves the CLI's speed settings alone.
- `project` can be the current project's name or absolute path. `parent_id` defaults to the caller and must match it. Children cannot create further sessions.
- By default the child shares the parent's checkout, including any worktree. With `worktree: true`, Moshpit creates a new worktree from the registered project's `HEAD`. The default branch is `moshpit/<worktree-name>`, for example `moshpit/silver-fox-a3f92c`. Set `branch` to choose a different new branch. The directory keeps its generated name. Moshpit leaves worktrees in place.
- The child appears in the regular chat list. Closing the UI, ending the parent turn or interrupting a wait leaves accepted child work running. To stop a child turn, use its receipt or cancel it in the terminal. Global shutdown remains a user action.

### Background results

The first turn of a new child reports back automatically. The parent can finish its current turn and show `waiting` while the child works. When a result arrives, the server starts a follow-up in the parent’s own session. The prompt identifies each child session, run and outcome and includes the same final reply or failure notice as `wait_for_turn`. The server leaves drafts, selection and scroll position intact. This works with every terminal detached.

- A busy parent finishes its turn first, including any questions or approval decisions. Results ready together share a follow-up, with large batches split across turns. Each follow-up uses the parent’s current settings and may incur provider charges.
- A terminal result returned by `wait: true` or `wait_for_turn` counts as collected. A timeout, pending question or approval leaves automatic delivery enabled. You can still look up a receipt after delivery.
- `send_message` uses explicit waits, including for later messages to a child. The automatic follow-up creates no return receipt, so answering it cannot automatically wake the child.
- Cancelling a parent turn, pressing `Esc` while waiting, or deleting the parent stops outstanding deliveries. A failed parent turn also stops them. Children can finish independently. Deleting a child discards its pending result. `/quit-all` cancels running turns and outstanding waits.
- After a crash, Moshpit delivers uncollected results and reports interrupted child turns as `interrupted`. It never replays a saved prompt. If a follow-up had already started, its input remains in the parent transcript.

## Implementation

`moshpit mcp` and `pit mcp` run the same stdio bridge. Moshpit registers it for each normal agent run. From a standalone shell the bridge advertises the tool schemas for inspection, but calls require an active run. There is no implicit choice of chat.

```text
Claude Code ── stdio ── pit mcp ──┐
Codex ──────── stdio ── pit mcp ──┼── private Unix socket ── pit server ── SQLite
Pi and Omp ─── stdio ── pit mcp ──┤                              │
ACP agents ─── stdio ── pit mcp ──┤                              │
Terminal UI ──────────────────────┘                        harness runners
```

The [harness adapters](../internal/harness/mcp.go) supply a temporary Claude MCP config, Codex thread configuration on start and resume, a temporary Pi extension using `registerMcpServer`, or an Omp plugin directory containing a private MCP configuration. ACP harnesses receive the bridge command and its per-run environment over stdio on session creation and resume. Existing external MCP settings stay with the harness. The bridge runs the same executable as the engine. Air retains its last development binary under `.moshpit-air.bin/` so detached servers can launch it after the watcher exits.

The [server](../internal/server/mcp.go) binds the socket connection to a random grant valid for one live run. The engine derives the sender from this binding. The [read tools](../internal/server/mcp_read.go) use the project path for visibility. This is an application-level scope within one OS account. It does not sandbox other tools the CLI can run.

The [turn tools](../internal/server/mcp_turn.go) reuse [session creation](../internal/server/session.go) and the [prompt handler](../internal/server/agent.go). The engine saves the prompt and receipt before launching the harness. A waiter listens for questions, approvals or completion outside the state loop. [SQLite](../internal/store/store.go) stores the parent link and each receipt's sender, run ID, status, transcript range and delivery flag. Replies come from that range, so later messages cannot replace an earlier result. [Delivery](../internal/server/delivery.go) clears the flag in the same transaction that saves the follow-up prompt, before launching the parent harness. Receipts from versions before automatic delivery stay inactive.

Run `go test -race ./...` to exercise the real stdio bridge, local engine, Git worktrees, persistence and fixture harnesses without sending prompts to paid providers.

## Shared MCP server management

**Deferred.** Each harness currently manages its own configuration and credentials for external MCP servers.

Later, a user could configure a server such as GitHub once in Moshpit and choose which harnesses can use it. All harnesses could then discover and call the same tools through the local engine.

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
