# Backing up a radio

A backup saves your radio's settings, channels, and contacts to a file so you can put them back after a factory reset or copy your setup onto a new radio.

## Making a backup

On the **Device** screen (`6`), select **Back up this radio** (or run `:radio backup` from anywhere). You'll see a checklist of everything you can include:

| Part | What's inside |
|---|---|
| Name and location | Your radio's name and the location it announces |
| Radio settings | Frequency, bandwidth, spreading factor, coding rate, transmit power, and tuning |
| Options | Sharing settings, auto-add rules, hop ID size, extra delivery receipts, and default broadcast region |
| Bluetooth PIN | Your 6-digit Bluetooth pairing PIN |
| Channels | Every channel and its secret code |
| Contacts | Every saved contact and its route |
| Private key | Your radio's secret identity key |

Press `space` to tick or untick an item, `a` to toggle everything except the private key, and `enter` to save. Everything except the private key starts ticked; the private key is only included if you explicitly tick it and confirm with `y`.

The backup is saved to your exports folder (`~/.local/share/meshcore-tui/exports` on macOS and Linux, `%LOCALAPPDATA%\meshcore-tui\exports` on Windows), named after your radio and the date/time (for example `radio-meshcore-k4-2026-10-23-091500.json`). It's saved as readable plain text (JSON) with permissions restricted to your account.

## Keep backup files safe

- **If you include the private key, the file is your radio's identity.** Anyone with it can read your direct messages and send messages as you. Only include the key when moving your identity to a new radio, store the file somewhere private, and delete it once you're done.
- **Channel secrets are included too**, so anyone with the file can read your private channels.

## Restoring a backup

On the **Device** screen (`6`), select **Restore a backup** (or run `:radio restore`, optionally followed by a file path). The newest backup in your exports folder is filled in automatically; pasting a different path replaces it (quoted paths copied with Windows Explorer's **Copy as path** work as well).

Nothing changes on your radio until you pick what to restore. The checklist shows each section in the file and what will happen (for example `2 to add, 3 already here` for channels). The private key always starts unticked, even if the file contains it. Type `restore` when asked to apply your choices.

- **Existing channels and contacts are never overwritten.** Only missing ones are added, with new channels placed into free slots.
- **Misleading channels are skipped**, and the screen explains why (for example a `#hashtag` channel whose secret doesn't match its name, or a private channel with an easily guessable secret).
- **Changing radio settings means you'll only hear radios using the same settings**, just like editing them by hand.
- **Restoring a private key replaces the radio's identity.** Other radios will see it as the restored identity, and the radio's previous key is lost unless backed up. The app clears the old saved trust key so it won't flag the radio as unfamiliar when it reconnects — on USB (or if a Bluetooth radio reconnects before you quit) the new key is trusted automatically; if you quit before a Bluetooth radio reconnects, run `:radio trust` once on next connect.

Each chosen section is sent to the radio in order, with the private key last. If one step fails, the rest still continue and the log notes what failed.

Every value in a backup file is checked before anything is sent to your radio — if a file isn't a valid backup or contains out-of-range settings, it's refused safely.
