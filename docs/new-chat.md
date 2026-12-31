# Start a chat

[← All docs](README.md)

Run `pit` in your project directory. To open **New chat** again, press `n` in the chat list or type `/new` in a chat.

1. Select a **Project**.
2. Under **Harness**, choose a recent agent and model. Select **More** for [all models and thinking levels](harnesses.md#choose-a-model).
3. For a separate Git branch, enable **Worktree**.
4. Select **Start**. Type your message and press `Enter`.

Press `Esc` to go back one step. Press `Tab` to return to the chat list.

## Choose a project

**Project** lists the current directory first, then recent projects.

To add a folder, select **+ Add project** or press `a`. Enter a path or browse with the arrow keys. In the path field, `Tab` completes the directory name. Press `Enter` to select the folder.

Over SSH, choose a path on the machine that runs Moshpit.

## Git worktrees

By default, agents work in your project directory. A worktree gives a chat its own checkout and branch at the current commit. Use one when agents need to edit the same files independently.

Moshpit creates the branch under `moshpit/` and the checkout under `.<project>-worktrees/` beside your project. The worktree stays on disk after you delete the chat.
