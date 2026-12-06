# Privacy

`meshcore-tui` keeps all of its data on your computer and never sends anything over the internet unless you explicitly ask it to. Here's a complete breakdown.

## What's saved on your computer

| What | Where | How long it's kept |
|---|---|---|
| Chat history (channels, direct messages, and signal details) | `meshcore-tui.db` in your data folder | Forever unless you set `keep_days` (`:history keep <days>`); leaving a channel deletes its history, while removing a contact keeps their messages |
| Contacts and channels from your radio | `meshcore-tui.db` | Refreshed every time you connect |
| Trusted signing keys (names you've trusted) | `meshcore-tui.db` | Until you untrust them |
| Health history for watched repeaters and rooms | `meshcore-tui.db` | 90 days |
| App settings, saved radios, and custom map locations | `config.toml` | Until you change them |
| Saved repeater and room-server passwords | Your system keychain (or `passwords.json` beside `config.toml` if there is no keychain) | Until you forget them (`x` in Admin) |
| Downloaded street map for your area | `maps` inside your data folder | Until you run `:map remove` |
| Message exports and radio backups | `exports` inside your data folder | Until you delete the files (backups can include channel secrets and, if ticked, your radio's private key — see [backup.md](backup.md)) |

Your data folder is `~/.local/share/meshcore-tui/` on macOS and Linux, or `%LOCALAPPDATA%\meshcore-tui\` on Windows; settings live in `~/.config/meshcore-tui/` or `%APPDATA%\meshcore-tui\`. On macOS and Linux, both folders and their files are readable only by your user account, and the app refuses to write private files into a shared or world-writable folder. On Windows, they inherit your user profile permissions.

Files aren't encrypted separately from your computer's own disk encryption, so anyone who can read files in your user account can read your history. Exports are plain text or JSON.

## What leaves your computer

- **To your radio:** Messages you send, settings you change, and repeater/room passwords when you sign in. Saved passwords are only sent automatically once your radio proves its identity, and never without asking over WiFi. USB radios are trusted and pinned on first connect; a new Bluetooth radio needs `:radio trust` (or **This radio** on the Device screen) once before saved passwords are sent automatically.
- **Over WiFi:** The connection between your computer and a WiFi radio isn't encrypted, so anyone on the same WiFi network could read or alter traffic — including channel secrets and passwords. USB and Bluetooth don't have this issue.
- **Over Bluetooth:** Once paired, Bluetooth traffic is encrypted, and MeshCore's companion software refuses commands from unpaired computers. Even if a radio's PIN is set to `0`, it still requires pairing with a PIN (shown on its screen, or `123456` if it has no screen). Once you trust a Bluetooth radio with `:radio trust`, saved passwords are sent over Bluetooth just as over USB. (This relies on the radio's firmware enforcing pairing.) Pair in a private place when possible, as older Bluetooth pairing methods can be captured if someone is actively recording nearby.
- **Street maps:** Only downloaded from OpenFreeMap when you press `d` on the Map screen (or run `:map update`).

There are no user accounts, analytics, crash reports, or automatic update checks.

## Notifications

Desktop alerts for direct messages and mentions can appear on a locked screen. You can control how much text appears (`message`, `sender`, or `nothing`) with `show` under `[notifications]` or `:notify show` — see [Desktop notifications](configuration.md#desktop-notifications).

## Clipboard

Copying a private key or channel share link places it on your system clipboard (note that clipboard history tools may record it). The app clears the clipboard automatically after 30 seconds if you haven't copied anything else in the meantime.
