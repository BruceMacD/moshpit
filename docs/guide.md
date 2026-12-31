# Moshpit guide

[Install](#install-and-update) · [Start a chat](#start-a-chat) · [Controls](#controls) · [Approvals](#tool-approvals) · [Settings](#settings-and-colors) · [Agent tools](mcp.md) · [Development](#development)

A terminal workspace for Claude Code, Codex, Pi, Omp, OpenCode, Hermes, and Antigravity. The Bubble Tea client connects to a local server that owns your chats and runs agents in the background.

## Run

Install and sign in to the CLIs you want to use. Moshpit finds `claude`, `codex`, `pi`, `omp`, `opencode`, `hermes`, and `agy` on `PATH` and uses their existing settings and credentials. Moshpit also checks `~/.opencode/bin/opencode` if OpenCode is missing from the server’s `PATH`.

Run `moshpit` or its short alias `pit` from any project directory. Both commands use the same server, settings, and chat history.

### Install and update

Install the [latest release](https://github.com/BruceMacD/moshpit/releases/latest) on macOS or Linux (ARM64 or x86-64) with the [installer](../scripts/install.sh).

```sh
curl -fsSL https://moshpit.sh/install | sh
```

The script verifies the SHA-256 checksum, installs `~/.local/bin/moshpit` and links `pit` to it. Add `~/.local/bin` to your `PATH` if needed. Run `pit version` to see the installed version. Run `pit update` or rerun the same script to get the latest stable release. It skips the download when your copy already matches.

When the binary changes, the installer restarts a running server after active and queued work finishes. A stopped server stays stopped. Reopen `pit` to reconnect after the restart. If you use `/loop`, stop the loop with `/stop` when you’re ready to restart.

Upgrading from v0.0.1? Use the install command above for automatic restart. That version of `pit update` still uses the original installer.

### Start a chat

The welcome screen doubles as the **New chat** screen. Choose a project, a harness and model, and an optional worktree, then select `Start`. While a response streams, you can switch chats, queue a follow-up or steer the current run.

The first nonblank line of your draft appears as a live title. For Claude Code, Codex and Pi, once the agent starts responding, Moshpit asks a lightweight model through the same CLI to summarize the first prompt. For Pi, it uses the provider that handled the prompt. This separate request can count toward your usage. It runs in a temporary directory, doesn't resume your chat, and sends only the first 8 KiB of the prompt, not the conversation or project files. Omp and the ACP harnesses use the first seven words of your prompt for a title. If no lightweight model is available or generation fails, Moshpit uses up to seven words from the first line. Follow-ups don't rename the chat.

The chat header shows the harness, model, and how long ago the last prompt was sent. The project folder name appears below the time, even when the chat uses a worktree. Sending a message hides the time until you leave the chat and return. The spinner above the input shows the current step (for example, **Reading auth.go** or **Writing reply**) and the elapsed time for the whole run.

In Rex, kitty, and Ghostty, the chat list, header, and harness picker show a star for Claude, the [OpenAI logo](https://github.com/openai/openai-agents-python/blob/main/docs/assets/logo.svg) for Codex, a blue π for Pi, a purple π for Omp, a square for OpenCode, a blue wing for Hermes and an arch for Antigravity. When inline graphics are unavailable, Moshpit uses `✳`, `✺`, `π`, `Π`, `▣`, `Ħ` and `Λ`.

The welcome screen lists the current project first, followed by previously opened projects.

## Settings and colors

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

The sidebar, chat and footer use your terminal background. Sent messages are slightly darker on light backgrounds and slightly lighter on dark backgrounds. If the terminal doesn't report its background, Moshpit uses `pane` to calculate that tint. `border` colors the thin outlines around the sidebar and chat. `metadata` colors the harness and model in the chat header, `activity` colors the spinner and timer, and `inputText` colors what you type. `agents` and `syntax` contain the agent and code highlighting colors.

## Customize the interface

Ask a Moshpit agent to try a change in the running app. For example, you could ask for this layout.

> Put the sidebar on the right. Show each chat’s project and model under its title. Give unread chats a green title and hide the New chat animation on mobile.

The agent can read your saved layout with `get_ui` and propose a complete replacement with `preview_ui`. The preview appears in your open terminals. Tap **Keep** or press `Ctrl+G` to save it. Tap **Revert** or press `Ctrl+R` to discard it.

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

## Background server

Both `pit` and `moshpit` support the same commands.

| Command | What it does |
| --- | --- |
| `pit` | Open the terminal UI and start the server if needed. |
| `pit open` | Start or reuse the background server and print its PID and active agent count. This leaves the UI closed and doesn't register the current directory as a project. |
| `pit close` | Cancel active runs and queued messages, save chat history, stop the server and close all connected UIs. Safe to repeat when the server is already stopped. |
| `pit serve` | Run the server in the foreground. |

These commands use the server for your data directory. Clients connect through a private Unix socket accessible only to your OS user. The server uses the environment and CLI paths it started with.

- Enter `/exit` in the composer or close the terminal to detach. The server and active runs keep going. Run `pit` again to see live output or answer pending questions and approvals. Multiple terminals can follow the same chats.
- Enter `/quit-all` in a composer to cancel active runs and queued messages, stop the server and close every attached UI. Use this before changing the server environment.
- If the server crashes, relaunch Moshpit to restore the last checkpoint. The server starts queued messages in order using the saved native session ID when available. It skips the interrupted prompt and leaves any surviving child process alone.

| Harness | Transport | Resume state |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/headless) | `claude --print` with streaming JSON input and output | Session ID |
| [Codex](https://developers.openai.com/codex/app-server/) | `codex app-server` with JSON-RPC over stdio | Thread ID |
| [Pi](https://pi.dev/docs/latest/rpc) | `pi --mode rpc` with newline-delimited JSON | Native session file |
| [Omp](https://omp.sh/docs/rpc) | `omp --mode rpc-ui` with newline-delimited JSON | Native session file |
| [OpenCode](https://opencode.ai/docs/cli/acp/) | `opencode acp` over stdio | ACP session ID |
| [Hermes](https://github.com/NousResearch/hermes-agent/blob/main/apps/docs/content/en/user-guide/features/acp.md) | `hermes acp` over stdio | ACP session ID |
| [Antigravity](https://antigravity.google/docs/ide/extensions/acp/) | `agy acp` over stdio, falling back to `agy_acp_server` | ACP session ID |

New chats use the CLI and model shown in **Harness**. Moshpit loads available models from each CLI. Claude Code supplies versioned names and model IDs through its `initialize` response. Search by either in **[see all]**. New chats save the exact ID you choose. If Claude Code cannot report its models, Moshpit offers the Sonnet, Opus and Haiku aliases. If no models appear, check the CLI's setup and select **Retry**. Each turn starts a local CLI in the selected project or worktree.

The [Agent Client Protocol](https://agentclientprotocol.com/protocol/session-setup) (ACP) provides model choices inside a session. Discovery opens an empty session without a prompt or Moshpit tools. Moshpit deletes that temporary session when supported, otherwise it closes it if possible. Available thinking levels depend on the model.

## Harness updates

Press `u` in the chat list, conversation navigation or **New chat**. An **↑** beside a harness means an update is available, queued or installing. Select that harness to see the version or progress in the footer. Tap the footer to open **Harness updates** without losing your session settings.

The list shows only harnesses with pending updates. Press `r` to recheck. Use the arrows and `Enter` to review one update, or press `a` to review all updates Moshpit can install. Press `Enter` to confirm or `Esc` to go back. If a harness needs a manual upgrade, use its original installer.

Moshpit checks in the background about every six hours. It uses the Homebrew, npm or native release source for each installation. Updates run one at a time and wait until Moshpit finishes using that harness. Press `Enter` on a queued update to cancel it. New turns for a harness being updated wait until the installer finishes. Other harnesses stay available. Moshpit can only track work running through this server.

## Tool approvals

New chats on every harness start in **No approvals**, including child sessions created through MCP. Agents can run commands and edit files without asking you. Press `Shift+Tab` once before sending your first prompt to switch to **Ask**. Each press cycles the mode and shows it in the footer for five seconds. Each chat keeps its setting across terminals and restarts.

Type `/approval` and press `Enter` to see the available modes. A check mark shows the current choice. Tap a mode or use the arrow keys and `Enter` to apply it. Press `Esc` to cancel. You can also enter `/approval ask`, `/approval none` or, on Claude Code and Codex, `/approval auto`.

- **No approvals** uses Claude Code’s `bypassPermissions`, Codex’s `never` approval policy, Omp’s `--auto-approve` and Antigravity’s `--dangerously-skip-permissions`. Codex keeps its configured sandbox, so restricted actions can still fail. Moshpit accepts Pi and Omp extension confirmations and grants one-time tool requests from OpenCode, Hermes and Antigravity.
- **Ask** forwards the harness’s approval requests to you. Tools it already permits can run without a prompt. Omp keeps its configured [`tools.approvalMode`](https://github.com/can1357/oh-my-pi/blob/main/docs/approval-mode.md). With Omp’s default `yolo`, you may see no prompts at all.
- **Auto** is available for [Claude Code](https://code.claude.com/docs/en/permission-modes) and [Codex](https://developers.openai.com/codex/agent-approvals-security/). Their automatic reviewers can allow an eligible request, deny it or ask you.

During a run, both `Shift+Tab` and `/approval` set the mode for the next turn. For example, **Ask → Auto next** means the current turn still uses Ask. Changing modes leaves pending requests unanswered.

Moshpit previews the requested action, the agent’s reason and the working directory when available. For a long command, press `Ctrl+O` to inspect the full request. Scroll with the arrow keys, Page Up, Page Down or the mouse wheel. `Esc` returns to your draft without answering.

From either view, press `Ctrl+Y` to allow the action once or `Ctrl+N` to decline. Moshpit never applies a proposed rule for future commands.

## Agent questions

When an agent asks a structured question, open the chat marked `?`. The message input grows to fit the question and its choices. If they’re too long for the screen, you can scroll them separately from the conversation above. You can answer even in **No approvals** mode. If you’re already typing a message, Moshpit keeps your draft focused. Tap **Answer question** or press `Ctrl+O` to open the question.

- Tap a choice, press its number or use `↑` and `↓`. For multiple selections, toggle each choice with `Space` or a tap. Pick **Other** to write your own answer when available.
- Press `Enter` to send your answer or `Esc` to skip without answering. For a set of questions, `Enter` advances to the next question and sends all answers on the last one. `Esc` skips the entire set. Use **Back** or `Shift+Tab` to revise an earlier answer.
- Your draft returns when you answer or skip. Press `Tab` to switch chats without losing a partial answer. A pending question survives detaching until the harness withdraws it or the run ends. Partial answers stay in the current terminal. The first submitted response wins.

This works with [Claude Code questions](https://code.claude.com/docs/en/agent-sdk/user-input), [Codex user input](https://learn.chatgpt.com/docs/app-server), [Pi extension dialogs](https://docs.earendil.com/pi/latest/rpc-extension-ui), [Omp questions and forms](https://omp.sh/docs/rpc) and [ACP forms](https://agentclientprotocol.com/protocol/v1/elicitation). Questions written as ordinary chat text still take a normal reply. Moshpit declines fields marked secret and URL authentication requests. The harness may include your answers in its tool output.

## Rex alerts

Leave `pit` open in a Rex pane while you work elsewhere. Moshpit reports each top-level chat’s title and status to [Rex](https://www.superlogical.com/rex/docs/build/program-status). You get one completion per chat after queued prompts and delegated work finish. Failures report **Error**. Cancellations, child chats, successful `/loop` checks and old replies on reconnect stay quiet.

For macOS banners, open [Rex Settings → Notifications → Program Activity](https://www.superlogical.com/rex/docs/reference/mac-settings#program-activity) and enable **Show system notifications** for **Done** and **Error**. Switch to another app to test it. Clicking a notification opens the Rex tab. Alerts stop when you exit the Moshpit UI, even though the server keeps working.

On iPhone and iPad, check the chat list for unread replies. [Rex lists mobile push notifications as a planned feature](https://www.superlogical.com/rex/docs/build/program-status#in-rex).

Set `"rexNotifications": false` in `~/.moshpit/settings.json` and reopen `pit` to stop sending activity to Rex. Moshpit’s unread markers still work.

## Local history

Pinned chats stay in number order above Recent, even while generating a reply or waiting to be read.

Press `p` in the chat list to pin or unpin a chat. New pins go to the bottom of Pinned. Unpinning moves the selection to the next pin or the first chat already in Recent. Unpinning or deleting a chat renumbers the remaining pins in order across all terminals.

Each pin’s shortcut appears at the right edge of its row. Type `/2` and press `Enter` to open the second pin from the list or an empty composer. If you have a draft, press `Tab` first to keep it. The pin order persists across restarts.

In Recent, unread chats come first, followed by active top-level chats, running child chats and idle chats. Active chats sort by when the task started, so a parent keeps its place while it waits for child results and resumes work.

Idle chats in Recent sort by the time of their latest prompt. A new chat gets its first timestamp when you enter a nonblank draft. Editing that draft or reopening the app keeps it in place until you send a prompt.

Each sidebar row shows the harness icon and chat title. A dotted ring spins while the chat generates a reply. When a top-level chat finishes, the ring fills until you open the chat, or for about a second if you’re already reading it. A `?` marks a chat waiting for an answer. Child chats alert you only when they need your input or approval. Moshpit opens **New chat** when there are no saved chats to show.

Text fades at the top or bottom of the conversation when there’s more to scroll to. Long titles fade at the right edge of the sidebar. On terminals with fewer than 256 colors, titles use an ellipsis instead and the conversation stays at full brightness.

A blank chat is private to the terminal that opened it. Leave it empty and it disappears when you return to the list, start another session, or disconnect. Sending a prompt, keeping a nonblank draft, or pinning the chat saves it in history. Moshpit never removes a Git worktree when you leave a blank chat.

The server saves messages, tool activity, native resume state, drafts, pins, unread status, and layout in SQLite. It saves prompts before starting an agent, records native session identifiers as they arrive, checkpoints streamed text, and flushes on completion and shutdown.

The default database is `~/Library/Application Support/pit/pit.db` on macOS and `${XDG_CONFIG_HOME:-~/.config}/pit/pit.db` on Linux. Set `PIT_DATA_DIR` to override the directory. The first launch upgrades older databases, removes the bundled examples and canned replies, and keeps user prompts and drafts. Legacy Omp chats and chats for placeholder projects stay out of the sidebar.

Terminals narrower than 70 columns show the chat list or the conversation at full width. Tap a chat title or the padding above or below it to open the chat. Tap anywhere in the **← All chats** header or press `Tab` to return to the list. The button reads **← Chats** below 28 columns.

Tap **Exit** at the top right of the chat list to return to the terminal. The server and active agents keep running. Run `pit` to reconnect.

Prompts and replies render Markdown, including lists, tables and links. Code blocks show their original fences and language labels, with syntax highlighting for recognized languages. `Ctrl+K` copies only the code from the last block at or above your scroll position, preserving tabs and original line breaks.

In Rex, kitty and Ghostty, agent replies can show local Markdown images inline, such as `![Preview](screenshots/home.png)`. Relative paths start in the chat’s project or worktree. Absolute paths and local `file://` URLs also work. When Codex generates an image, Moshpit adds the saved file to the reply even if the agent only writes a caption. Keep that file available to see the preview when you reopen the chat.

Previews support PNG, JPEG, GIF and WebP files up to 20 MiB and 16 megapixels. Selecting a preview copies its path. Moshpit shows the description and path when the terminal or file can’t display a preview and never downloads remote images.

Drag across visible text in any pane or dialog, then press `Cmd+C` on Mac or `Ctrl+C` to copy. If your terminal handles `Cmd+C` itself, use `Ctrl+C`. Copying a wrapped paragraph preserves the spaces and line breaks in the message. Press `Esc` to clear the selection. The selected pane holds its place while replies stream.

The composer wraps text and grows as you type. Once your draft fills the pane, scroll back through it just like the chat history. Use `↑` and `↓` to move between lines. Only line breaks you enter or paste are sent with your message.

Click to place the cursor. Typing or pasting replaces selected draft text, and `Backspace` or `Delete` removes it.

Type `/copy` and press `Enter` to copy the latest agent reply in the current chat. It copies the original Markdown, including code fences and line breaks, even when you’ve scrolled up. If there’s no reply yet, your clipboard stays unchanged.

The footer briefly shows **Copied text**, **Copied code** or **Copied reply** when the local clipboard tool succeeds. In Rex, over SSH, or without a local tool, **Sent to terminal clipboard** means Moshpit asked the viewing terminal to copy the text using OSC 52. This requires clipboard writes to be enabled in the terminal.

## Composer attachments

In Rex, paste a screenshot with `Cmd+V` or drag an image into the composer. You can also paste an absolute image path or a local `file://` URL. Moshpit recognizes PNG, JPEG, GIF and WebP files up to 20 MiB each. Your terminal must send the paths as a bracketed paste. Only a paste made up entirely of image paths triggers image attachment.

Pastes over 10 lines or 1,000 characters become text cards. Shorter pastes and text you type stay inline. Text cards show a document icon and a line count, or a character count for single-line pastes. Image cards show a picture icon and the image dimensions. Each card has a matching marker such as `[Text #2]`. Click a card to move the cursor after its marker. Click `×` or press `Backspace` after the marker to remove it. Selecting and copying a complete text marker copies the full paste.

Press `Enter` to send. Moshpit expands text in place and sends images through the harness’s native image input. Choose a model that supports images. Drafts save pasted text and reference image files by path. Keep those files available until you send. If an image changes or disappears, Moshpit keeps the draft and asks you to paste the image again.

## Queues and live steering

While a chat is working, press **Enter** to queue a separate turn. For example, queue “Run the integration tests” while the agent finishes a fix. Each chat processes its queue in order, even when you detach. The activity line shows the count and a preview of the latest queued message. **Ctrl+X** in the composer removes that message. **Esc** cancels the active run and lets the next queued turn start.

Press **Alt+Enter** to correct the current run, for example “Use the existing parser in config.go.” Codex, Pi, Omp and Claude Code handle the input through their native interfaces. Answer any pending question or approval first. Moshpit adds the correction to the transcript when the harness confirms receipt. If confirmation fails, check the draft and the agent’s response before resending. Moshpit never automatically queues an unconfirmed correction.

OpenCode, Hermes and Antigravity support queued follow-ups over ACP. Press **Esc** to cancel a running turn.

## Session tools

Moshpit connects Claude Code, Codex, Pi, Omp, OpenCode, Hermes and Antigravity to its local MCP server automatically. Ask an agent to consult another chat in the same project, or to delegate a task to a new session using a different harness. For example, try “Ask the session that implemented the API which response fields changed and wait for its answer.”

When an agent creates a child session, it can end its turn and let the child work in the background. Moshpit shows **Waiting for child results** and resumes the parent with the result when it’s free, even with the UI closed. A result already collected by an explicit wait won’t start another turn. These follow-ups use the parent’s current model and permissions and can incur provider charges.

Press `Esc` in a waiting parent to stop automatic delivery and keep the children running. You can still open each child to check its work or cancel it. Messages to existing sessions use explicit waits.

Each agent can read prompts and replies from other saved conversations in the project. Unsent drafts stay private. Children share the current checkout unless you request a separate Git worktree. Each harness uses its own permissions and provider account.

Run `pit tools` to list the [available tools](mcp.md), or `pit tools schema send_message` to inspect one. These work from any terminal. During an active turn, the agent can also call the tools from its shell.

```sh
pit tools call whoami
pit tools call list_sessions
pit tools call read_session '{"session_id":12,"limit":3}'
```

The CLI and the `pit mcp` stdio bridge use the same session permissions. An ordinary terminal cannot act as the selected chat. See [CLI examples](mcp.md#command-line-tools) for JSON output and reading arguments from stdin.

## Controls

| Key | Action |
| --- | --- |
| `/` outside the composer | Search chat titles, projects, harnesses, models, and messages |
| `p` | Pin or unpin the selected chat |
| `/1`, `/2`, … then `Enter` | Open a pinned chat by number from the chat list or composer |
| `d` or `Delete` in the sidebar | Delete the selected chat. Press `y` to confirm or `Esc` to cancel. |
| `n` in the sidebar | Open **New chat** |
| `u` | Open harness updates |
| `N` in navigation, `n` in conversation navigation, or the unread count | Open unread chats |
| `Tab` | Return to the chat list without cancelling the current turn. From the list, focus the selected chat’s message input. |
| `Shift+Tab` in a chat | Cycle through No approvals, Ask and, for Claude Code and Codex, Auto. In the command or skill picker, move to the previous result. |
| `h` or left arrow in the conversation | Return to the chat list |
| `j`, `k`, or arrows | Select a chat |
| `Enter` | Open the selected chat and focus the composer |
| `[` and `]` | Resize the sidebar |
| Drag the gap between the outlined panes | Resize the sidebar. A line marks the edge while you drag. |
| Drag across text | Select text within a pane. `Cmd+C` or `Ctrl+C` copies it and `Esc` clears the selection. |
| Click a chat | Open it. Focus stays in the sidebar on wide screens and moves to the composer on narrow screens. |
| Scroll wheel or swipe | Scroll the conversation. On narrow screens, swipe the chat list to browse without changing the selected chat. |
| Click outside a dialog | Close it |
| `i` or `Enter` | Edit the composer |
| `→` at the end of the draft | Accept the visible suggested reply and keep editing |
| `/` at the start of a draft | Filter commands as you type. Move with `↑` or `↓`, insert with `Tab`, `Enter` or a click, or dismiss with `Esc`. Press `Enter` on a complete command to run it. |
| `$` in the composer | Find a skill. Move with `↑` or `↓`, insert with `Tab` or `Enter`, or dismiss with `Esc`. |
| `Enter` in the composer | Send the prompt or queue it if this chat is busy |
| `Alt+Enter` in the composer | Steer the current run |
| `Ctrl+X` in the composer | Remove the most recently queued message |
| `Shift+Enter` or `Ctrl+J` in the composer | Insert a new line at the cursor. Use `↑` and `↓` to move between lines. |
| `Esc` in the composer | Clear the draft and suggestion when idle. During a run or a wait for children, cancel the run or wait and keep the draft. |
| `Esc` in the conversation | Cancel the active turn or stop waiting for child results. |
| `Ctrl+O` during an approval | Review the full request. Press `Esc` to go back. |
| `Ctrl+Y` / `Ctrl+N` during an approval | Allow once or decline the tool request |
| `Ctrl+O` while writing a draft | Open a pending question |
| `Enter` / `Esc` in a question | Send the answer or skip the entire set |
| `/new`, then `Enter` | Open **New chat** |
| `/copy`, then `Enter` | Copy the latest agent reply as Markdown |
| `/chats`, then `Enter` | Focus the chat list and leave the current run going |
| `/model`, then `Enter` | Search the current harness’s models. Press `Enter` to select one for this chat’s next turn or `Esc` to keep the current model. |
| `/approval`, then `Enter` | View or change [tool approvals](#tool-approvals) for this chat. |
| `/fast`, then `Enter` | Toggle Fast mode and remember the choice for that harness (Claude or Codex). |
| `/usage`, then `Enter` | Show token counts, context usage and estimated cost for this chat when available |
| `/loop 5m Check CI`, then `Enter` | Run a prompt now and repeat it every five minutes |
| `/stop`, then `Enter` | Stop this chat’s loop and cancel its active turn |
| `Ctrl+K` | Copy the last code block at or above the visible conversation |
| `e` | Expand tool activity |
| `g` | Show the newest message |
| `?` | Show the keyboard controls |
| `Ctrl+C` | Clear the current draft, including attachments. With an empty composer, press twice within five seconds to exit. |
| `Ctrl+D` | Press twice within five seconds to exit and keep the draft. |
| `/exit` in the composer or `q` outside it | Detach this UI and keep the server and agents running |
| `/quit-all`, then `Enter` | Stop all runs, the server and every attached UI |

Deleting a chat stops its active run and removes the transcript, draft, and resume link from Moshpit. Project files, Git worktrees, and the agent CLI’s own history stay in place. Deleting the last chat brings back the welcome screen.

### Harness commands

Type `/` at the start of the composer. Moshpit lists its own commands first, then numbered shortcuts with their chat titles, then commands from the current harness with its icon. Type a prefix such as `/comp` in Claude Code and press `Tab` to fill in `/compact`. Add any arguments, then press `Enter` to send it.

Moshpit asks [Claude Code](https://code.claude.com/docs/en/agent-sdk/skills), [Pi](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc-commands.md#get_commands) or [Omp](https://omp.sh/docs/rpc) for commands in the chat’s working directory. The list is cached for one minute per chat. Codex’s app-server has no slash command catalog. Use `$` for Codex skills.

Moshpit commands take priority. A slash followed only by digits stays local even when the number is unused. Moshpit passes commands it doesn’t handle to the harness as written, even if they don’t appear in the menu.

Claude Code’s `/login` requires an interactive session. Run `claude auth login` in a separate terminal on the machine running Moshpit, then resend your message in the chat.

### Chat usage

Enter `/usage` to add a snapshot of the current or most recent turn and the chat total to the conversation. You can keep typing or scroll back to compare earlier reports. Moshpit handles the command locally, even during a run. It never sends the command or the report to the agent.

Input includes cache reads and writes. Output includes reasoning. Context shows how much of the model’s window the latest request used. Cost is the harness’s estimate for the chat. Moshpit saves reported figures with the chat. Earlier turns count only when the harness restores them or Moshpit already recorded them.

### Recurring checks

Use `/loop <interval> <prompt>` in any chat. The server runs the prompt immediately and repeats it in the same chat. Use an interval like `30s`, `5m` or `1h` (minimum `1s`). Each check uses the chat’s current model and can incur provider charges.

You can ask the agent to [delegate work](mcp.md) when a check finds a problem.

```text
/loop 5m Check CI. If a test fails, ask Codex to investigate and fix it. First check whether another session is already working on that failure.
```

The sidebar shows ↻ while a loop is active. If the chat is busy or waiting for your input, Moshpit skips that interval. You can send other messages between checks without changing the recurring prompt.

- `/stop` ends the loop, even between checks, and cancels any active turn in this chat. Other chats keep running. Use `Esc` to cancel just the current turn.
- `/exit` detaches the UI and leaves the loop running. The loop ends if the harness returns an error during a check, you delete the chat, or the server stops. Loops don’t resume after a server restart.

### Suggested replies

After a reply, the harness may suggest what to ask next. Moshpit shows the suggestion in muted text in the focused composer. Start typing a matching prefix to see just the remaining text. Press `→` at the end to fill it in, edit it, then press `Enter` to send. Inside a draft, `→` still moves the cursor. Typing something different hides the suggestion. `Esc` clears the draft and dismisses the suggestion for that turn. `Tab` returns to Chats and keeps the draft.

Until you accept a suggestion, it stays out of your draft and chat history. You can send a new prompt immediately, even while the harness is generating a suggestion.

Moshpit uses only native predictions for turns you start in the terminal. Native predictions can count toward provider usage.

- **Claude Code** can [skip the first turn, short conversations and prompts with a cold cache](https://code.claude.com/docs/en/interactive-mode#when-claude-code-skips-suggestions). Try a follow-up in the same chat. Leave the composer focused and empty after the answer. If Claude sends a prediction, the footer shows `→ Accept`.
- **Codex** support depends on its experimental `thread/prediction/request` API. Codex 0.179.0 advertises the method but returns “not implemented yet”.
- **Pi** has no equivalent in its [RPC interface](https://docs.earendil.com/pi/latest/rpc).

### Skills

Type `$` at the start of a word in the composer and filter by name. For example, type `$rev`, select `$review`, and press `Tab` to insert it. You can also click a result. After inserting a skill, keep writing or press `Enter` to send. You can reference several skills in one prompt.

Moshpit looks for `SKILL.md` files in the project or worktree and in your user directories on the server. It searches `.claude/skills`, `.codex/skills`, `.pi/skills`, `.omp/skills`, and the shared `.agents/skills` and `.agent/skills` directories up to the repository root. It also checks `.opencode/skills` and `.hermes/skills`. At home, the default locations include `~/.pi/agent/skills`, `~/.omp/agent/skills`, `~/.config/opencode/skills`, `~/.hermes/skills` and `~/.gemini/config/skills`. Each name appears once. The closest project directory wins, then the active harness within that directory.

Moshpit keeps `$name` in chat history. It uses native skill references when available and gives the agent the matching file path for skills from another tool. You can use Omp skills in any chat.

### New chat

When you have chats, **New chat** opens beside the chat list. Press `Tab` from the form or any of its pickers to return directly to the list without starting a chat. In the **Add project** path field, `Tab` completes the directory name. If you have no chats yet, `Tab` only works in that field.

Press `Esc` to go back one level. On narrow screens, tapping the header does the same. If you opened **New chat** with `/new`, backing out of the form returns you to that chat.

On a phone, tap a recent harness and model pair to select it. A check mark shows your choice. Tap **More** to change the harness, model, or thinking level. Tap anywhere on a setting’s row to see its options.

Tap **Project** to switch projects or **+ Add project** to browse folders. Swipe through longer lists or use **Prev** and **Next**. Tap a search field or path to type. A hardware keyboard can start typing immediately.

Rex on iOS can open the keyboard on any terminal tap. To keep it closed across all Rex terminals on that device, turn on [Settings → Keyboard → Open Keyboard Manually](https://www.superlogical.com/rex/docs/reference/ios-settings#keyboard). Tap Rex’s keyboard button to type.

Use `↑`, `↓` or the mouse wheel to move between fields. Press `Enter` or `Space` on **Project** to open **Choose project** in the same column. Use `↑` and `↓` to highlight a project. `Enter` selects it and returns to the form. `Esc` keeps the current project.

**Harness** shows your three most recent distinct harness and model pairs, newest first. Each uses the thinking level from its latest chat. Click a pair or use `←` and `→` to select it. Press `Enter` to move to the next available setting.

**Fast mode** appears above **Worktree** for Claude and Codex. Tap the row or press `Space` or `Enter` to toggle it. If the model doesn't support Fast, choose **More** and pick a compatible model. Both [Claude Fast mode](https://code.claude.com/docs/en/fast-mode) and [Codex Fast mode](https://developers.openai.com/codex/speed) can increase usage. Availability depends on your account.

Fast starts off for each harness. When you start a chat with a compatible model, Moshpit remembers your choice separately for Claude and Codex, even after a restart. Unchecking Fast requests standard speed even if your CLI defaults to Fast. Models without Fast use standard speed and leave your saved choice unchanged.

In a Claude or Codex chat, type `/fast` and press `Enter` to turn Fast on or off. The change takes effect on the next turn, including a queued prompt. The current run continues at its original speed. Each chat keeps its own setting. Using `/fast` also updates the default for that harness unless you're in a child chat.

The header shows **Fast** or `↯` on small screens. Use `/model` to choose a compatible model. Switching to a model without Fast returns the chat to standard speed.

Select **More** or press `+` to open **Moshpit / Harness**. Use `←` and `→` to change a selection. Press `Enter` to advance from **Harness** to **Model**, **Thinking**, then **Apply**. Press `Space` or click a row label to open the full list.

Installed harnesses come first. **↑** marks a [harness update](#harness-updates). Supported harnesses without an installed CLI appear in gray at the end. Selecting one shows which CLI is missing and disables **Apply**. Press `u` then `r` to refresh the list after installing or removing a CLI.

On wider screens, the **Model** row shows only names that fit. Select **[see all]** to search the full list, or start typing a model or provider name. `/` also opens search. Use `↑` and `↓` to move through matches and `Enter` to select one. `Ctrl+U` clears the search. `Esc` keeps the current model.

**Auto** leaves the CLI's thinking settings alone. Switching harnesses resets the level to **Auto**. Available levels depend on the CLI, and not every model supports every level.

Select **Apply** to return to the form. `Esc` discards the changes. Neither action changes your project or worktree.

In **Choose project**, select **+ Add project** or press `a`. Type or paste an existing directory. `Tab` completes the name and appends `/` for a unique match. For multiple matches, it completes the common prefix.

Use `↑` or `↓` to highlight a folder, then press `Enter` or `Tab` to open it and fill in the path. Clicking a folder does the same. Keep browsing or press `Enter` again to save and select the current directory. If no folder is highlighted, `Enter` saves and selects the path as typed.

Paths are read on the Moshpit server, including over SSH. `~` means the server user's home. Relative paths start in the directory where you launched this client.

Press `Enter` or `Space` on **Worktree** to toggle the checkbox. To create the session, click **Start** or press `Enter` with **Start** focused. `Esc` returns to your previous chat.

By default the agent runs in the project directory. With **Worktree** enabled, Moshpit picks a name like `silver-fox-a3f92c`, creates the branch `moshpit/silver-fox-a3f92c` at the project's `HEAD` and checks it out in `.<project>-worktrees/silver-fox-a3f92c`. If the directory or branch already exists, Moshpit picks another name. The worktree stays in place for future turns, even if the chat title changes.

## Development

To build from source, run `go install ./cmd/...` in the repository root. Update a source build with `git pull --ff-only && go install ./cmd/...` using the same `GOBIN`.

For development, install [Air](https://github.com/air-verse/air) on `PATH` and run the watcher.

```sh
./run.sh
```

Air rebuilds Moshpit when Go sources, module files, shell scripts or the embedded settings and color defaults change. On startup and after each successful build, `./run.sh` restarts both the server and the UI. **Restarting cancels active runs and disconnects all clients using the same data directory.** Use a separate `PIT_DATA_DIR` for development to keep your regular chats running.

Quit the UI to stop watching and leave the server running. To watch only the foreground server, run `./run.sh serve` and connect with `pit` in another terminal.

### Verify

`go test -race ./...` runs the local tests. `PIT_LIVE=1 go test ./internal/harness -run TestLiveHarness -count=1 -v` also sends two short prompts per CLI in temporary directories. It skips missing CLIs and uses your provider accounts. Sign in first. Provider charges may apply.
