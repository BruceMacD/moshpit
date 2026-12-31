# Install and update Moshpit

[← All docs](README.md)

Install and sign in to the CLIs you want to use. Moshpit finds `claude`, `codex`, `pi`, `omp`, `opencode`, `hermes`, and `agy` on `PATH` and uses their existing settings and credentials. Moshpit also checks `~/.opencode/bin/opencode` if OpenCode is missing from the server’s `PATH`.

## Install

Install the [latest release](https://github.com/BruceMacD/moshpit/releases/latest) on macOS or Linux (ARM64 or x86-64) with the [installer](../scripts/install.sh).

```sh
curl -fsSL https://moshpit.sh/install | sh
```

The script verifies the SHA-256 checksum, installs `~/.local/bin/moshpit` and links `pit` to it. Add `~/.local/bin` to your `PATH` if needed. Run `pit version` to see the installed version.

## Start Moshpit

Run `moshpit` or its short alias `pit` from any project directory. Both commands use the same server, settings, and chat history.

On the **New chat** screen, [choose a project and start a chat](new-chat.md).

## Update

Run `pit update` or rerun the same script to get the latest stable release. It skips the download when your copy already matches.

When the binary changes, the installer restarts a running server after active and queued work finishes. A stopped server stays stopped. Reopen `pit` to reconnect after the restart. If you use [`/loop`](commands.md#recurring-checks), stop the loop with `/stop` when you’re ready to restart.

Upgrading from v0.0.1? Use the install command above for automatic restart. That version of `pit update` still uses the original installer.

To update an agent CLI, see [Harness updates](harnesses.md#harness-updates).
