# Configuration

Everything works out of the box with sensible defaults, so you don't need to create a config file. When you save a radio, split panes, or change settings in the app, `meshcore-tui` writes `config.toml` automatically (note that rewriting the file removes any hand-written `#` comments).

## Where files are stored

| What | macOS and Linux | Windows |
|---|---|---|
| Settings (`config.toml`, `keys.toml`) | `~/.config/meshcore-tui/` | `%APPDATA%\meshcore-tui\` |
| Saved data (message history, contacts, watched repeater history, street map, exports) | `~/.local/share/meshcore-tui/` | `%LOCALAPPDATA%\meshcore-tui\` |

You can override these locations with `XDG_CONFIG_HOME` and `XDG_DATA_HOME`, or pass `--config` to point to a specific config file.

Repeater and room-server passwords are stored in your system keychain (Keychain on macOS, Secret Service on Linux, Credential Manager on Windows) — never inside `config.toml`. On systems without a keychain (like a headless Linux server), they're saved in `passwords.json` beside the config file, readable only by your account.

## config.toml

Every setting with its default value:

```toml
[connection]
auto_connect = ""          # Name of a saved radio to connect to automatically on startup

[messages]
dm_retries = 3             # How many tries to deliver a direct message before marking it failed
flood_fallback = true      # On the final try, forget the saved route and broadcast to find a new one
sign_channel_ids = []      # Channels where your messages are signed; toggle with S in Chats (see signing.md)
signing_key_file = ""      # Optional protected (v2) signing key file; prompts for your passphrase (see signing.md)
channel_order = []         # Custom order of channels in Chats; change with shift+↑↓ (or K / J)
keep_days = 0              # Automatically delete messages older than this many days (0 keeps everything)

[notifications]
events = ["dm", "mention"] # What triggers alerts: direct messages and channel mentions
bell = true                # Play the terminal bell sound
desktop = "auto"           # auto | terminal | os | bell | off
show = "message"           # What to show on desktop/lock-screen alerts: message | sender | nothing
max_per_minute = 6         # Max desktop alerts per minute; extras combine into one summary (0 = no limit)

[admin]
status_poll_s = 60         # Seconds between automatic status refreshes on an open node
fleet_poll_spacing_s = 20  # Seconds to wait between nodes when checking your whole fleet
battery_alert_v = 3.5      # Low-battery warning threshold (equivalent Li-ion voltage)
stale_after_h = 24         # Flag a node if it hasn't announced itself for this many hours
watch = []                 # Public keys of nodes being monitored in the background (toggle with w in Admin)
watch_poll_m = 10          # Minutes between background checks over the air
watch_local_s = 60         # Seconds between background checks for a repeater on USB

[batteries]                # Battery type per radio (by public key) for accurate charge %; defaults to li-ion
# "A3CE…" = "lifepo4"      # li-ion | lipo | lifepo4 | none (plugged-in / wired, never warns)

[locations]                # Custom map locations set by hand (l on Contacts), by public key
# "5F12…" = [51.41, -2.68]

[ui]
theme = "neon"             # neon | dusk | vapor | ice | midnight | ember | amber | toxic | phosphor | light | paper | high-contrast | mono
motion = ""                # full | reduced | off (blank = full locally, reduced over SSH)
packet_ticker = true       # Show the scrolling raw data strip below the log
beacon = true              # Show pulsing rings around your position on the map (full motion only)
mouse = true               # Click screens and panes; set false to let your terminal select text normally
layout = ""                # Saved split-pane layout, e.g. "right 50 (*chats, packets)" (* = active pane)
ascii = false              # Use plain ASCII characters instead of map dots and box lines
flags = "auto"             # auto | emoji | letters — how country flags like 🇫🇷 are displayed
chess_layout = "both"      # "both" shows chat beside the chess board; "board" shows board only (toggle with L)
```

Over SSH or mosh, animations start in `reduced` mode (including inside tmux sessions attached over SSH). If screens flicker inside tmux and your terminal supports synchronized output (iTerm2, kitty, WezTerm, Ghostty, foot, or Windows Terminal), add `set -as terminal-features ',xterm*:sync'` (matching your `TERM`) to your tmux config and reattach.

Some terminals display country flags like 🇫🇷 as narrow symbols, which can misalign rows. Setting `flags = "letters"` draws them as two-letter codes (`FR`), while `"emoji"` always draws flag emoji. In `"auto"` mode, the app checks what your terminal supports at startup (and falls back to letters inside tmux unless tmux reports Ghostty, kitty, WezTerm, or iTerm2). This only changes how flags look on screen — actual names and messages aren't altered.

Saved radios appear as `[[devices]]` entries in `config.toml`; it's easiest to manage them from the connect screen.

### Message history

`keep_days` controls how many days of chat history to keep across all radios. Older messages are removed when you connect and once a day while running (messages still waiting to be delivered are never deleted). The default `0` keeps everything forever. You can also run `:history keep 365` or `:history keep all` inside the app — if it would delete any messages, it tells you how many and asks first.

### Spam filters

Spam filters let you hide or dim unwanted channel messages by matching words, phrases, or sender names. Plain text works as-is, and regular expressions ([Go's syntax](https://pkg.go.dev/regexp/syntax)) are also supported if you want more flexible matching. A filtered message is still saved, but it stays out of unread counts, notifications, and mentions, and the channel header shows how many were filtered (`3 filtered`). Direct messages and your own messages are never filtered.

**To manage them, press `F` in Chats** (or run `:filter`). The Spam filters panel lists every rule, with these shortcuts:

| Key | Does |
|---|---|
| `n` | add a rule |
| `e` or `enter` | edit the selected rule |
| `space` | switch the selected rule on or off |
| `d` | switch between hiding and dimming |
| `x` | remove it (asks first) |
| `s` | show hidden messages in the open channel (faded and marked `filtered`), or hide them again |

Adding or editing a rule opens a form inside the panel. `tab` moves between its three fields:

- **Match**: what to check — `sender` (the sender's name), `text` (the message wording), or `line` (both name and message as `name: text`). Use `←` `→` to switch.
- **Pattern**: the word, phrase, or pattern to match (put `(?i)` at the start to ignore capital letters).
- **Then**: `hide` (leave out of chat, no alerts) or `dim` (keep faded in chat, no alerts).

Below the fields, the form tells you if the pattern is valid and how many recent messages in the open channel it would catch. Press `enter` to save, or `esc` to go back to the list.

**To add a rule from a message,** select a channel message (`→`) and press `h` to hide its sender, or `H` to hide similar messages. The form opens pre-filled so you can tweak the rule before saving. In `--demo`, Spam bot posts on Public from time to time so you can try this out.

You can also manage filters from the `:` command bar: `:filter add text (?i)buy now` hides messages containing "buy now" (ignoring capitals); `sender` matches the name instead, and `line` (the default) matches `name: text`. `:filter dim …` dims instead of hiding, and `:filter edit 2 …`, `:filter on 2`, `:filter off 2`, and `:filter remove 2` update rule 2.

On the command line, multiple spaces collapse into one space in the pattern, so match spaces with `\s` or `\s+` if needed. Rules are saved in `config.toml`, where you can also limit a rule to specific channels:

```toml
[[messages.filters]]
pattern = "(?i)buy now"
match = "text"                 # sender | text | line (the default)

[[messages.filters]]
pattern = "^Spam bot$"
match = "sender"
channels = ["Public"]          # omit for every channel
action = "dim"                 # hide (the default) | dim
off = false
```

Because anyone can change their display name, filtering by sender name works well for a stuck or noisy node, while filtering by message wording works better against someone who keeps changing names. Invisible characters are stripped from names before matching, so they can't be used to slip past a filter.

### Desktop notifications

`desktop = "auto"` picks the best alert method for your setup:

- **terminal**: Uses your terminal's built-in alert support (works in Ghostty, iTerm2, WezTerm, and kitty, and is the only method that reaches your desktop over SSH).
- **os**: Uses native system notifications (`osascript` on macOS, `notify-send` on Linux, PowerShell toast on Windows).
- **bell**: Plays the terminal bell sound only.
- **off**: Turns off external alerts (in-app popups still show).

`max_per_minute` prevents a busy channel from flooding you with alerts: past the limit, popups still appear inside the app, and extra desktop alerts are grouped into a single "N more messages" summary once a minute passes.

Muting a conversation keeps saving messages and unread counts, but silences all alerts (including mentions). Press `m` in **Chats** to mute or unmute the open chat, or run `:mute 8h`, `:mute #bristol`, or `:unmute Bob`. Mutes are saved in `config.toml`:

```toml
[[notifications.muted]]
channel = "#bristol"
until = 2026-10-20T08:00:00Z   # omit to stay muted until you unmute it

[[notifications.muted]]
contact = "3AAA01…"            # contact's public key
```

`show` controls how much appears in desktop/lock-screen alerts: `message` shows sender and text, `sender` shows only who wrote, and `nothing` shows only that a new message arrived. In-app popups always show the full message. Run `:notify show sender` to change it on the fly.

## Keys

Create a `keys.toml` file beside `config.toml` to customise keyboard shortcuts. Each line maps a key you want to press to the default key whose action it should perform. Place rules under `[all]`, a screen name (`connect`, `chats`, `contacts`, `map`, `packets`, `admin`, `device`, or `stats`), or a specific view:

| Section | Where it applies |
|---|---|
| `[chats.reading]` | While selecting a message in Chats |
| `[contacts.heard]` | The list of nearby unsaved radios |
| `[map.path]` | Viewing a single route on the Map |
| `[admin.list]` | The repeater/room list in Admin |
| `[admin.status]`, `[admin.health]`, `[admin.settings]`, `[admin.neighbours]`, `[admin.access]`, `[admin.regions]`, `[admin.telemetry]`, `[admin.log]` | That tab of an open node in Admin |
| `[panes]` | The key pressed after `ctrl+w` |

More specific sections take priority over screen sections, which take priority over `[all]`. Setting a key to `""` disables it in that section.

```toml
[all]
"ctrl+n" = "down"
"ctrl+p" = "up"

[map]
w = "up"
a = "left"
s = "down"
"ctrl+d" = "d"  # move street-map download to ctrl+d
d = "right"
f = ""          # disable focusing a busy radio's links

[admin.settings]
z = "x"         # press z to discard an edit here

[panes]
b = "s"         # ctrl+w b splits downward
```

Key names follow Bubble Tea's naming (`w`, `ctrl+n`, `alt+left`, `f5`). Keys typed inside text boxes always insert text normally, and `ctrl+c` always quits. Press `?` on any screen to see your active custom bindings.

## Command-line flags

Flags override your config file for that session.

| Flag | What it does |
|---|---|
| `--serial PATH` | Connect to a radio plugged into USB |
| `--ble ADDRESS` | Connect to a Bluetooth radio |
| `--tcp HOST[:PORT]` | Connect to a WiFi radio (port 5000 by default) |
| `--repeater` | With `--serial` or `--demo`, manage a repeater directly over USB |
| `--demo` | Try the app with pretend radios |
| `--theme NAME` | Start with a specific colour theme |
| `--motion full\|reduced\|off` | Set animation level |
| `--ascii` | Draw using plain characters instead of map dots and box lines |
| `--config PATH` | Use a different config file |

Setting the `NO_COLOR` environment variable switches to the `mono` theme automatically.
