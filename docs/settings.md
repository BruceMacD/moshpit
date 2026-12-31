# Settings and colors

[← All docs](README.md)

Moshpit keeps your settings in `~/.moshpit/`.

| File | Controls | When changes apply |
| --- | --- | --- |
| [`settings.json`](../internal/tui/settings.json) | Markdown colors and Rex alerts | Next time you open `pit` |
| `colors.json` | Color palette | Next time you open `pit` |
| [`ui.json`](../internal/uiconfig/guide.md) | Layout and mobile settings | Immediately |

## Colors

Moshpit follows your terminal’s [light](../internal/tui/colors-light.json) or [dark](../internal/tui/colors.json) theme. To change individual colors, edit `colors.json`. Custom colors apply to both themes.

To turn off Markdown colors, set `"colorfulMarkdown": false` in `settings.json`.

## Customize the interface

Ask an agent to preview a change.

> Put the sidebar on the right. Hide the New chat animation on mobile.

You can also preview an [example layout](../internal/uiconfig/example.json) from another terminal.

```sh
pit ui example | pit ui preview -
```

Press `Ctrl+G` to keep the preview or `Ctrl+R` to revert it.

For screens under 70 columns, use the `mobile` section in `ui.json`. This example hides the animation on narrow screens.

```json
{
  "mobile": {
    "newChat": { "animation": false }
  }
}
```

Run `pit ui` for [all options](../internal/uiconfig/guide.md). Run `pit ui reset` to preview the default layout. To open Moshpit once with the default layout and colors, run `pit --default-ui`.

## Rex alerts

Leave `pit` open in a Rex pane to receive alerts when a top-level chat finishes or fails.

On macOS, open [Rex Settings → Notifications → Program Activity](https://www.superlogical.com/rex/docs/reference/mac-settings#program-activity). Enable **Show system notifications** for **Done** and **Error**. On iPhone and iPad, check the chat list for unread replies.

To disable alerts, set `"rexNotifications": false` in `settings.json`. Reopen `pit` to apply the change.
