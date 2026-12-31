# Harnesses and models

[← All docs](README.md)

A harness is the agent CLI that runs your prompts. [Install and sign in](install.md) to the CLIs you want to use before you [start a chat](new-chat.md).

## Choose a model

Select **More** or press `+` to open **Moshpit / Harness**. Use `←` and `→` to change a selection. Press `Enter` to advance from **Harness** to **Model**, **Thinking**, then **Apply**. Press `Space` or click a row label to open the full list.

Installed harnesses come first. **↑** marks a [harness update](#harness-updates). Supported harnesses without an installed CLI appear in gray at the end. Selecting one shows which CLI is missing and disables **Apply**. Press `u` then `r` to refresh the list after installing or removing a CLI.

On wider screens, the **Model** row shows only names that fit. Select **[see all]** to search the full list, or start typing a model or provider name. `/` also opens search. Use `↑` and `↓` to move through matches and `Enter` to select one. `Ctrl+U` clears the search. `Esc` keeps the current model.

**Auto** leaves the CLI's thinking settings alone. Switching harnesses resets the level to **Auto**. Available levels depend on the CLI, and not every model supports every level.

Select **Apply** to return to the form. `Esc` discards the changes. Neither action changes your project or worktree.

New chats use the CLI and model shown in **Harness**. Moshpit loads available models from each CLI. Claude Code supplies versioned names and model IDs through its `initialize` response. Search by either in **[see all]**. New chats save the exact ID you choose. If Claude Code cannot report its models, Moshpit offers the Sonnet, Opus and Haiku aliases. If no models appear, check the CLI's setup and select **Retry**. Each turn starts a local CLI in the selected project or worktree.

The [Agent Client Protocol](https://agentclientprotocol.com/protocol/session-setup) (ACP) provides model choices inside a session. Discovery opens an empty session without a prompt or Moshpit tools. Moshpit deletes that temporary session when supported, otherwise it closes it if possible. Available thinking levels depend on the model.

## Fast mode

**Fast mode** appears above **Worktree** for Claude and Codex. Tap the row or press `Space` or `Enter` to toggle it. If the model doesn't support Fast, choose **More** and pick a compatible model. Both [Claude Fast mode](https://code.claude.com/docs/en/fast-mode) and [Codex Fast mode](https://developers.openai.com/codex/speed) can increase usage. Availability depends on your account.

Fast starts off for each harness. When you start a chat with a compatible model, Moshpit remembers your choice separately for Claude and Codex, even after a restart. Unchecking Fast requests standard speed even if your CLI defaults to Fast. Models without Fast use standard speed and leave your saved choice unchanged.

In a Claude or Codex chat, type `/fast` and press `Enter` to turn Fast on or off. The change takes effect on the next turn, including a queued prompt. The current run continues at its original speed. Each chat keeps its own setting. Using `/fast` also updates the default for that harness unless you're in a child chat.

The header shows **Fast** or `↯` on small screens. Use `/model` to choose a compatible model. Switching to a model without Fast returns the chat to standard speed.

## Harness updates

Press `u` in the chat list, conversation navigation or **New chat**. An **↑** beside a harness means an update is available, queued or installing. Select that harness to see the version or progress in the footer. Tap the footer to open **Harness updates** without losing your session settings.

The list shows only harnesses with pending updates. Press `r` to recheck. Use the arrows and `Enter` to review one update, or press `a` to review all updates Moshpit can install. Press `Enter` to confirm or `Esc` to go back. If a harness needs a manual upgrade, use its original installer.

Moshpit checks in the background about every six hours. It uses the Homebrew, npm or native release source for each installation. Updates run one at a time and wait until Moshpit finishes using that harness. Press `Enter` on a queued update to cancel it. New turns for a harness being updated wait until the installer finishes. Other harnesses stay available. Moshpit can only track work running through this server.

## Session resumption

| Harness | Transport | Resume state |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/headless) | `claude --print` with streaming JSON input and output | Session ID |
| [Codex](https://developers.openai.com/codex/app-server/) | `codex app-server` with JSON-RPC over stdio | Thread ID |
| [Pi](https://pi.dev/docs/latest/rpc) | `pi --mode rpc` with newline-delimited JSON | Native session file |
| [Omp](https://omp.sh/docs/rpc) | `omp --mode rpc-ui` with newline-delimited JSON | Native session file |
| [OpenCode](https://opencode.ai/docs/cli/acp/) | `opencode acp` over stdio | ACP session ID |
| [Hermes](https://github.com/NousResearch/hermes-agent/blob/main/apps/docs/content/en/user-guide/features/acp.md) | `hermes acp` over stdio | ACP session ID |
| [Antigravity](https://antigravity.google/docs/ide/extensions/acp/) | `agy acp` over stdio, falling back to `agy_acp_server` | ACP session ID |

The [background server](server.md) saves this state so you can reconnect to your chats.
