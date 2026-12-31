# Background server

[← All docs](README.md)

The Bubble Tea client connects to a local server that owns your chats and runs agents in the background.

Both `pit` and `moshpit` support the same commands.

| Command | What it does |
| --- | --- |
| `pit` | Open the terminal UI and start the server if needed. |
| `pit open` | Start or reuse the background server and print its PID and active agent count. This leaves the UI closed and doesn't register the current directory as a project. |
| `pit close` | Cancel active runs and queued messages, save chat history, stop the server and close all connected UIs. Safe to repeat when the server is already stopped. |
| `pit serve` | Run the server in the foreground. |

These commands use the server for your data directory. Clients connect through a private Unix socket accessible only to your OS user. The server uses the environment and CLI paths it started with.

## Disconnect and reconnect

- Enter `/exit` in the composer or close the terminal to detach. The server and active runs keep going. Run `pit` again to see live output or answer pending questions and approvals. Multiple terminals can follow the same chats.
- Enter `/quit-all` in a composer to cancel active runs and queued messages, stop the server and close every attached UI. Use this before changing the server environment.
- If the server crashes, relaunch Moshpit to restore the last checkpoint. The server starts queued messages in order using the [saved native session ID](harnesses.md#session-resumption) when available. It skips the interrupted prompt and leaves any surviving child process alone.

## Local storage

The server saves messages, tool activity, native resume state, drafts, pins, unread status, and layout in SQLite. It saves prompts before starting an agent, records native session identifiers as they arrive, checkpoints streamed text, and flushes on completion and shutdown.

The default database is `~/Library/Application Support/pit/pit.db` on macOS and `${XDG_CONFIG_HOME:-~/.config}/pit/pit.db` on Linux. Set `PIT_DATA_DIR` to override the directory. The first launch upgrades older databases, removes the bundled examples and canned replies, and keeps user prompts and drafts. Legacy Omp chats and chats for placeholder projects stay out of the sidebar.
