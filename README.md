# Orchestra

A standalone terminal mock for asynchronous coding agents, written in Go with Bubble Tea. It does not need Neovim.

## Run

```sh
./run.sh
```

Claude Code is the first real harness. Codex, Pi, and OMP remain mock sessions. Worktree selection is still a preview and does not create worktrees.

Claude requires the `claude` CLI on `PATH` and an authenticated Claude Code installation. Prompts run in the selected project directory using `--output-format stream-json`. Assistant text, thinking, tool activity, errors, and Claude's native resume ID are stored in SQLite. Headless permission prompts are denied; Orchestra does not bypass Claude's permissions. Only one Claude run is active at a time in this first integration.

Chats, messages, pins, favorites, drafts, unread status, selected chat, and sidebar width persist in a local SQLite database. On macOS the default is `~/Library/Application Support/orchestra/orchestra.db`; on Linux it is `${XDG_CONFIG_HOME:-~/.config}/orchestra/orchestra.db`. Set `ORCHESTRA_DATA_DIR` to override the directory. Closing the UI currently cancels its active Claude subprocess and stops mock activity timers; the native Claude session ID remains available for follow-up prompts after restarting. A detached engine is still planned.

Terminals narrower than 70 columns, such as a phone, show one pane at a time: the chat list, or the open conversation with `‹` before its title. Tap the title or press `Tab` to return to the list.

## Controls

| Key | Action |
| --- | --- |
| `/` | Search chat titles, projects, harnesses, models, and messages |
| `p` | Pin or unpin the selected chat |
| `n` in the sidebar | Open the new-chat form |
| `n` in the conversation, or `u` | Open completed-agent notifications |
| `f` | Choose a starred harness/model pairing |
| `Tab` | Move between the sidebar and the conversation |
| `h` or left arrow in the conversation | Return to the chat list |
| `j`, `k`, or arrows | Select a chat |
| `Enter` | Open the selected chat and focus the composer |
| `[` and `]` | Resize the sidebar |
| Drag the sidebar divider | Resize the sidebar with the mouse |
| Click a chat | Select and open it, with keyboard focus in the sidebar |
| Scroll wheel or swipe | Scroll the conversation |
| Click outside a dialog | Close it |
| `i` or `Enter` | Edit the composer |
| `Enter` in the composer | Run a Claude prompt or a mock prompt in other harnesses |
| `Esc` in the composer | Return to the session list |
| `Esc` in the conversation | Cancel the active Claude run |
| `/new`, then `Enter` | Open the new-chat form |
| `/fav`, then `Enter` | Star or unstar the current harness/model pairing |
| `e` | Expand tool activity |
| `g` | Show the newest message |
| `?` | Show the keyboard controls |
| `q` | Quit |

### New session

Use `Tab` to move between fields. Use the left and right arrows to change the project, harness, or model. Use `Space` to toggle the worktree. Press `Enter` on `Create session` to add an automatically named mock session.
