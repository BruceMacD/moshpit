# Settings and colors

[← All docs](README.md)

Moshpit follows the terminal background with palettes based on Rex’s [Merino Light](../internal/tui/colors-light.json) and [Merino Dark](../internal/tui/colors.json). In Rex and other terminals that announce appearance changes, the colors switch while you work. If the terminal doesn’t report its background, Moshpit uses the dark palette.

Moshpit creates [`~/.moshpit/settings.json`](../internal/tui/settings.json) for general settings and `~/.moshpit/colors.json` for colors. Reopen the UI to apply changes to either file. No server restart is needed.

`colors.json` starts with the dark defaults. Omitted colors and values that match those defaults follow the terminal. Edited values apply to both palettes. To keep a specific color in both modes, including a dark default, set it under `colors` in [`ui.json`](#customize-the-interface).

**Colorful Markdown** and [Rex alerts](#rex-alerts) are on by default. Set either option to `false` in `~/.moshpit/settings.json` to turn it off. For example, this keeps Markdown colors and disables Rex alerts.

```json
{
  "colorfulMarkdown": true,
  "rexNotifications": false
}
```

## Markdown colors

To customize Markdown colors, edit the `markdown` section of `~/.moshpit/colors.json`. If you have an older palette, add this section at the top level. These are the dark defaults. You can override any subset of the `#RRGGBB` values.

```json
{
  "markdown": {
    "bold": "#79C0FF",
    "italic": "#BC8CFF",
    "inlineCode": "#39C5CF",
    "heading1": "#FFFFFF",
    "heading2": "#79C0FF",
    "heading3To6": "#B1BAC4",
    "tableHeader": "#B1BAC4"
  }
}
```

With colorful Markdown off, emphasis and table headers keep their formatting and use the normal text color. The top-level `heading` and `inlineCode` colors apply to level 1 and 2 headings and inline code. Links use `link` and fenced code blocks use `syntax` in both modes.

## Interface colors

The sidebar, chat and footer use your terminal background. Sent messages are slightly darker on light backgrounds and slightly lighter on dark backgrounds. If the terminal doesn't report its background, Moshpit uses `pane` to calculate that tint. `border` colors the thin outlines around the sidebar and chat. `metadata` colors the harness and model in the chat header, `activity` colors the spinner and timer, and `inputText` colors what you type. `agents` and `syntax` contain the agent and code highlighting colors.

## Customize the interface

Ask a Moshpit agent to try a change in the running app. For example, you could ask for this layout.

> Put the sidebar on the right. Show each chat’s project and model under its title. Give unread chats a green title and hide the New chat animation on mobile.

The agent can read your saved layout with `get_ui` and propose a complete replacement with [`preview_ui`](mcp.md#preview-a-ui-change). The preview appears in your open terminals. Tap **Keep** or press `Ctrl+G` to save it. Tap **Revert** or press `Ctrl+R` to discard it.

Try the [example layout](../internal/uiconfig/example.json) directly from a shell.

```sh
pit ui example | pit ui preview -
```

Run `pit ui` for the [list of options](../internal/uiconfig/guide.md) and `pit ui show` for your current overrides. You can edit `~/.moshpit/ui.json` directly. Saved edits apply immediately without a confirmation prompt or a server restart. Check a file with `pit ui check my-layout.json`. Invalid edits leave the last working layout on screen.

Desktop and mobile share the same file. Terminals under 70 columns wide also apply `mobile` overrides. For example, this puts the project below each title, keeps the mobile tap targets three lines tall and hides the animation on phones.

```json
{
  "sidebar": {
    "row": [["icon", "title", "status", "pin"], ["project"]]
  },
  "mobile": {
    "sidebar": { "rowHeight": 3 },
    "newChat": { "animation": false }
  }
}
```

`pit ui revert` discards a pending preview. `pit ui reset` previews the default layout over your existing palette. Use `pit --default-ui` to open a terminal with built-in colors and layout while you fix your files.

## Rex alerts

Leave `pit` open in a Rex pane while you work elsewhere. Moshpit reports each top-level chat’s title and status to [Rex](https://www.superlogical.com/rex/docs/build/program-status). You get one completion per chat after queued prompts and delegated work finish. Failures report **Error**. Cancellations, child chats, successful `/loop` checks and old replies on reconnect stay quiet.

For macOS banners, open [Rex Settings → Notifications → Program Activity](https://www.superlogical.com/rex/docs/reference/mac-settings#program-activity) and enable **Show system notifications** for **Done** and **Error**. Switch to another app to test it. Clicking a notification opens the Rex tab. Alerts stop when you exit the Moshpit UI, even though the server keeps working.

On iPhone and iPad, check the chat list for unread replies. [Rex lists mobile push notifications as a planned feature](https://www.superlogical.com/rex/docs/build/program-status#in-rex).

Set `"rexNotifications": false` in `~/.moshpit/settings.json` and reopen `pit` to stop sending activity to Rex. Moshpit’s unread markers still work.
