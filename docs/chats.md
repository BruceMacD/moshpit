# Chat history and pins

[← All docs](README.md)

Press `Tab` to switch between the message input and the chat list. In the list, press `/` to search titles, projects, agents, models and messages.

## Pinned chats

Press `p` to pin or unpin the selected chat. Pins stay in order above **Recent**, even while agents work.

Type `/2` and press `Enter` to open the second pin. This shortcut works in the chat list or a blank draft. When you remove a pin, Moshpit renumbers the rest.

## Recent chats

Unread chats appear first, then active chats, then idle chats.

- A spinning ring marks an active chat.
- A filled ring marks an unread reply.
- A `?` means the agent has a [question](approvals.md#agent-questions).

## Saving and deleting chats

Moshpit saves a chat when you type a draft, pin the chat or send a message. Empty chats disappear when you leave them.

Moshpit uses your first message for the title. With Claude Code, Codex and Pi, title generation can count toward your usage.

To delete a chat, select it and press `d` or `Delete`. Press `y` to confirm or `Esc` to cancel.

Deletion stops the agent and removes the chat from Moshpit. Your project files, Git worktrees and agent CLI history stay in place.
