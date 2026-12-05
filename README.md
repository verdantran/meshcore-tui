# meshcore-tui

[![Latest release](https://img.shields.io/github/v/release/verdantran/meshcore-tui)](https://github.com/verdantran/meshcore-tui/releases/latest)

A text-based app for talking over [MeshCore](https://meshcore.io) radios: group channels, direct messages, contacts, a live map of your radio network, a public traffic viewer, remote control for repeaters and room servers, and chess with the people you message. It connects to your radio over USB, Bluetooth or WiFi, runs in any terminal (including remotely over SSH or inside tmux), and installs as a single download.

meshcore-tui is an independent project. It isn't affiliated with, or endorsed by, the MeshCore project or its developers; it works with radios running MeshCore's companion software.

![Chats, the map and packets split in one view as traffic arrives, then finding #hilltop with ctrl+k and switching themes](docs/screenshots/demo.gif)

All screenshots and the recording here come from `--demo`, a built-in practice mode with pretend radios, so you can try the app without owning any hardware. They use the `ice` theme.

## Screens

**1 Chats.** Group channels and direct messages, with unread badges, delivery status (sending, heard repeating, delivered), hop counts, signal quality, and replies. Incoming direct messages and mentions pop up on screen and can play a sound or send a desktop notification; press `m` to mute a busy chat. To add a channel, select **+ add a channel** (or press `n`): type `#name` to join a public hashtag channel, `Public` to rejoin the default Public channel, or any other name with a secret code or shared link to join or create a private channel. Selecting a message that mentions a `#channel` you haven't joined offers `J` to join it straight away. `shift+↑`/`shift+↓` (or `K`/`J`) moves the selected channel up or down the list, and your order is saved. Spam filters hide or dim unwanted channel messages by sender or wording: press `F` to manage them, or select a message and press `h` to hide its sender ([more](docs/configuration.md#spam-filters)). You can also sign channel messages so impostors using someone else's name stand out — this is experimental and explained in [docs/signing.md](docs/signing.md).

![Chats](docs/screenshots/chats.png)

**Chess over the mesh.** Press `c` inside a direct chat to play chess with that person. The board can sit beside your chat or fill the screen on its own, and you can move pieces with the arrow keys, the mouse, or by typing a move. Each move goes out as one short text message with a normal delivery receipt, and a built-in check spots if your two boards ever get out of sync (one key sends your board to fix it). It uses the same message format as [meshcore-companion](https://github.com/edleeman17/meshcore-companion) by [edleeman17](https://github.com/edleeman17), so it's designed to play against that app too (though that hasn't been tested yet). In `--demo`, the pretend contacts play back. See [docs/chess.md](docs/chess.md) for all keys and details.

![A game of chess with Dan beside your conversation](docs/screenshots/chess.png)

**2 Contacts.** Everyone your radio knows, with sorting, filtering, and details for each radio: its identity key, map location, saved route, and how it was last heard. From here you can start a chat, test a route step by step, search for a fresh route, choose repeaters by hand, trust a signing key, share a contact as a QR code or link, or import one. After a trip, press `H` to show contacts you haven't heard from lately, `*` to mark them all (skipping favourites), and `x` to remove them all at once.

![Contacts](docs/screenshots/contacts.png)

**3 Map.** Radios placed at their locations, plus the paths messages took hop by hop. Public traffic animates across the map as it arrives and the busiest links stay highlighted. Press `f` to focus on one busy radio's connections at a time, or `space` to open the Show menu and hide clutter. A world map is built in and works offline; press `d` to download a detailed street map for your area from OpenFreeMap.

![Map](docs/screenshots/map.png)

**4 Packets.** A live view of public radio traffic your radio picks up, broken down into route, type, hops, path, signal quality, and repeat count. Pick any packet to inspect its parts and highlight the matching raw data. Only public announcements and open channels (`Public` and `#hashtag` channels) appear here — direct messages and private channels are only counted, never shown.

![Packets](docs/screenshots/packets.png)

**5 Admin.** Sign in to repeaters and room servers over the air to check status, view health charts over time, edit settings, inspect neighbours, manage access, configure regions, read sensors, check logs, or run commands with autocomplete ([full command list](docs/console.md)). A fleet overview and watch list let you monitor several nodes at once. Plugging a repeater straight into USB with `--repeater` opens its management screens directly.

**6 Device.** Change your own radio's settings and [back it up](docs/backup.md) to a file you can restore later, picking exactly what to include: name and location, regional radio presets, transmit power, tuning, what data you share, Bluetooth pairing PIN, clock sync, private key export/import, reboot, and factory reset. Changes save to the radio straight away. On companion firmware v1.18.0 and newer, supported boards include a **Receive signal booster** toggle, and pressing `c` (or `:radio console`) opens an advanced command prompt with autocomplete — see [docs/console.md](docs/console.md) for the full list. Radio frequency, bandwidth, transmit power, and airtime limits are regulated in most countries, so check your local rules before changing them.

**7 Stats.** Live counters and mini charts for your radio (uptime, battery, background noise, airtime, and packets) alongside an overview of the surrounding network: busiest repeaters, hop counts, signal clarity, and active channels.

![Stats](docs/screenshots/stats.png)

### Viewing several screens at once

You can split the window to watch several screens side by side or stacked: press `ctrl+w` then `v` (split right) or `s` (split down), use arrow keys to move between panes, and press `ctrl+w q` to close one. Every pane stays live, so you can chat while watching messages travel across the map. Your layout is remembered next time you open the app.

![Chats above, with the map and packets below](docs/screenshots/panes.png)

## Install

### Download a ready-to-run app

Each [release](https://github.com/verdantran/meshcore-tui/releases/latest) includes a ready-to-run file for every operating system, with nothing else to install:

| Computer | File |
|---|---|
| macOS (Apple Silicon — M1/M2/M3/M4) | `meshcore-tui_macos_arm64.tar.gz` |
| macOS (Intel) | `meshcore-tui_macos_amd64.tar.gz` |
| Linux (64-bit PC / x86-64) | `meshcore-tui_linux_amd64.tar.gz` |
| Linux (64-bit ARM — Raspberry Pi 3 and newer on 64-bit OS) | `meshcore-tui_linux_arm64.tar.gz` |
| Linux (32-bit ARM — Raspberry Pi OS 32-bit) | `meshcore-tui_linux_armv7.tar.gz` |
| Windows (64-bit PC / x86-64) | `meshcore-tui_windows_amd64.zip` |
| Windows (ARM) | `meshcore-tui_windows_arm64.zip` |

On macOS or Linux, you can download and install in two commands (replace the filename with the one for your computer):

```sh
curl -fsSL https://github.com/verdantran/meshcore-tui/releases/latest/download/meshcore-tui_linux_amd64.tar.gz | tar -xz
sudo install meshcore-tui/meshcore-tui /usr/local/bin/
```

That always downloads the newest release; to grab a specific version, replace `releases/latest/download/…` with `releases/download/v0.1.0/…`. To install without `sudo`, copy it to `~/.local/bin` instead of `/usr/local/bin`. On Windows, unzip the file and run `meshcore-tui.exe` from **Windows Terminal**.

To double-check a download before unpacking it, save both the archive and `SHA256SUMS` from the release page into the same folder and run `shasum -a 256 -c SHA256SUMS --ignore-missing`.

Because these downloads aren't digitally signed, your operating system may warn you the first time you run the app:
- **macOS:** If you downloaded via a web browser and macOS says the app can't be opened, run `xattr -d com.apple.quarantine meshcore-tui` once in Terminal.
- **Windows:** If SmartScreen warns you, click **More info**, then **Run anyway**.

**macOS Bluetooth prompt:** The first time you open the app on a Mac, macOS asks for Bluetooth permission even if you only use USB or WiFi. Denying it simply disables Bluetooth radios — USB and WiFi still work, and you can change your mind later in **System Settings → Privacy & Security → Bluetooth**.

**Linux USB permissions:** If a USB radio says "permission denied", add your user to the serial-port group (`dialout` on most distros, or `uucp` on Arch) with `sudo usermod -aG dialout $USER`, then log out and back in.

### Build from source

You'll need Go 1.26.10 or later. On macOS, building uses Xcode Command Line Tools for USB port discovery and Bluetooth.

```sh
go install github.com/verdantran/meshcore-tui/cmd/meshcore-tui@latest
```

Or clone and build it yourself:

```sh
git clone https://github.com/verdantran/meshcore-tui
cd meshcore-tui
go build -trimpath -o meshcore-tui ./cmd/meshcore-tui
```

`-trimpath` keeps your local folder paths out of the built file. Linux and Windows builds are self-contained and can be cross-compiled from any machine with `CGO_ENABLED=0 GOOS=linux go build -trimpath ./cmd/meshcore-tui`.

Run `meshcore-tui --version` to see which release or commit your copy was built from; inside the app it also appears under the logo, in the help title, and via `:version`.

## Connecting

Run `meshcore-tui` with no options to open the connect screen. Your saved radios appear at the top, followed by plugged-in USB devices. Press `b` to scan for Bluetooth radios, or pick TCP to enter the IP address of a WiFi radio. Radios are remembered once you connect, and you can press `a` to connect to one automatically on startup.

Each radio can only talk to one app at a time, so a second `meshcore-tui` window can't share a radio that's already connected. To watch several screens at once, split the window with `ctrl+w` (or run the app inside tmux and attach from multiple terminals).

You can also skip the connect screen and connect straight away:

```sh
meshcore-tui --serial /dev/cu.usbmodem1101    # USB (or /dev/ttyACM0 on Linux, COM3 on Windows)
meshcore-tui --ble AA:BB:CC:DD:EE:FF          # Bluetooth (use the address shown by the scan)
meshcore-tui --tcp 192.168.1.40               # WiFi (uses port 5000 by default)
meshcore-tui --serial /dev/ttyUSB0 --repeater # Manage a repeater plugged in over USB
meshcore-tui --demo                           # Try the app with pretend radios
```

Note that Heltec V4 radios use separate firmware builds for USB, Bluetooth, and WiFi — if a connection fails in a way that points to the wrong build, the app will let you know.

**Bluetooth pairing:** Your radio must be paired with your computer before the app can control it, using the 6-digit PIN shown on the radio's screen (or `123456` if it has no screen, unless you've changed it). On Linux, pair once with `bluetoothctl` first; on Windows, pair once in **Windows Settings (Win+I) → Bluetooth & devices → Add device**.

## Getting around

| Key | What it does |
|---|---|
| `1`–`7` | Switch screens (`tab` and `shift+tab` work too) |
| `↑` `↓` or `j` `k`, `g` `G` | Move through lists, or jump to the top / bottom |
| `enter`, `esc` | Open or act on the selected item, or go back one step |
| `/` | Filter the current screen |
| `:` or `ctrl+k` | Quick jump & command bar — type any screen, chat, contact, repeater, command, or theme and press `enter` (e.g. `:msg Bob hello`, `:trace Dundry`, `:mute 8h`) |
| `ctrl+f` | Search across all message history |
| `ctrl+w` then `v` or `s` | Split the window side by side or stacked |
| `T` | Switch colour theme |
| `v` | Switch animation level (full, reduced, off) |
| `?` | Show every shortcut for the current screen |
| `q` | Quit |

Shortcut letters stay consistent across screens: `y` copies, `e` shares, `x` removes (after asking), `u` refreshes, `n` adds, `o` sorts, `F` filters, `M` shows a route on the map, and `L` signs in or out. Anything that deletes data or changes another radio asks for confirmation (`y`), and risky actions like rebooting or replacing a radio's identity ask you to type a confirmation word.

The mouse works too: click a screen name to open it, click a pane to focus it, and use the scroll wheel to scroll.

You can customise almost any shortcut in `keys.toml` (except `ctrl+c` and typing inside text boxes); see [Configuration](docs/configuration.md#keys).

## Appearance & themes

The default theme is `neon`, with twelve others included: `dusk`, `vapor`, `ice`, `midnight`, `ember`, `amber`, `toxic`, `phosphor`, `light`, `paper`, `high-contrast`, and `mono` (chosen automatically if `NO_COLOR` is set). Pick one with `--theme`, in your config file, or press `T` at any time.

Every theme uses the same palette structure, so every screen stays clear and readable in all of them:

<img src="docs/themes/neon.svg" alt="neon" width="716">
<img src="docs/themes/dusk.svg" alt="dusk" width="716">
<img src="docs/themes/vapor.svg" alt="vapor" width="716">
<img src="docs/themes/ice.svg" alt="ice" width="716">
<img src="docs/themes/midnight.svg" alt="midnight" width="716">
<img src="docs/themes/ember.svg" alt="ember" width="716">
<img src="docs/themes/amber.svg" alt="amber" width="716">
<img src="docs/themes/toxic.svg" alt="toxic" width="716">
<img src="docs/themes/phosphor.svg" alt="phosphor" width="716">
<img src="docs/themes/light.svg" alt="light" width="716">
<img src="docs/themes/paper.svg" alt="paper" width="716">
<img src="docs/themes/high-contrast.svg" alt="high-contrast" width="716">
<img src="docs/themes/mono.svg" alt="mono" width="716">

(`go run ./scripts/swatches` regenerates these swatches from the themes.)

The app animates incoming radio activity. Animations automatically drop to `reduced` over remote SSH or mosh sessions (including tmux over SSH), and `--motion off` turns them off completely. For older terminals that can't draw braille maps or box borders, `--ascii` switches everything to plain characters while keeping colours.

Modern colour terminals look best — Ghostty, iTerm2, kitty, WezTerm, Alacritty, and Windows Terminal all work well. On Windows, use **Windows Terminal** rather than the legacy Command Prompt window, which can't display map dots or some icons.

## Configuration

Settings live in `~/.config/meshcore-tui/config.toml`, and saved data (message history, contacts, watched repeater history, downloaded street maps, and exports) lives in `~/.local/share/meshcore-tui/`, readable only by your user account. On Windows, they live in `%APPDATA%\meshcore-tui\` and `%LOCALAPPDATA%\meshcore-tui\`. Repeater passwords are stored in your system keychain (or in `passwords.json` beside the config file on headless servers), and are only sent automatically to a radio that has proved its identity. See [docs/privacy.md](docs/privacy.md) for full details on what's stored and for how long.

You don't need to create a config file — everything works out of the box with sensible defaults. [docs/configuration.md](docs/configuration.md) explains every option.

## Built with AI

Nearly all of meshcore-tui was written with Claude, Anthropic's AI model. It's had security and performance reviews, but not an independent audit, so do your own due diligence before relying on it; [AI_DISCLOSURE.md](AI_DISCLOSURE.md) explains what was checked and what wasn't.

## Thanks

meshcore-tui builds on [meshcore-go](https://github.com/OwlShack/meshcore-go), OwlShack's Go library for MeshCore, which handles the radio protocol, packet decoding, and encryption. Without that careful work, this app wouldn't exist. Thank you.

Chess over the mesh comes from [edleeman17](https://github.com/edleeman17)'s [meshcore-companion](https://github.com/edleeman17/meshcore-companion) — this app follows its message format so the two apps can play each other. Thank you, edleeman17.

Thanks also to the [MeshCore](https://github.com/meshcore-dev/MeshCore) project and everyone running radios on the mesh.

## Licence

MIT; see [LICENSE](LICENSE). Built with [meshcore-go](https://github.com/OwlShack/meshcore-go) and [Charm](https://charm.land)'s Bubble Tea and Lip Gloss. [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) lists third-party licences and map credits: Natural Earth for the built-in world map, and OpenFreeMap, OpenMapTiles, and OpenStreetMap for downloaded street maps.
