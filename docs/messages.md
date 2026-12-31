# Messages and attachments

[← All docs](README.md)

The composer wraps text and grows as you type. Once your draft fills the pane, scroll back through it just like the chat history. Use `↑` and `↓` to move between lines. Only line breaks you enter or paste are sent with your message.

Click to place the cursor. Typing or pasting replaces selected draft text, and `Backspace` or `Delete` removes it.

## Attachments

In Rex, paste a screenshot with `Cmd+V` or drag an image into the composer. You can also paste an absolute image path or a local `file://` URL. Moshpit recognizes PNG, JPEG, GIF and WebP files up to 20 MiB each. Your terminal must send the paths as a bracketed paste. Only a paste made up entirely of image paths triggers image attachment.

Pastes over 10 lines or 1,000 characters become text cards. Shorter pastes and text you type stay inline. Text cards show a document icon and a line count, or a character count for single-line pastes. Image cards show a picture icon and the image dimensions. Each card has a matching marker such as `[Text #2]`. Click a card to move the cursor after its marker. Click `×` or press `Backspace` after the marker to remove it. Selecting and copying a complete text marker copies the full paste.

Press `Enter` to send. Moshpit expands text in place and sends images through the harness’s native image input. Choose a model that supports images. Drafts save pasted text and reference image files by path. Keep those files available until you send. If an image changes or disappears, Moshpit keeps the draft and asks you to paste the image again.

## Queues and live steering

While a chat is working, press **Enter** to queue a separate turn. For example, queue “Run the integration tests” while the agent finishes a fix. Each chat processes its queue in order, even when you detach. The activity line shows the count and a preview of the latest queued message. **Ctrl+X** in the composer removes that message. **Esc** cancels the active run and lets the next queued turn start.

Press **Alt+Enter** to correct the current run, for example “Use the existing parser in config.go.” Codex, Pi, Omp and Claude Code handle the input through their native interfaces. Answer any [pending question or approval](approvals.md) first. Moshpit adds the correction to the transcript when the harness confirms receipt. If confirmation fails, check the draft and the agent’s response before resending. Moshpit never automatically queues an unconfirmed correction.

OpenCode, Hermes and Antigravity support queued follow-ups over ACP. Press **Esc** to cancel a running turn.

## Markdown and images

Prompts and replies render Markdown, including lists, tables and links. Code blocks show their original fences and language labels, with syntax highlighting for recognized languages. `Ctrl+K` copies only the code from the last block at or above your scroll position, preserving tabs and original line breaks.

In Rex, kitty and Ghostty, agent replies can show local Markdown images inline, such as `![Preview](screenshots/home.png)`. Relative paths start in the chat’s project or worktree. Absolute paths and local `file://` URLs also work. When Codex generates an image, Moshpit adds the saved file to the reply even if the agent only writes a caption. Keep that file available to see the preview when you reopen the chat.

Previews support PNG, JPEG, GIF and WebP files up to 20 MiB and 16 megapixels. Selecting a preview copies its path. Moshpit shows the description and path when the terminal or file can’t display a preview and never downloads remote images.

## Copy text and replies

Drag across visible text in any pane or dialog, then press `Cmd+C` on Mac or `Ctrl+C` to copy. If your terminal handles `Cmd+C` itself, use `Ctrl+C`. Copying a wrapped paragraph preserves the spaces and line breaks in the message. Press `Esc` to clear the selection. The selected pane holds its place while replies stream.

Type `/copy` and press `Enter` to copy the latest agent reply in the current chat. It copies the original Markdown, including code fences and line breaks, even when you’ve scrolled up. If there’s no reply yet, your clipboard stays unchanged.

The footer briefly shows **Copied text**, **Copied code** or **Copied reply** when the local clipboard tool succeeds. In Rex, over SSH, or without a local tool, **Sent to terminal clipboard** means Moshpit asked the viewing terminal to copy the text using OSC 52. This requires clipboard writes to be enabled in the terminal.

## Suggested replies

After a reply, the harness may suggest what to ask next. Moshpit shows the suggestion in muted text in the focused composer. Start typing a matching prefix to see just the remaining text. Press `→` at the end to fill it in, edit it, then press `Enter` to send. Inside a draft, `→` still moves the cursor. Typing something different hides the suggestion. `Esc` clears the draft and dismisses the suggestion for that turn. `Tab` returns to Chats and keeps the draft.

Until you accept a suggestion, it stays out of your draft and chat history. You can send a new prompt immediately, even while the harness is generating a suggestion.

Moshpit uses only native predictions for turns you start in the terminal. Native predictions can count toward provider usage.

- **Claude Code** can [skip the first turn, short conversations and prompts with a cold cache](https://code.claude.com/docs/en/interactive-mode#when-claude-code-skips-suggestions). Try a follow-up in the same chat. Leave the composer focused and empty after the answer. If Claude sends a prediction, the footer shows `→ Accept`.
- **Codex** support depends on its experimental `thread/prediction/request` API. Codex 0.179.0 advertises the method but returns “not implemented yet”.
- **Pi** has no equivalent in its [RPC interface](https://docs.earendil.com/pi/latest/rpc).
