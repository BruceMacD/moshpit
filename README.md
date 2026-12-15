# Orchestra

A terminal workspace for Claude Code, Codex, and Pi, written in Go with Bubble Tea.

## Run

Install and sign in to the CLIs you want to use. Orchestra finds `claude`, `codex`, and `pi` on `PATH` and uses their existing settings and credentials.

```sh
./run.sh
```

When there are no saved chats, the welcome screen shows which agents Orchestra found on `PATH`. Select one with the arrow keys and press `Enter`, or click its row. Press `n` to choose a project, model, or worktree first. The first prompt names the chat. Each chat can run one prompt at a time. Switch chats or draft a follow-up while a response streams.

To work in a different directory, build with `go build -o orchestra .` and run the binary from that directory. The new-session form lists the current project first, followed by previously opened projects.

| Harness | Transport | Resume state |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/headless) | `claude --print` with streaming JSON input and output | Session ID |
| [Codex](https://developers.openai.com/codex/app-server/) | `codex app-server` with JSON-RPC over stdio | Thread ID |
| [Pi](https://pi.dev/docs/latest/rpc) | `pi --mode rpc` with newline-delimited JSON | Native session file |

Each turn starts a local CLI in the selected project or worktree. **Default** uses the CLI's model selection. Claude also offers Sonnet, Opus, and Haiku. Orchestra loads additional Codex and Pi models from the CLIs in the background.

The CLI's own permissions apply. When Claude asks to use a tool, Codex requests a command or file change, or Pi asks for confirmation, open the chat and use `Ctrl+Y` to allow once or `Ctrl+N` to decline. Other interactive questions are declined or cancelled. Tools that the CLI already permits can run without a prompt.

## Local history

Orchestra saves messages, tool activity, native resume state, drafts, favorites, pins, unread status, and layout in SQLite. It saves prompts and session identifiers immediately, checkpoints streamed text, and flushes on completion and exit. Closing Orchestra stops active runs. Open a chat again to continue its native session.

The default database is `~/Library/Application Support/orchestra/orchestra.db` on macOS and `${XDG_CONFIG_HOME:-~/.config}/orchestra/orchestra.db` on Linux. Set `ORCHESTRA_DATA_DIR` to override the directory. The first launch upgrades older databases, removes the bundled examples and canned replies, and keeps user prompts and drafts. Legacy OMP chats and chats for placeholder projects stay out of the sidebar.

Terminals narrower than 70 columns show the chat list or the conversation at full width. Tap the title or press `Tab` to return to the list.

## Controls

| Key | Action |
| --- | --- |
| `/` | Search chat titles, projects, harnesses, models, and messages |
| `p` | Pin or unpin the selected chat |
| `d` or `Delete` in the sidebar | Delete the selected chat. Press `y` to confirm or `Esc` to cancel. |
| `n` on the welcome screen or in the sidebar | Open the new-chat form |
| `n` in the conversation, or `u` | Open agent updates |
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
| `Enter` in the composer | Send the prompt to this chat’s harness |
| `Esc` in the composer or conversation | Cancel this chat’s run, or leave the idle composer |
| `Ctrl+Y` / `Ctrl+N` | Allow once or decline a pending request |
| `/new`, then `Enter` | Open the new-chat form |
| `/fav`, then `Enter` | Star or unstar the current harness/model pairing |
| `e` | Expand tool activity |
| `g` | Show the newest message |
| `?` | Show the keyboard controls |
| `q` | Quit |

Deleting a chat stops its active run and removes the transcript, draft, and resume link from Orchestra. Project files, Git worktrees, and the agent CLI’s own history stay in place. Deleting the last chat brings back the welcome screen.

### New session

Use `Tab` to move between fields and the arrow keys to change the project, harness, or model. Press `Enter` on `Create session` or use `Ctrl+Enter` from any field.

By default the agent runs in the project directory. To isolate changes, press `Space` on the worktree field. Orchestra creates a branch named `orchestra/session-N` at `HEAD` and a sibling worktree under `.<project>-worktrees/session-N`. It leaves that worktree in place for future turns.

## Verify

`go test -race ./...` runs the local tests. `ORCHESTRA_LIVE=1 go test -run TestLiveHarness -count=1 -v` also sends two short prompts per CLI in temporary directories. It requires all three authenticated CLIs and uses your provider accounts.
