# Keyboard, mouse and touch controls

[← All docs](README.md)

Press `?` for keyboard controls. See [Slash commands and skills](commands.md) for commands you can type in a chat.

## Chat list and navigation

| Key | Action |
| --- | --- |
| `/` outside the composer | Search chat titles, projects, harnesses, models, and messages |
| `p` | [Pin or unpin](chats.md#pinned-chats) the selected chat |
| `/1`, `/2`, … then `Enter` | Open a pinned chat by number from the chat list or composer |
| `d` or `Delete` in the sidebar | Delete the selected chat. Press `y` to confirm or `Esc` to cancel. |
| `n` in the sidebar | Open **New chat** |
| `u` | Open [harness updates](harnesses.md#harness-updates) |
| `N` in navigation, `n` in conversation navigation, or the unread count | Open unread chats |
| `Tab` | Return to the chat list without cancelling the current turn. From the list, focus the selected chat’s message input. |
| `Shift+Tab` in a chat | Cycle through No approvals, Ask and, for Claude Code and Codex, Auto. In the command or skill picker, move to the previous result. |
| `h` or left arrow in the conversation | Return to the chat list |
| `j`, `k`, or arrows | Select a chat |
| `Enter` | Open the selected chat and focus the composer |
| `[` and `]` | Resize the sidebar |

## Mouse and touch

| Gesture | Action |
| --- | --- |
| Drag the gap between the outlined panes | Resize the sidebar. A line marks the edge while you drag. |
| Drag across text | Select text within a pane. `Cmd+C` or `Ctrl+C` copies it and `Esc` clears the selection. |
| Click a chat | Open it. Focus stays in the sidebar on wide screens and moves to the composer on narrow screens. |
| Scroll wheel or swipe | Scroll the conversation. On narrow screens, swipe the chat list to browse without changing the selected chat. |
| Click outside a dialog | Close it |

## Messages

| Key | Action |
| --- | --- |
| `i` or `Enter` | Edit the composer |
| `→` at the end of the draft | Accept the visible suggested reply and keep editing |
| `/` at the start of a draft | Filter commands as you type. Move with `↑` or `↓`, insert with `Tab`, `Enter` or a click, or dismiss with `Esc`. Press `Enter` on a complete command to run it. |
| `$` in the composer | Find a skill. Move with `↑` or `↓`, insert with `Tab` or `Enter`, or dismiss with `Esc`. |
| `Enter` in the composer | Send the prompt or queue it if this chat is busy |
| `Alt+Enter` in the composer | Steer the current run |
| `Ctrl+X` in the composer | Remove the most recently queued message |
| `Shift+Enter` or `Ctrl+J` in the composer | Insert a new line at the cursor. Use `↑` and `↓` to move between lines. |
| `Esc` in the composer | Clear the draft and suggestion when idle. During a run or a wait for children, cancel the run or wait and keep the draft. |
| `Esc` in the conversation | Cancel the active turn or stop waiting for child results. |
| `Ctrl+K` | Copy the last code block at or above the visible conversation |
| `e` | Expand tool activity |
| `g` | Show the newest message |
| `?` | Show the keyboard controls |

## Approvals and questions

| Key | Action |
| --- | --- |
| `Ctrl+O` during an approval | Review the full request. Press `Esc` to go back. |
| `Ctrl+Y` / `Ctrl+N` during an approval | Allow once or decline the tool request |
| `Ctrl+O` while writing a draft | Open a pending question |
| `Enter` / `Esc` in a question | Send the answer or skip the entire set |

See [Tool approvals and agent questions](approvals.md) for approval modes and multiple-choice questions.

## Exit

| Key | Action |
| --- | --- |
| `Ctrl+C` | Clear the current draft, including attachments. With an empty composer, press twice within five seconds to exit. |
| `Ctrl+D` | Press twice within five seconds to exit and keep the draft. |
| `/exit` in the composer or `q` outside it | Detach this UI and keep the server and agents running |
| `/quit-all`, then `Enter` | Stop all runs, the server and every attached UI |
