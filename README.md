<img src="docs/header.png" alt="Moshpit" width="100%">

<p align="center">
  <a href="https://moshpit.sh/">moshpit.sh</a> ·
  <a href="docs/guide.md">User guide</a> ·
  <a href="docs/mcp.md">MCP tools</a>
</p>

Moshpit runs your coding agents side by side in one terminal UI.

The built-in MCP server lets Claude Code ask Codex to review a patch or Pi to run the tests. You get the results in the same chat.

Agents can read earlier chats in the same project and work in separate Git worktrees. They keep working when you close the terminal.

Moshpit is designed for mobile terminals, with a full-screen chat list and larger tap targets.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: light)" srcset="docs/screenshots/mobile-light.png">
  <source media="(max-width: 600px)" srcset="docs/screenshots/mobile-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/chat-light.png">
  <img src="docs/screenshots/chat-dark.png" alt="A Moshpit chat where Claude Code fixes a timing bug that Codex spotted in a firefly animation" width="100%">
</picture>

# Run

Moshpit works with Claude Code, Codex, Pi, Omp, OpenCode, Hermes, and Antigravity. It uses your existing accounts and settings.

Install and sign in to at least one of these CLIs, then run the [installer](scripts/install.sh) on macOS or Linux.

```sh
curl -fsSL https://moshpit.sh/install | sh
```

Run `pit` in your project directory to start a chat. Use `pit update` to get the latest release.

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="docs/run.svg#still">
  <img src="docs/run.svg" alt="Type pit in a project directory and press Enter to open Moshpit’s New chat screen." width="100%">
</picture>

# Develop

Use Go 1.27.1 or later to build `pit` and `moshpit` from source.

```sh
go install ./cmd/...
go test -race ./...
```
