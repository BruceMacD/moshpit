# Session messaging and delegation over MCP

**Proposed design.** Moshpit does not ship an MCP server yet. Start by letting one existing session ask another a question. Add child sessions, background completion and live steering in stages.

For example, a Codex session working on a client could ask the Claude Code session that implemented the API which fields changed. Claude would answer using its own conversation and working directory. Codex would receive the answer without importing Claude's entire transcript.

## What Zeron does

Zeron gives agents access to its engine through tools. The engine knows the calling chat and the destination chat. Each harness keeps its own conversation. The same routing works between providers.

| Capability | Zeron tools | Behaviour |
| --- | --- | --- |
| Discovery | `whoami`, `list_devices`, `list_projects`, `list_harnesses`, `list_models` | Identify the caller and find available targets. |
| Inspection | `list_chats`, `get_chat`, `read_chat` | Find a chat by ID, unique prefix or exact title, inspect its state and read a window of messages. |
| Messaging | `send_message`, `send_messages`, `wait_for_turn` | Contact one or several existing chats and collect replies. |
| Delegation | `create_chat`, `create_chats` | Start subagents, side conversations or standalone chats. Child chats cannot create further chats. |
| Control | `respond_to_input`, `interrupt_chat`, `archive_chat` | Answer a pending question, stop a turn or archive a chat. Tool approvals stay with the user. |

Zeron also offers remote commands, device monitoring, MCP server management, plugins, themes and templates. Those features are outside this local session design.

### Two ways to get an answer

- **Peer message.** The recipient sees the sender's title and ID and can use `send_message` to reply. A caller can also request the result of the target turn directly with `wait: true`, or collect it later with `wait_for_turn`. In delegation mode, acting on an unrelated chat requires `peer: true`. Reading a chat is a separate operation. See [sender attribution][attribution] and [peer handling][peers].
- **Delegated task.** The engine records the task before dispatch. A parent can end its turn and show as waiting. When the child finishes, the engine delivers its final answer to the parent and resumes it. The child need not send a second message. The engine tracks which results a blocking wait already returned. See [background delegation][delegation].

For [automatic delivery][delivery], Zeron starts an idle chat or sends a working chat new input at the next point its harness supports. A pending question needs an answer. Explicit queue mode holds the message for later. [Zeron's MCP documentation][zeron-mcp] covers harness integration and the full tool set.

## Proposed Moshpit architecture

Expose `pit mcp` and `moshpit mcp` as two names for the same stdio bridge. Each harness starts its own bridge for the current run. All bridges connect to the existing engine for that `PIT_DATA_DIR`.

```text
Claude Code ── stdio ── pit mcp ──┐
Codex ──────── stdio ── pit mcp ──┼── private Unix socket ── pit server ── SQLite
Pi ─────────── stdio ── pit mcp ──┤                              │
Terminal UI ──────────────────────┘                        harness runners
```

The bridge translates tool calls into [engine commands and events](../internal/session/protocol.go). Keep session lookup, permission checks, run scheduling and persistence in the [server](../internal/server/server.go). A wait must leave the server's event loop free to process the reply. Streaming output and status changes must remain visible in attached terminals.

Use the server's numeric `Chat.ID` to address a session and `RunID` to identify one turn. The [chat record](../internal/session/session.go) also has a `SessionID`, which belongs to the underlying CLI and is only for resuming that provider's conversation.

### Initial tool set

| Tool | Contract |
| --- | --- |
| `whoami` | Return the calling session, run, project and harness. |
| `list_sessions` | List visible sessions with IDs, titles, projects, harnesses and status. |
| `get_session` | Return one session's metadata, parent, current run and pending approval state. |
| `read_session` | Read a bounded page of transcript messages with sender attribution. |
| `send_message` | Send text to a session ID. Return a receipt and optionally wait for the reply. |
| `wait_for_turn` | Wait for a specific receipt. Return the associated reply or report pending input, failure, cancellation or timeout. |
| `interrupt_session` | Cancel a specified run in an authorized session. Reject stale run IDs. |
| `list_harnesses` | List installed local harnesses and their supported operations. |
| `list_models` | Discover models for a harness and project using the existing catalog path. |
| `create_session` | Start a session with an explicit prompt, project, harness, model and optional worktree, branch and parent. Return the session ID, title, directory, status and first receipt. |

### 1. Message an existing session

In this example, session 12 calls `send_message` to ask session 27 about an API change.

```json
{
  "session_id": 27,
  "text": "Which fields changed in the project response?",
  "wait": false
}
```

1. Bind the bridge to session 12 when its harness starts. Derive the sender from that binding. Reject self-sends and out-of-scope targets. Keep approvals and global shutdown under user control.
2. Resolve session 27 in the engine. Record the sender and a unique message ID, and show the source in the recipient's transcript. Preserve any unsent draft. The [current prompt handler](../internal/server/agent.go) clears the draft for a UI submission, so split that UI behaviour from the shared run path.
3. For an idle target, save the prompt before starting the target harness with its own project, model and resume state. Return a receipt linking the message to the resulting run. Initially report a busy target explicitly. If approval is pending, surface that state to the caller.
4. Match `wait_for_turn` to the receipt even if the reply arrived before the wait began. Never substitute an older answer. A timeout ends the wait and leaves the target running. For parallel work, send all independent requests first, then collect their replies.

### 2. Create and coordinate child sessions

Reuse the [session and worktree creation path](../internal/server/session.go). Save the child, parent link and initial prompt in SQLite before launching the harness. Keep the sidebar flat initially. Show which session requested the work and whether the agents share a checkout. Use separate worktrees for independent edits.

Start with one level of delegation. Require an explicit prompt, cap child access at the parent's permissions and keep the local CLI's own approval rules. Give the bridge only the operations permitted for that run. Do not expose `/quit-all` or an approval tool.

### 3. Return results in the background

Persist the parent run, child run, task status and delivery acknowledgement. Let the parent finish its turn while the engine waits. On completion, resume the parent once with each undelivered result. Skip results already collected by a blocking wait. Avoid automatic back-and-forth replies between peers.

Closing the UI leaves work running. On server restart, reconcile saved tasks with completed or interrupted runs. Moshpit currently restores history without reattaching to running processes. Report interrupted work and avoid replaying its prompt. Define how stopping a parent affects outstanding children before enabling automatic wake-ups.

### 4. Handle messages during a run

Add a per-session mailbox. Start with ordered delivery between turns. Support live steering only where a harness can accept and acknowledge input during a turn. Report whether a message started a run, was queued or reached the active run. Preserve one active run per session and keep explicit holds separate from automatic delivery.

## Verification

- Exercise cross-harness messaging, a fast reply before the wait, parallel sends, stale results, retries, timeouts and cancellation.
- Check that drafts survive incoming messages and that attached terminals show the correct sender, status and reply.
- Test busy targets, pending approvals, unsupported steering, duplicate sends, self-sends, cyclic waits and unauthorized operations.
- Test child creation with and without a worktree, failed startup, UI reconnect, server restart, parent cancellation and duplicate result delivery.

[zeron-mcp]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/docs/mcp.md
[attribution]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/proto/src/agent_messages.rs#L3-L19
[peers]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/mcp/src/tools/delegation.rs#L144-L178
[delivery]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/crates/mcp/src/tools.rs#L2325-L2428
[delegation]: https://github.com/zeronsh/zeron/blob/dc830ca17d9c3dd9954bbf3d1cbf334343c38574/docs/delegation.md
