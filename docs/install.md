# Install and update Moshpit

[← All docs](README.md)

Moshpit runs on macOS and Linux. It uses the accounts and settings of your [agent CLIs](harnesses.md).

## Install

1. Install and sign in to at least one agent CLI.
2. Run the [Moshpit installer](../scripts/install.sh).

   ```sh
   curl -fsSL https://moshpit.sh/install | sh
   ```

3. Run `pit` in your project directory to [start a chat](new-chat.md).

If your shell cannot find `pit`, add `~/.local/bin` to your `PATH`.

## Update

Run `pit version` to check your version. Run `pit update` to install the latest release.

If the server is active, it restarts after current and queued work finishes. Run `pit` to reconnect.

To update the agents themselves, see [Harness updates](harnesses.md#harness-updates).
