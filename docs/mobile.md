# Mobile terminals

[← All docs](README.md)

Terminals narrower than 70 columns show the chat list or the conversation at full width. Tap a chat title or the padding above or below it to open the chat. Tap anywhere in the **← All chats** header or press `Tab` to return to the list. The button reads **← Chats** below 28 columns.

Swipe through the chat list to scroll without changing the selected chat.

Tap **Exit** at the top right of the chat list to return to the terminal. The server and active agents keep running. Run `pit` to reconnect.

## Start a chat

Tap **+ New chat** at the bottom of the chat list. On very narrow screens the button reads **+ New** or **+**.

Tap **Project** to switch projects or **+ Add project** to browse folders. Swipe through longer lists or use **Prev** and **Next**. Tap a search field or path to type. A hardware keyboard can start typing immediately.

Tap a recent harness and model pair to select it. A check mark shows your choice. Tap **More** to change the harness, model, or thinking level. Tap anywhere on a setting’s row to see its options.

To work on a separate branch, enable [Worktree](new-chat.md#git-worktrees). Tap **Start** to open the chat.

## Keyboard and alerts in Rex

Rex on iOS can open the keyboard on any terminal tap. To keep it closed across all Rex terminals on that device, turn on [Settings → Keyboard → Open Keyboard Manually](https://www.superlogical.com/rex/docs/reference/ios-settings#keyboard). Tap Rex’s keyboard button to type.

See [Rex alerts](settings.md#rex-alerts) for notification settings.

## Customize the layout

Use the `mobile` section of `~/.moshpit/ui.json` to change the layout on narrow screens. See the [example layout](settings.md#customize-the-interface).
