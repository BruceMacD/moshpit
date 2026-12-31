# Start a chat

[← All docs](README.md)

Run `pit` in your project directory. On the **New chat** screen, choose a project, a [harness and model](harnesses.md), and an optional [worktree](#git-worktrees). Select **Start** and send your first message.

While the agent works, you can switch chats, [queue a follow-up or steer the current run](messages.md#queues-and-live-steering).

Press `n` in the chat list or enter `/new` in a chat to open the form again. On a phone, see [Mobile terminals](mobile.md).

## Choose a project

The welcome screen lists the current project first, followed by previously opened projects.

Use `↑`, `↓` or the mouse wheel to move between fields. Press `Enter` or `Space` on **Project** to open **Choose project** in the same column. Use `↑` and `↓` to highlight a project. `Enter` selects it and returns to the form. `Esc` keeps the current project.

In **Choose project**, select **+ Add project** or press `a`. Type or paste an existing directory. `Tab` completes the name and appends `/` for a unique match. For multiple matches, it completes the common prefix.

Use `↑` or `↓` to highlight a folder, then press `Enter` or `Tab` to open it and fill in the path. Clicking a folder does the same. Keep browsing or press `Enter` again to save and select the current directory. If no folder is highlighted, `Enter` saves and selects the path as typed.

Paths are read on the Moshpit server, including over SSH. `~` means the server user's home. Relative paths start in the directory where you launched this client.

## Choose a harness and model

**Harness** shows your three most recent distinct harness and model pairs, newest first. Each uses the thinking level from its latest chat. Click a pair or use `←` and `→` to select it. Press `Enter` to move to the next available setting.

Select **More** to [change the model or thinking level](harnesses.md#choose-a-model). Claude Code and Codex also support [Fast mode](harnesses.md#fast-mode).

## Git worktrees

By default the agent runs in the project directory. With **Worktree** enabled, Moshpit picks a name like `silver-fox-a3f92c`, creates the branch `moshpit/silver-fox-a3f92c` at the project's `HEAD` and checks it out in `.<project>-worktrees/silver-fox-a3f92c`. If the directory or branch already exists, Moshpit picks another name. The worktree stays in place for future turns, even if the chat title changes.

Press `Enter` or `Space` on **Worktree** to toggle the checkbox. To create the session, click **Start** or press `Enter` with **Start** focused. `Esc` returns to your previous chat.

## Return to the chat list

When you have chats, **New chat** opens beside the chat list. Press `Tab` from the form or any of its pickers to return directly to the list without starting a chat. In the **Add project** path field, `Tab` completes the directory name. If you have no chats yet, `Tab` only works in that field.

Press `Esc` to go back one level. On narrow screens, tapping the header does the same. If you opened **New chat** with `/new`, backing out of the form returns you to that chat.
