# Tool approvals and agent questions

[← All docs](README.md)

## Tool approvals

New chats start in **No approvals**. To change the mode, press `Shift+Tab` or type `/approval`.

| Command | How approvals work |
| --- | --- |
| `/approval none` | The agent can run commands and edit files without asking you |
| `/approval ask` | You review requests from the harness. Tools it already permits can run without a prompt |
| `/approval auto` | Claude Code or Codex reviews requests and asks you when necessary |

Each chat remembers its mode. During a run, changes apply to the next turn. Omp uses its own approval settings in **Ask** mode.

When an agent requests approval, press `Ctrl+O` to review the full request. Press `Ctrl+Y` to allow it once or `Ctrl+N` to decline.

## Agent questions

Open the chat marked `?`. If you have a draft, tap **Answer question** or press `Ctrl+O`.

- Tap a choice or use the arrow keys. For multiple choices, press `Space` to select or clear each one.
- Press `Enter` to continue. On the last question, `Enter` sends all answers.
- Press `Shift+Tab` to revise an earlier answer.
- Press `Esc` to skip the entire set.

Your draft returns after you answer or skip.
