# Slash commands and skills

[← All docs](README.md)

Type `/` at the start of a draft to filter commands. Press `Enter` to run a complete command. For keyboard shortcuts, see [Controls](controls.md).

## Built-in commands

| Command | Action |
| --- | --- |
| `/new` | Open [**New chat**](new-chat.md) |
| `/copy` | Copy the latest agent reply as Markdown |
| `/chats` | Focus the chat list and leave the current run going |
| `/model` | Search the current harness’s models. Press `Enter` to select one for this chat’s next turn or `Esc` to keep the current model. |
| `/approval` | View or change [tool approvals](approvals.md#tool-approvals) for this chat. |
| `/fast` | Toggle [Fast mode](harnesses.md#fast-mode) and remember the choice for that harness (Claude or Codex). |
| `/usage` | Show [token counts](#chat-usage), context usage and estimated cost for this chat when available |
| `/loop 5m Check CI` | Run a [recurring check](#recurring-checks) now and every five minutes |
| `/stop` | Stop this chat’s loop and cancel its active turn |
| `/exit` | Detach this UI and keep the server and agents running |
| `/quit-all` | Stop all runs, the server and every attached UI |

To open a [pinned chat](chats.md#pinned-chats), type its number after `/`, then press `Enter`.

## Harness commands

Moshpit lists its own commands first, then numbered shortcuts with their chat titles, then commands from the current harness with its icon. Type a prefix such as `/comp` in Claude Code and press `Tab` to fill in `/compact`. Add any arguments, then press `Enter` to send it.

Moshpit asks [Claude Code](https://code.claude.com/docs/en/agent-sdk/skills), [Pi](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc-commands.md#get_commands) or [Omp](https://omp.sh/docs/rpc) for commands in the chat’s working directory. The list is cached for one minute per chat. Codex’s app-server has no slash command catalog. Use `$` for Codex skills.

Moshpit commands take priority. A slash followed only by digits stays local even when the number is unused. Moshpit passes commands it doesn’t handle to the harness as written, even if they don’t appear in the menu.

Claude Code’s `/login` requires an interactive session. Run `claude auth login` in a separate terminal on the machine running Moshpit, then resend your message in the chat.

## Chat usage

Enter `/usage` to add a snapshot of the current or most recent turn and the chat total to the conversation. You can keep typing or scroll back to compare earlier reports. Moshpit handles the command locally, even during a run. It never sends the command or the report to the agent.

Input includes cache reads and writes. Output includes reasoning. Context shows how much of the model’s window the latest request used. Cost is the harness’s estimate for the chat. Moshpit saves reported figures with the chat. Earlier turns count only when the harness restores them or Moshpit already recorded them.

## Recurring checks

Use `/loop <interval> <prompt>` in any chat. The server runs the prompt immediately and repeats it in the same chat. Use an interval like `30s`, `5m` or `1h` (minimum `1s`). Each check uses the chat’s current model and can incur provider charges.

You can ask the agent to [delegate work](delegation.md) when a check finds a problem.

```text
/loop 5m Check CI. If a test fails, ask Codex to investigate and fix it. First check whether another session is already working on that failure.
```

The sidebar shows ↻ while a loop is active. If the chat is busy or waiting for your input, Moshpit skips that interval. You can send other messages between checks without changing the recurring prompt.

- `/stop` ends the loop, even between checks, and cancels any active turn in this chat. Other chats keep running. Use `Esc` to cancel just the current turn.
- `/exit` detaches the UI and leaves the loop running. The loop ends if the harness returns an error during a check, you delete the chat, or the server stops. Loops don’t resume after a server restart.

## Skills

Type `$` at the start of a word in the composer and filter by name. For example, type `$rev`, select `$review`, and press `Tab` to insert it. You can also click a result. After inserting a skill, keep writing or press `Enter` to send. You can reference several skills in one prompt.

Moshpit looks for `SKILL.md` files in the project or worktree and in your user directories on the server. It searches `.claude/skills`, `.codex/skills`, `.pi/skills`, `.omp/skills`, and the shared `.agents/skills` and `.agent/skills` directories up to the repository root. It also checks `.opencode/skills` and `.hermes/skills`. At home, the default locations include `~/.pi/agent/skills`, `~/.omp/agent/skills`, `~/.config/opencode/skills`, `~/.hermes/skills` and `~/.gemini/config/skills`. Each name appears once. The closest project directory wins, then the active harness within that directory.

Moshpit keeps `$name` in chat history. It uses native skill references when available and gives the agent the matching file path for skills from another tool. You can use Omp skills in any chat.
