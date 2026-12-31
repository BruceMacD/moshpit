# Messages and attachments

[← All docs](README.md)

Press `Enter` to send a message. Use `Shift+Enter` or `Ctrl+J` for a new line.

If a suggested reply appears, press `→` at the end of your draft to accept it. You can edit it before you send it.

## Attachments

In Rex, paste a screenshot with `Cmd+V` or drag an image into the message. You can also paste an absolute image path.

Choose a model that supports images. Moshpit accepts PNG, JPEG, GIF and WebP files up to 20 MiB each. Keep the files in place until you send the message.

Long pastes appear as text attachments. Moshpit sends the full text in place of the marker. To remove an attachment, click `×` or press `Backspace` just after its marker.

## Queues and live steering

Use these shortcuts while an agent works.

| Key | Action |
| --- | --- |
| `Enter` | Queue a message for the next turn |
| `Alt+Enter` | Send a correction to the current turn |
| `Ctrl+X` | Remove the last queued message |
| `Esc` | Cancel the current turn and start the next queued message, if any |

Claude Code, Codex, Pi and Omp support live steering. Answer any [pending question or approval](approvals.md) first.

Queued messages run in order, even after you close the terminal.

## Copy text and replies

- Drag to select text. Press `Cmd+C` or `Ctrl+C` to copy it.
- Press `Ctrl+K` to copy the last code block at or above your scroll position.
- Type `/copy` to copy the latest agent reply as Markdown.

In Rex, kitty and Ghostty, replies can show local images. Select an image to copy its path.
