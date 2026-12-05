# Console commands

<!-- Written by go run ./scripts/consoledoc from internal/console and internal/admin/settings.toml; edit those, not this. -->

Two consoles take commands as you'd type them on a radio's serial console:

- **Your own radio:** `c` on the Device screen, or `:radio console`. It needs companion firmware v1.18.0 or newer.
- **A repeater or room server:** the Console pane on the Admin screen, once you're logged in as admin, or a repeater on USB with `--repeater`.

As you type, the rest of a command shows dimmed after the cursor, and `tab` adds it. When several commands match, they're listed under the prompt, and `tab` and `shift+tab` step through them. Once a command is complete, the line underneath says what it does, and what it takes shows after the cursor. Suggestions come only from these lists, never from what you've typed before; `↑` and `↓` go through your history, which is kept for each node separately and forgotten when the app quits.

Commands that take a radio away, could lock you out or change what you can hear ask for confirmation first, and commands carrying a password or PIN are left out of the history.

## Before changing radio settings

Radio rules where you are limit the frequencies you may use, how much power you may transmit and how much of the time you may transmit. **Check your local regulations before changing** any of these, marked *check local regulations* below:

- **Frequency and bandwidth** (`set radio`, `tempradio`, and the presets and radio rows on the Device screen): a signal takes up its frequency plus or minus half the bandwidth, so a wider bandwidth near the edge of a band can spill outside it.
- **Transmit power** (`set tx`, and the Device screen's TX power): limits usually apply to radiated power, which is the setting plus your antenna's gain.
- **The front-end amplifier** (`set radio.fem.txgain`, on boards that have one): it adds power on top of the TX setting.
- **Duty cycle and airtime** (`set dutycycle`, `set af`): some bands limit how much of the time you may transmit.
- **Listening before transmitting** (`set cad`): some rules accept it in place of a duty cycle limit.
- **Repeating** (`set repeat` on a repeater): passing on other nodes' packets adds to your airtime.

The app asks before some of these changes, but it doesn't know your local rules.

## The commands

These are the commands of MeshCore firmware v1.19.0, read from its source. Some depend on the board: WiFi commands only answer on WiFi builds, screen settings only on boards with a screen, the FEM gain only on boards with a front-end module, and the GPS guard only on firmware built with it. [MeshCore's CLI reference](https://github.com/meshcore-dev/MeshCore/blob/main/docs/cli_commands.md) has more detail on the shared settings.

### Your own radio

#### Radio

| Command | Takes | What it does |
|---|---|---|
| `get` / `set radio` | `<freq>,<bw>,<sf>,<cr>` | *check local regulations*. All four at once, in MHz and kHz; takes effect after a reboot. You'll only hear nodes using the same. |
| `get freq` |  | The frequency in MHz. |
| `get` / `set tx` | `<dBm>` | *check local regulations*. Transmit power in dBm, up to what the board allows. |
| `get` / `set radio.rxgain` | `on\|off` | The LoRa chip's boosted receive gain; some chips say it's unsupported. |
| `get` / `set radio.fem.rxgain` | `on\|off` | External receive signal booster: on hears weaker signals, off can help right next to strong transmitters. |
| `get` / `set af` | `<0–9>` | *check local regulations*. Quiet pause after sending, as a multiple of how long a packet took on air (airtime factor). |
| `get` / `set dutycycle` | `<1–100>` | *check local regulations*. The share of time it may transmit, as a percentage; some regions set a legal limit. |
| `get` / `set cad` | `on\|off` | *check local regulations*. Listen before transmitting (channel activity detection). |
| `get` / `set int.thresh` | `<n>` | Background noise level above which the radio treats the airwaves as busy (interference threshold). |
| `get` / `set agc.reset.interval` | `<n>` | How often automatic receive gain resets (in seconds; the radio rounds it). |

#### Timing

| Command | Takes | What it does |
|---|---|---|
| `get` / `set rxdelay` | `<0–20>` | Extra delay before relaying weaker broadcast packets (0 turns it off). |
| `get` / `set txdelay` | `<0–2>` | The delay factor before passing on flood packets. |
| `get` / `set direct.txdelay` | `<0–2>` | The delay factor before passing on direct packets. |

#### Messaging

| Command | Takes | What it does |
|---|---|---|
| `get` / `set path.hash.mode` | `0\|1\|2` | Hop ID size in routes: 0, 1 or 2 for 1, 2 or 3 bytes. |
| `get` / `set multi.acks` | `<n>` | How many extra delivery receipts to send so fewer messages look undelivered. |

#### This radio

| Command | Takes | What it does |
|---|---|---|
| `ver` |  | The firmware version and build date. |
| `board` |  | The board's name. |
| `get` / `set name` | `<name>` | The radio's name, as other nodes see it. |
| `set pin` | `<6 digits>` | The Bluetooth pairing PIN; anything paired will need to pair again. |
| `get` / `set ble.name` | `[<name>]` | The Bluetooth name; leave it empty for the default. Takes effect after a reboot. |
| `get` / `set buzzer` | `on\|off` | The buzzer, the same as its toggle on the radio's screen. |
| `get` / `set adc.multiplier` | `<0–10>` | Calibrates the battery reading; 0 uses the board's own. |
| `get` / `set tz.offset` | `<hours>` | The time zone offset, for boards with a screen. |
| `reboot` |  | Restarts the radio; the link reconnects by itself. |
| `poweroff` |  | Switches the radio off; someone has to switch it back on. |
| `shutdown` |  | The same as poweroff. |

#### Screen

| Command | Takes | What it does |
|---|---|---|
| `get` / `set ui.show_clock` | `0\|1` | Whether the screen shows the clock. |
| `get` / `set ui.auto_off_delay` | `<seconds>` | Seconds before the screen turns off; 0 keeps it on. |
| `get` / `set ui.auto_off_blank` | `0\|1` | Whether an e-ink screen is cleared when it turns off, rather than left showing its last page. |
| `get` / `set ui.auto_off_keep_msgs` | `0\|1` | With auto_off_blank on, leaves a message preview showing instead of clearing it. |
| `get` / `set ui.backlight_delay` | `<seconds>` | Seconds before the backlight goes off: 0 lights it only from its button, -1 keeps it on, -2 keeps it off. |
| `get` / `set ui.backlight_on_keys` | `0\|1` | Whether a key press lights the backlight. |
| `get` / `set ui.backlight_on_msgs` | `0\|1` | Whether a new message lights the backlight. |
| `get` / `set ui.max_partial` | `<n>` | Partial e-ink refreshes before a full one, which clears tearing; 0 always refreshes fully. |
| `get` / `set ui.nd_name` | `0\|1` | Whether node discovery shows names (1) or key prefixes (0). |
| `get` / `set ui.gps_action` | `toggle\|once` | What the GPS key does: toggle turns the GPS on and off, once gets one fix. |

#### WiFi

| Command | Takes | What it does |
|---|---|---|
| `get` / `set wifi.ssid` | `<name>` | The WiFi network to join; set wifi.pwd too, then reboot. |
| `get` / `set wifi.pwd` | `<password>` | The WiFi password. |
| `set wifi.clear` |  | Forgets the WiFi network. |
| `get` / `set wifi.enabled` | `0\|1` | WiFi off or on; takes effect after a reboot. |
| `get wifi.status` |  | Whether it's connected. |
| `get wifi.ip` |  | Its address on the network. |

#### GPS

| Command | Takes | What it does |
|---|---|---|
| `gps` |  | GPS status: on or off, whether it's searching, the last fix and its age, and how often it looks. |
| `gps on` |  | Turns the GPS on. |
| `gps off` |  | Turns the GPS off. |
| `gps once` | `[-s]` | Gets one fix now, switching the GPS on until it has one; -s also sets the clock from it. |
| `gps period` | `[<0\|period>]` | How often it looks for a fix: 0 tracks all the time, or a period such as 30m, 2h or 1d. Setting one turns the GPS on. |
| `gps firstfix` | `[<0\|time>]` | How long it keeps trying for its first fix after starting, up to 1d; 0 is no limit. |
| `gps fix` |  | The last fix: position, satellites and how long ago. |
| `gps fix_stats` |  | Time to a first fix, the last and the longest, and how many starts in a row found one or didn't. |
| `gps sync` |  | Sets the clock from the GPS. |
| `gps diag` |  | GPS diagnostics. |
| `gps guard` | `[on\|off\|accept]` | The anti-spoofing guard, on firmware built with it: its status, on or off, or accept to take the GPS time after a clock alert. |
| `gps fence` | `[<metres>]` | How far from the set lat and lon a fix may be before the guard rejects it, in metres; 0 turns the fence off. |
| `gps ref` |  | The position the guard checks fixes against, which follows lat and lon. |


### Repeaters and room servers

Marked *repeater* where a room server doesn't have it, and *USB only* where it only answers on the node's own USB console, not over the mesh.

#### The node

| Command | Takes | What it does |
|---|---|---|
| `ver` |  | The firmware version and build date. |
| `board` |  | The board's name. |
| `power` |  | Battery millivolts, and whether USB, solar, an external supply or the charger is active. |
| `clock` |  | The node's clock. |
| `clock sync` |  | Sets the node's clock from the time this message was sent. |
| `time` | `<epoch seconds>` | Sets the node's clock; it only moves forwards. |
| `advert` |  | Announces this node across the whole mesh now. |
| `advert.zerohop` |  | Announces this node to direct neighbours only. |
| `reboot` |  | Restarts the node; it's off the mesh until it's back. |
| `clkreboot` |  | Resets the node's clock, then restarts it. |
| `poweroff` |  | Switches the node off; someone has to switch it back on. |
| `shutdown` |  | The same as poweroff. |
| `start ota` |  | Stops routing and waits for a firmware upload. |
| `erase` |  | *USB only*. Wipes the node's storage. It can't be undone. |
| `password` | `<new password>` | The admin password. There's no recovery over the air, so note it down. |
| `tempradio` | `<freq>,<bw>,<sf>,<cr>,<minutes>` | *check local regulations*. Tries radio settings for a while, then goes back by itself: safer than set radio. |
| `get freq` |  | The frequency in MHz. |
| `get bootloader.ver` |  | The bootloader's version, on nRF52 boards. |
| `get` / `set extra.sf` | `<sf>[,<sf>,<sf>]` | Up to three extra spreading factors to listen on, on LR2021 boards. |

#### Power

| Command | Takes | What it does |
|---|---|---|
| `get pwrmgt.support` |  | Whether the board has power management. |
| `get pwrmgt.bootreason` |  | Why the node last reset and last shut down. |
| `get pwrmgt.bootmv` |  | The battery voltage when it last started, on boards with power management. |
| `powersaving` | `[on\|off]` | Shows whether power saving is on, or turns it on or off, on nRF52 boards. |

#### Neighbours

| Command | Takes | What it does |
|---|---|---|
| `neighbors` |  | *repeater*. The nodes it hears directly, with their signal. |
| `discover.neighbors` |  | *repeater*. Asks nearby nodes to answer, to fill the neighbour list. |
| `neighbor.remove` | `<key or prefix>` | *repeater*. Removes every neighbour whose key starts with this. |

#### Access

| Command | Takes | What it does |
|---|---|---|
| `setperm` | `<public key> <0\|1\|2\|3>` | Sets a companion's permission: 0 guest, 1 read-only, 2 read-write, 3 admin. |
| `get acl` |  | *USB only*. The access list. |

#### Regions

| Command | Takes | What it does |
|---|---|---|
| `region` |  | The region tree: ^ marks home, F allows flooding. |
| `region home` | `[name]` | Shows the home region, or sets it. |
| `region put` | `<name> [parent]` | Adds a region, under another if given. |
| `region remove` | `<name>` | Removes a region. |
| `region allowf` | `<name or *>` | Allows flooding in a region. |
| `region denyf` | `<name or *>` | Stops flooding in a region. |
| `region get` | `<name>` | One region, with its parent and whether it allows flooding. |
| `region default` | `[name\|<null>]` | Shows the default flood scope, or sets it; <null> clears it. A name it doesn't have yet is added. |
| `region list` | `allowed\|denied` | The regions that allow flooding, or those that don't. |
| `region save` |  | Saves the region tree, so it survives a restart. |

#### Logging

| Command | Takes | What it does |
|---|---|---|
| `log` |  | *USB only*. Reads the packet log. |
| `log start` |  | Starts logging packets. |
| `log stop` |  | Stops logging packets. |
| `log erase` |  | Erases the packet log. |

#### Statistics

| Command | Takes | What it does |
|---|---|---|
| `clear stats` |  | Resets the counters. |
| `stats-core` |  | *USB only*. Uptime, battery and queue. |
| `stats-radio` |  | *USB only*. Background noise, signal and airtime. |
| `stats-packets` |  | *USB only*. Packets sent and received. |

#### GPS and sensors

| Command | Takes | What it does |
|---|---|---|
| `gps` |  | GPS status: on or off, whether it's searching, the last fix and its age, and how often it looks. |
| `gps on` |  | Turns the GPS on. |
| `gps off` |  | Turns the GPS off. |
| `gps once` | `[-s]` | Gets one fix now, switching the GPS on until it has one; -s also sets the clock from it. |
| `gps period` | `[<0\|period>]` | How often it looks for a fix: 0 tracks all the time, or a period such as 30m, 2h or 1d. Setting one turns the GPS on. |
| `gps firstfix` | `[<0\|time>]` | How long it keeps trying for its first fix after starting, up to 1d; 0 is no limit. |
| `gps fix` |  | The last fix: position, satellites and how long ago. |
| `gps fix_stats` |  | Time to a first fix, the last and the longest, and how many starts in a row found one or didn't. |
| `gps sync` |  | Sets the clock from the GPS. |
| `gps setloc` |  | Sets the node's location from the GPS. |
| `gps advert` | `[none\|share\|prefs]` | Whether adverts carry a location; the same as the advert.loc setting. |
| `gps diag` |  | GPS diagnostics. |
| `gps guard` | `[on\|off\|accept]` | The anti-spoofing guard, on firmware built with it: its status, on or off, or accept to take the GPS time after a clock alert. |
| `gps fence` | `[<metres>]` | How far from the set lat and lon a fix may be before the guard rejects it, in metres; 0 turns the fence off. |
| `gps ref` |  | The position the guard checks fixes against, which follows lat and lon. |
| `sensor list` |  | The sensors' settings. |
| `sensor get` | `<key>` | One sensor setting. |
| `sensor set` | `<key> <value>` | Changes a sensor setting. |

#### Settings: Identity

| Command | Takes | What it does |
|---|---|---|
| `get` / `set name` | `<text>` | Name: The name other radios see in announcements. |
| `get` / `set lat` | `<-90–90>` | Latitude: Shared in announcements. Use 0 to keep the location private. |
| `get` / `set lon` | `<-180–180>` | Longitude: Shared in announcements. Use 0 to keep the location private. |
| `get` / `set advert.loc` | `prefs\|share\|none` | Location in announcements: prefs shares the saved latitude and longitude, share sends the live GPS position, none hides location. |
| `get` / `set owner.info` | `<text>` | Owner info: Contact note for who runs this node. Use \| to start a new line. |
| `get role` |  | Role: Whether this node runs as a repeater or a room server. |
| `get public.key` |  | Public key: This node's unique public identity key. |

#### Settings: Radio

| Command | Takes | What it does |
|---|---|---|
| `get` / `set radio` | `<freq>,<bw>,<sf>,<cr>` | *check local regulations*. Radio: Frequency MHz, bandwidth kHz, spreading factor, coding rate. A wrong value strands the node off-frequency: try `tempradio` first. |
| `get` / `set tx` | `<1–22 dBm>` | *check local regulations*. Transmit power: Less power shortens its reach: nodes that hear it now, and your way in to it, may lose it. |
| `get` / `set radio.rxgain` | `on\|off` | Boosted receive gain: Off, it can't hear weaker signals, and yours may be one of them. |
| `get` / `set radio.fem.rxgain` | `on\|off` | Receive signal booster: External receive amplifier (only on boards that have one). Off means it can't hear weaker signals, which may include yours. |
| `get` / `set radio.fem.txgain` | `on\|off` | *check local regulations*. Transmit signal booster: External transmit amplifier (only on boards that have one). Off shrinks its range, so you may lose contact. |

#### Settings: Routing

| Command | Takes | What it does |
|---|---|---|
| `get` / `set repeat` | `on\|off` | *repeater*, *check local regulations*. Repeat packets: Off stops this repeater from forwarding traffic, breaking any routes that rely on it. |
| `get` / `set path.hash.mode` | `0\|1\|2` | Hop ID size: 0, 1 or 2 for 1-, 2- or 3-byte hop IDs. Older firmware only reads 1-byte IDs, so larger sizes can cut off older radios. |
| `get` / `set loop.detect` | `off\|minimal\|moderate\|strict` | Broadcast loop protection: Stops broadcast packets bouncing in circles between repeaters. |
| `get` / `set txdelay` | `<0–2>` | Broadcast relay delay: Short pause before forwarding broadcast packets so nearby repeaters don't talk over each other. |
| `get` / `set direct.txdelay` | `<0–2>` | Direct relay delay: Short pause before forwarding direct-route packets. |
| `get` / `set rxdelay` | `<0–20>` | Weak-signal receive delay: Experimental: waits briefly before forwarding weaker copies of a broadcast (0 turns it off). |
| `get` / `set dutycycle` | `<1–100 %>` | *check local regulations*. Airtime limit (duty cycle): Maximum share of time this node may transmit. Some regions enforce a legal limit. |
| `get` / `set af` | `<0–9>` | *check local regulations*. Airtime factor (deprecated): Replaced by the airtime limit (duty cycle). |
| `get` / `set int.thresh` | `<0–255>` | Interference threshold: How strong background radio noise must be before the node treats the channel as busy. |
| `get` / `set cad` | `on\|off` | *check local regulations*. Listen before transmitting: Checks whether the airwaves are clear before sending. |
| `get` / `set agc.reset.interval` | `<0–1020 s>` | Receiver gain reset interval: Resets automatic receive gain every N seconds (multiples of 4; 0 turns it off). |
| `get` / `set multi.acks` | `0\|1` | Extra delivery receipts: Set to 1 to send each delivery receipt twice so fewer messages look undelivered. |

#### Settings: Flood

| Command | Takes | What it does |
|---|---|---|
| `get` / `set flood.max` | `<0–64>` | Maximum broadcast hops: Too low and this node stops forwarding broadcasts, preventing radios from finding each other. |
| `get` / `set flood.max.unscoped` | `<0–64>` | Max hops without a region: Maximum hops for broadcasts that don't specify a region. |
| `get` / `set flood.max.advert` | `<0–64>` | Maximum announcement hops: How many hops this node will forward radio announcements. |
| `get` / `set flood.advert.interval` | `<3–168 h>` | Mesh announcement interval: How often (in hours) this node announces itself across the whole mesh. |
| `get` / `set advert.interval` | `<60–240 min>` | Nearby announcement interval: How often (in minutes) this node announces itself to direct neighbours only. |

#### Settings: Access

| Command | Takes | What it does |
|---|---|---|
| `get` / `set guest.password` | `<password>` | Guest password: Password for guest access. Leave blank to let guests sign in without a password. |
| `get` / `set ro.password` | `<password>` | *repeater*. Read-only password: Lets someone view full status and sensors without admin control. Leave blank to disable. |

#### Settings: Power

| Command | Takes | What it does |
|---|---|---|
| `get` / `set adc.multiplier` | `<0–10>` | Battery reading multiplier: Fine-tunes the battery voltage reading (0 uses the board's default calibration). |
| `get pwrmgt.source` |  | Power source: How this node is currently powered (for example battery, USB or solar). |

#### Settings: Bridge

| Command | Takes | What it does |
|---|---|---|
| `get` / `set bridge.enabled` | `on\|off` | Bridge: Links two radios directly via WiFi (ESP-NOW) or cable. Only on firmware built with bridge support. |
| `get` / `set bridge.delay` | `<0–10000 ms>` | Bridge delay: Pause in milliseconds before forwarding a packet across the bridge. |
| `get` / `set bridge.source` | `rx\|tx` | Bridge source: Which packets cross the bridge: those received, or those sent. |
| `get` / `set bridge.channel` | `<1–14>` | ESP-NOW WiFi channel: WiFi channel (1–14) used by a wireless ESP-NOW bridge. |
| `get bridge.type` |  | Bridge type: Which bridge link this firmware is built with (such as ESP-NOW or serial cable). |
| `get` / `set bridge.secret` | `<password>` | ESP-NOW secret: Shared by every node on the bridge. |
| `get` / `set bridge.baud` | `<9600–115200 baud>` | Serial bridge speed: Only on firmware built with a serial (RS232) bridge. |

#### Room servers only

| Command | Takes | What it does |
|---|---|---|
| `get` / `set allow.read.only` | `on\|off` | Allow read-only guests: Lets guests read room posts without being allowed to post. |
