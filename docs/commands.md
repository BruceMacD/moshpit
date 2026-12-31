# Slash commands and skills

[← All docs](README.md)

Type `/` at the start of a message to see commands. Press `Tab` to complete a command. Press `Enter` to run it.

## Built-in commands

| Command | Action |
| --- | --- |
| `/new` | [Start a chat](new-chat.md) |
| `/chats` | Return to the chat list |
| `/2` | Open the second [pinned chat](chats.md#pinned-chats) |
| `/copy` | Copy the latest reply as Markdown |
| `/model` | Choose a model for the next turn |
| `/approval` | Change [tool approvals](approvals.md#tool-approvals) |
| `/fast` | Toggle [Fast mode](harnesses.md#fast-mode) for Claude Code or Codex |
| `/usage` | Show [usage and cost](#chat-usage) |
| `/loop 5m Check CI` | [Check CI every five minutes](#recurring-checks) |
| `/stop` | Stop this chat’s loop and cancel its current turn |
| `/exit` | Exit Moshpit and keep agents running |
| `/quit-all` | Cancel all work and stop the [server](server.md) |

## Harness commands

Moshpit sends other commands to the current agent CLI. For example, in Claude Code, type `/comp` and press `Tab` to complete `/compact`.

To sign in to Claude Code, run `claude auth login` in a separate terminal on the same machine.

## Chat usage

`/usage` adds a report to the chat. It shows token counts, context usage and estimated cost when the harness supplies them. The report stays local.

## Recurring checks

Use `/loop <interval> <prompt>` to run a prompt now and repeat it in the same chat.

```text
/loop 5m Check CI. If a test fails, summarize the failure.
```

Moshpit skips a check if the chat is busy. Checks continue after `/exit` and can count toward provider usage.

Press `Esc` to cancel one check. Use `/stop` to end the loop.

## Skills

Type `$` and part of a skill name. Select a match and press `Tab` to insert it into your message.

Moshpit finds `SKILL.md` files in your project and agent directories. You can use a skill from one harness in another.
