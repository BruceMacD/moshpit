# Harnesses and models

[← All docs](README.md)

A harness is the command-line tool that runs your agent. Moshpit uses the tools on your `PATH`.

| Harness | Command |
| --- | --- |
| Claude Code | `claude` |
| Codex | `codex` |
| Pi | `pi` |
| Omp | `omp` |
| OpenCode | `opencode` |
| Hermes | `hermes` |
| Antigravity | `agy` |

## Choose a model

1. In **New chat**, select **More** or press `+`.
2. Choose a **Harness**. Missing CLIs appear in gray.
3. Choose a **Model**. Type a name or press `/` to search.
4. Choose a **Thinking** level. **Auto** uses the CLI settings.
5. Select **Apply**.

If no models appear, check that you can sign in with the CLI. Select **Retry**.

In an existing chat, use `/model` to change the model for the next turn.

## Fast mode

For compatible Claude Code and Codex models, enable **Fast mode** in **New chat**. Use `/fast` in a chat to switch it on or off for the next turn.

Fast mode is off by default and can increase usage. Moshpit remembers your choice separately for Claude Code and Codex.

## Harness updates

An **↑** beside a harness indicates an update. Press `u` in the chat list or **New chat** to review updates.

- Press `r` to check again.
- Select one update with `Enter`, or press `a` to review all available updates.
- Press `Enter` to confirm or `Esc` to go back.

Updates wait until the harness is idle. To cancel a queued update, select it and press `Enter`.
