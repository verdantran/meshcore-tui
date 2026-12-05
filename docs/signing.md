# Signed channel messages

> **Experimental.** Signing follows [meshcore-companion's SIGNING.md](https://github.com/edleeman17/meshcore-companion/blob/main/SIGNING.md), using MeshCore's experimental channel data type `0xFFFF`. The format may change once MeshCore assigns an official type. Other MeshCore apps simply ignore the extra signature packet and display the message normally.

In a shared channel, anyone who knows the channel secret can type any display name they like. Signing attaches proof of which radio sent a message, so someone pretending to be "Bob" from a different radio stands out immediately.

## What signing proves

A signature proves which **key** sent a message — not who owns that key in real life. To connect names to keys, you tell the app which key you trust for a person. Once you trust Bob's key, any message claiming to be from Bob that uses a different key (or arrives unsigned) is flagged with a warning.

By default, your radio signs messages using its own built-in key, which never leaves the radio.

## Sending signed messages

Press `S` in any channel to turn signing on or off for that channel — the header shows `✍ signing your messages (S)`. While typing a message, press `ctrl+s` to turn signing on or off for just that one message. Signing starts off by default because every signed message sends an extra signature packet over the air.

Signing requires companion firmware v1.15 or newer. If your radio can't sign, messages are sent unsigned with a note in the log, and the **Security** section on the **Device** screen explains why.

## Checking incoming messages

Signature checking is always on because it costs no airtime. Signed messages display one of these badges:

| Badge | What it means |
|---|---|
| `✓ verified` | Signed by the key you trust for this sender's name |
| `signed (not yet trusted)` | Valid signature, but you haven't trusted a key for this name yet — select the message and press `K` to trust it |
| `⚠ not Bob's trusted key` | Valid signature, but from a different key than the one you trust for Bob |
| `⚠ signed with Mallory's key` | Valid signature, but from a key you already know belongs to someone else |
| `⚠ name looks like Bob` | The sender's name uses look-alike letters or symbols to mimic a trusted name |
| `⚠ invalid signature` | The signature doesn't match the message |
| `signed (unknown sender key)` | Signed by a key your radio hasn't heard announce itself yet |
| `⚠ repeated old signature` | An older signed message being replayed |
| `⚠ signed by radio only` | Signed by Bob's radio itself, even though Bob uses a protected (version 2) signing key — someone else with access to that radio could have sent it |
| `⚠ cancelled key` | Signed with a version 2 key that its owner cancelled (revoked) |
| `⚠ not signed · Bob usually signs` | No signature arrived within 30 seconds for a name you trust — prevents impostors from simply skipping the signature |

## Trusting keys

Trusted keys are saved in your local database by name and shared across any radios you connect.

- **Safest way:** Select the person on the **Contacts** screen and press `K` to trust their contact key directly.
- **From a chat:** Select a signed message (`→`) and press `K` to trust its key (replacing an already-trusted key always asks first).

## Technical details (on the air)

Immediately after your message, a 79-byte signature packet is sent to the same channel:

| Bytes | Field |
|---|---|
| 3 | `MC1` |
| 8 | First 8 bytes of the signer's public key |
| 4 | Message timestamp (little-endian), pairing the signature with the message |
| 64 | Ed25519 signature |

The signature covers the tag `MeshCore-Companion signed channel v1`, the channel hash (first byte of SHA-256 of the channel name), the timestamp, and the message text (without the `Name: ` prefix). Incoming signatures are checked against every known full public key starting with those 8 bytes.

Channels with signing enabled are stored in `config.toml` under `sign_channel_ids`; see [Configuration](configuration.md).

## Version 2: a protected signing key

Version 1 signs with your radio's own key, meaning anyone who physically holds or connects to your radio can sign as you. [Version 2](https://github.com/edleeman17/meshcore-companion/blob/main/SIGNING.md#version-2--a-protected-signing-key) uses a separate encrypted key file stored on your computer — it's never on the radio. Each signed message asks for your passphrase to unlock the key, signs the message, and immediately wipes the key from memory.

To use a version 2 key, create one in `meshcore-companion` (**Radio → Signing key**, with a passphrase) and download the key file. Then point `config.toml` at it:

```toml
[messages]
signing_key_file = "/home/you/.config/meshcore-tui/signing-key.json"
```

When sending a signed message, the compose bar prompts for your passphrase (`✍ passphrase ▸`). Press `esc` to cancel and return to editing your message. Once a day per channel, your radio automatically broadcasts a short vouching packet linking the signing key to your radio so others can verify it.

Checking other people's version 2 signatures requires no setup. On the air:

| Packet | Bytes | What it carries |
|---|---|---|
| `MC2` | 79 | Same layout as `MC1`, using the signing key's first 8 bytes; signed over `MeshCore-Companion signed channel v2`, the radio's first 8 key bytes, channel hash, timestamp, and message text |
| `MCB` | 103 | `MCB`, the signing key, timestamp, and radio signature (the radio vouching for the key) |
| `MCR` | 103 | `MCR`, the signing key, timestamp, and the key's own signature (cancelling/revoking the key) |

How bindings and cancellations are handled:

- Anyone can broadcast a fake binding for someone else's public key, so bindings only become *proven* once a valid message signature names that radio. Up to 8 bindings are kept per key (unproven ones are dropped first), and up to 4,096 total.
- Bindings or cancellations dated more than an hour in the future are ignored.
- Cancellations only apply to keys already bound or trusted, preventing spam from filling the database.
- Version 2 signatures use the same 15-minute freshness window and replay checks as version 1.
- A radio's binding stops flagging its version 1 signatures as `signed by radio only` 30 days after it was signed (replaying an old binding won't extend it). To return to version 1 sooner, revoke the key in `meshcore-companion`.
- If a vouching packet fails to send, the next signed message retries after two minutes rather than waiting a full day.

Trust the signing key, not the radio's key — pressing `K` on a version 2 message does this automatically. Even if someone steals your radio and binds a new key, everyone who trusted your signing key will see `⚠ not Bob's trusted key`. See `meshcore-companion`'s `SIGNING.md` for the key file format and test vectors.
