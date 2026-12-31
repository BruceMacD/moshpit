# Chat history and pins

[← All docs](README.md)

Each sidebar row shows the harness icon and chat title. A dotted ring spins while the chat generates a reply. When a top-level chat finishes, the ring fills until you open the chat, or for about a second if you’re already reading it. A `?` marks a chat waiting for [an answer](approvals.md#agent-questions). Child chats alert you only when they need your input or approval. Moshpit opens **New chat** when there are no saved chats to show.

## Pinned chats

Pinned chats stay in number order above Recent, even while generating a reply or waiting to be read.

Press `p` in the chat list to pin or unpin a chat. New pins go to the bottom of Pinned. Unpinning moves the selection to the next pin or the first chat already in Recent. Unpinning or deleting a chat renumbers the remaining pins in order across all terminals.

Each pin’s shortcut appears at the right edge of its row. Type `/2` and press `Enter` to open the second pin from the list or an empty composer. If you have a draft, press `Tab` first to keep it. The pin order persists across restarts.

## Recent chats

In Recent, unread chats come first, followed by active top-level chats, running child chats and idle chats. Active chats sort by when the task started, so a parent keeps its place while it waits for child results and resumes work.

Idle chats in Recent sort by the time of their latest prompt. A new chat gets its first timestamp when you enter a nonblank draft. Editing that draft or reopening the app keeps it in place until you send a prompt.

## Chat titles and status

The first nonblank line of your draft appears as a live title. For Claude Code, Codex and Pi, once the agent starts responding, Moshpit asks a lightweight model through the same CLI to summarize the first prompt. For Pi, it uses the provider that handled the prompt. This separate request can count toward your usage. It runs in a temporary directory, doesn't resume your chat, and sends only the first 8 KiB of the prompt, not the conversation or project files. Omp and the ACP harnesses use the first seven words of your prompt for a title. If no lightweight model is available or generation fails, Moshpit uses up to seven words from the first line. Follow-ups don't rename the chat.

The chat header shows the harness, model, and how long ago the last prompt was sent. The project folder name appears below the time, even when the chat uses a worktree. Sending a message hides the time until you leave the chat and return. The spinner above the input shows the current step (for example, **Reading auth.go** or **Writing reply**) and the elapsed time for the whole run.

In Rex, kitty, and Ghostty, the chat list, header, and harness picker show a star for Claude, the [OpenAI logo](https://github.com/openai/openai-agents-python/blob/main/docs/assets/logo.svg) for Codex, a blue π for Pi, a purple π for Omp, a square for OpenCode, a blue wing for Hermes and an arch for Antigravity. When inline graphics are unavailable, Moshpit uses `✳`, `✺`, `π`, `Π`, `▣`, `Ħ` and `Λ`.

Text fades at the top or bottom of the conversation when there’s more to scroll to. Long titles fade at the right edge of the sidebar. On terminals with fewer than 256 colors, titles use an ellipsis instead and the conversation stays at full brightness.

## Saving and deleting chats

A blank chat is private to the terminal that opened it. Leave it empty and it disappears when you return to the list, start another session, or disconnect. Sending a prompt, keeping a nonblank draft, or pinning the chat saves it in history. Moshpit never removes a Git worktree when you leave a blank chat.

Press `d` or `Delete` in the sidebar to delete a chat. Press `y` to confirm or `Esc` to cancel.

Deleting a chat stops its active run and removes the transcript, draft, and resume link from Moshpit. Project files, Git worktrees, and the agent CLI’s own history stay in place. Deleting the last chat brings back the welcome screen.

See [Local storage](server.md#local-storage) for the database location.
