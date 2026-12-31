# Background server

[← All docs](README.md)

Moshpit runs your agents on a local server. They continue after you close the terminal or type `/exit`. Run `pit` again on the same machine to reconnect.

| Command | Action |
| --- | --- |
| `pit` | Open Moshpit and start the server if necessary |
| `pit open` | Start or reuse the server and print its status |
| `pit close` | Stop the server and close Moshpit in all connected terminals |
| `pit serve` | Run the server in the foreground |

Both `pit close` and `/quit-all` **cancel active and queued work**.

## Local storage

Moshpit saves chats, drafts and pins in `pit.db`.

| System | Default directory |
| --- | --- |
| macOS | `~/Library/Application Support/pit/` |
| Linux | `~/.config/pit/` or `$XDG_CONFIG_HOME/pit/` |

Set `PIT_DATA_DIR` to use a different directory. Each directory has its own server and chat history.
