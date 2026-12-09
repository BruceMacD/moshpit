# Orchestra

A standalone terminal mock for asynchronous coding agents, written in Go with Bubble Tea. It does not need Neovim.

## Run

```sh
./run.sh
```

The mock includes chats for Claude, Codex, Pi, and OMP. It does not start agents or create worktrees.

Chats, messages, pins, favorites, drafts, unread status, selected chat, and sidebar width persist in a local SQLite database. On macOS the default is `~/Library/Application Support/orchestra/orchestra.db`; on Linux it is `${XDG_CONFIG_HOME:-~/.config}/orchestra/orchestra.db`. Set `ORCHESTRA_DATA_DIR` to override the directory. Closing the UI currently stops its mock activity timers; a detached engine is still planned.

## Controls

| Key | Action |
| --- | --- |
| `/` | Search chat titles, projects, harnesses, models, and messages |
| `p` | Pin or unpin the selected chat |
| `n` | Open completed-agent notifications |
| `f` | Choose a starred harness/model pairing |
| `Tab` | Move between the sidebar and the conversation |
| `j`, `k`, or arrows | Select a chat |
| `Enter` | Open the selected chat |
| `[` and `]` | Resize the sidebar |
| Drag the sidebar divider | Resize the sidebar with the mouse |
| Click a chat | Select and open it |
| `i` or `Enter` | Edit the composer |
| `Enter` in the composer | Run a mock prompt; completion creates an in-app notification |
| `/new`, then `Enter` | Open the new-chat form |
| `/fav`, then `Enter` | Star or unstar the current harness/model pairing |
| `e` | Expand tool activity |
| `g` | Show the newest message |
| `?` | Show the keyboard controls |
| `q` | Quit |

### New session

Use `Tab` to move between fields. Use the left and right arrows to change the project, harness, or model. Use `Space` to toggle the worktree. Press `Enter` on `Create session` to add an automatically named mock session.
