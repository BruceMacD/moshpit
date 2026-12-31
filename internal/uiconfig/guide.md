# Customize Moshpit

Edit `~/.moshpit/ui.json` or preview a complete JSON file. Running terminals
pick up changes automatically. Omitted settings use Moshpit's defaults.
An empty object `{}` restores the standard layout over your colors.json.
Moshpit follows the terminal's light or dark background. Colors set in
`ui.json` apply to both modes. Omit colors that should follow the theme.

```sh
pit ui show                       # Print saved overrides
pit ui example                    # Print a sample layout
pit ui check                      # Check the saved file
pit ui check my-layout.json       # Check a file, or use - for stdin
pit ui example | pit ui preview - # Try the sample in running terminals
pit ui preview my-layout.json     # Try a file without replacing ui.json
pit ui revert                     # Discard the pending preview
pit ui reset                      # Preview the defaults
pit --default-ui                  # Ignore custom layouts and colors for this launch
```

To change an existing layout, start with `pit ui show`, edit the returned
object and pass the full result to `pit ui preview -`. Leave the choice to
the person using the terminal. Tap **Keep** or press Ctrl+G to save it.
Tap **Revert** or press Ctrl+R to go back. Each OS user has one preview
shared by their terminals. Invalid edits leave the last valid view in place.

## Options

Use a top-level `mobile` object to override any of these options in terminals
under 70 columns wide. Nested objects inherit individual settings. Arrays
replace the whole list. Layouts contain data only and are limited to 64 KiB.

| Key | Values |
| --- | --- |
| `colors` | Any subset of colors.json, including `accent`, `selection`, `agents`, `markdown` and `syntax`. Use #RRGGBB. |
| `borders` | Show desktop pane outlines. Default true. |
| `reducedMotion` | Disable the welcome animation, row glow and title reveal. Use a static spinner. Default false. |
| `icons` / `spinner` | Icons support `auto` or `text`. The spinner supports `auto`, `dots`, `line` or `static`. |
| `sidebar` | `position` left or right, `width` 23–200 columns or 0 to use the saved width. `logo` and `sections` default to true. |
| `sidebar.row` | One to three lines of fields. `sidebar.rowHeight` sets a minimum of 1–6 rows, normally 1 on desktop and 3 on mobile. |
| `chat.header` | Up to three lines of fields. Use [] to hide the header. All chats remains available on mobile. |
| `transcript` | `maxWidth` 24–500 columns or 0 for full width. `margin` 0–20 columns. These apply to prose and the composer. Code uses the full pane. |
| `transcript` | `spacing` and `userPadding` 0–3 rows each. `reasoning` defaults to true. `tools` supports `summary`, `expanded` or `hidden`. Failed results remain visible. |
| `composer` | `placeholder` text, `padding` 0–8 columns, `compact` to remove vertical padding, `attachmentPreviews` to show cards. |
| `statusBar` | `hints` for normal keyboard hints, `elapsed` for the running timer and `fields` for the left label. Use [] to clear it. Unread counts and approval controls remain available. |
| `statusBar.contextThreshold` | Minimum context percentage to display the context field, 0–100. Applies wherever that field appears. |
| `newChat` | `animation` defaults to true, `title` to "New chat" and `recentModels` to 3. Choose 1–3 recent models. |

## Fields and styles

Set `sidebar.row` or `chat.header` to a list of lines such as
`[["icon","title","status","pin"],["project","spacer","model"]]`.
Each line holds up to ten fields. Fields following the title align right.
Use `spacer` to choose the split yourself. Missing values disappear.

Use `title`, `harness`, `model`, `project`, `thinking`, `fast`, `age`, `pin`,
`draft`, `tokens`, `context`, `cost` and `elapsed` anywhere, including in a
flat list such as `"statusBar": {"fields": ["context", "cost"]}`.
Only rows and headers support `icon`, `status` and `spacer`. Usage values
appear when the harness reports them. Draft previews can show unsent text.

Set `sidebar.titleStyle`, `chat.titleStyle`, `transcript.userStyle` or
`composer.style` to an object with `color` and `background` in #RRGGBB
and any of `bold`, `italic`, `dim`, `underline` set to true or false.

## Rules

Up to 32 rules can change `titleStyle` in both panes, `reasoning` or `tools`.
All tests in `when` must match. Later matches replace the properties they set.
Use `harness` (case insensitive), `project` (folder name), `pinned`, `unread`,
`child` or `status` (ready, working, waiting, done, cancelled, error,
question or approval).

```json
{
  "rules": [
    { "when": { "harness": "Codex" }, "reasoning": false },
    { "when": { "project": "website" }, "titleStyle": { "color": "#8EDBC7" } }
  ]
}
```
