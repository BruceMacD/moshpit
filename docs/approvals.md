# Tool approvals and agent questions

[← All docs](README.md)

## Tool approvals

New chats on every harness start in **No approvals**, including child sessions created through [MCP](mcp.md). Agents can run commands and edit files without asking you. Press `Shift+Tab` once before sending your first prompt to switch to **Ask**. Each press cycles the mode and shows it in the footer for five seconds. Each chat keeps its setting across terminals and restarts.

Type `/approval` and press `Enter` to see the available modes. A check mark shows the current choice. Tap a mode or use the arrow keys and `Enter` to apply it. Press `Esc` to cancel. You can also enter `/approval ask`, `/approval none` or, on Claude Code and Codex, `/approval auto`.

- **No approvals** uses Claude Code’s `bypassPermissions`, Codex’s `never` approval policy, Omp’s `--auto-approve` and Antigravity’s `--dangerously-skip-permissions`. Codex keeps its configured sandbox, so restricted actions can still fail. Moshpit accepts Pi and Omp extension confirmations and grants one-time tool requests from OpenCode, Hermes and Antigravity.
- **Ask** forwards the harness’s approval requests to you. Tools it already permits can run without a prompt. Omp keeps its configured [`tools.approvalMode`](https://github.com/can1357/oh-my-pi/blob/main/docs/approval-mode.md). With Omp’s default `yolo`, you may see no prompts at all.
- **Auto** is available for [Claude Code](https://code.claude.com/docs/en/permission-modes) and [Codex](https://developers.openai.com/codex/agent-approvals-security/). Their automatic reviewers can allow an eligible request, deny it or ask you.

During a run, both `Shift+Tab` and `/approval` set the mode for the next turn. For example, **Ask → Auto next** means the current turn still uses Ask. Changing modes leaves pending requests unanswered.

Moshpit previews the requested action, the agent’s reason and the working directory when available. For a long command, press `Ctrl+O` to inspect the full request. Scroll with the arrow keys, Page Up, Page Down or the mouse wheel. `Esc` returns to your draft without answering.

From either view, press `Ctrl+Y` to allow the action once or `Ctrl+N` to decline. Moshpit never applies a proposed rule for future commands.

## Agent questions

When an agent asks a structured question, open the chat marked `?`. The message input grows to fit the question and its choices. If they’re too long for the screen, you can scroll them separately from the conversation above. You can answer even in **No approvals** mode. If you’re already typing a message, Moshpit keeps your draft focused. Tap **Answer question** or press `Ctrl+O` to open the question.

- Tap a choice, press its number or use `↑` and `↓`. For multiple selections, toggle each choice with `Space` or a tap. Pick **Other** to write your own answer when available.
- Press `Enter` to send your answer or `Esc` to skip without answering. For a set of questions, `Enter` advances to the next question and sends all answers on the last one. `Esc` skips the entire set. Use **Back** or `Shift+Tab` to revise an earlier answer.
- Your draft returns when you answer or skip. Press `Tab` to switch chats without losing a partial answer. A pending question survives detaching until the harness withdraws it or the run ends. Partial answers stay in the current terminal. The first submitted response wins.

This works with [Claude Code questions](https://code.claude.com/docs/en/agent-sdk/user-input), [Codex user input](https://learn.chatgpt.com/docs/app-server), [Pi extension dialogs](https://docs.earendil.com/pi/latest/rpc-extension-ui), [Omp questions and forms](https://omp.sh/docs/rpc) and [ACP forms](https://agentclientprotocol.com/protocol/v1/elicitation). Questions written as ordinary chat text still take a normal reply. Moshpit declines fields marked secret and URL authentication requests. The harness may include your answers in its tool output.
