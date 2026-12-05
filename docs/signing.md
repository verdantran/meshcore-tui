# Signed channel messages

> **Experimental.** Signing follows [meshcore-companion's SIGNING.md](https://github.com/edleeman17/meshcore-companion/blob/main/SIGNING.md), sent as a datagram of MeshCore's experimental data type `0xFFFF`. That will change once MeshCore allocates a type for it, and the format may change with it. Other apps ignore the datagram and show the message as usual.

On a channel, anyone with the channel's secret can post under any name. Signing lets a message carry proof of which radio sent it, so someone posting as "Bob" with a different radio stands out.

## What it proves

A signature proves which **key** sent a message, not who owns that key. So the app ties names to keys: once you've pinned Bob's name to Bob's key, a message signed with any other key and sent as Bob is flagged. The key is your radio's own, and the radio does the signing, so the private key never leaves it.

## Sending signed messages

`S` on an open channel signs your messages there, and the header says `✍ signing your messages`. While writing, `ctrl+s` signs or unsigns just that message. Signing is off by default, because each signed message is two packets: the message itself, then a small datagram with the signature.

It needs companion firmware v1.15 or later. If the radio can't sign, the message goes unsigned with a warning, and the Device screen's Security group says why.

## Checking them

Checking is always on, since it costs nothing. A signed message shows one of these:

| Mark | Means |
|---|---|
| `✓ signed` | Signed with the key pinned to the sender's name |
| `signed · not pinned` | A valid signature, from a name with no pin yet; `K` on the picked message pins it |
| `⚠ not Bob's key` | Valid, but not the key Bob is pinned to |
| `⚠ signed with Mallory's key` | Valid, by a key you know under another name |
| `⚠ bad signature` | The signature doesn't match the message |
| `signed by an unknown key` | From a key you've never heard advertise |
| `⚠ radio-only signature` | Signed by Bob's radio itself, though Bob signs with a protected key (version 2): anyone who can reach that radio could have sent it |
| `⚠ revoked key` | Signed with a version 2 key its holder has revoked |
| `⚠ unsigned · Bob usually signs` | No signature 30 seconds after the message, from a name that's pinned; without this, an impersonator would simply not sign |

## Pinning names to keys

Pins are kept in the message database by name, shared by every radio you use. `K` on Contacts pins a contact's own key to their name, which is the safest way, since it doesn't trust whichever signed message arrived first. `K` on a picked signed message pins its key; replacing an existing pin asks first.

## On the air

After the message, a 79-byte datagram goes to the same channel:

| Bytes | Field |
|---|---|
| 3 | `MC1` |
| 8 | the first 8 bytes of the signer's public key |
| 4 | the message's timestamp, little-endian, which pairs the datagram with its message |
| 64 | an Ed25519 signature |

The signature covers the tag `MeshCore-Companion signed channel v1`, the channel's hash (the first byte of SHA-256 of its name), the timestamp, and the message as typed, without the `Name: ` the radio puts in front of it. A datagram is checked against every full key the app knows that starts with its 8 bytes.

Which channels you sign on is saved in the config as `sign_channel_ids`; see [Configuration](configuration.md).


## Version 2: a protected signing key

Version 1 signs with the radio's own key, so anyone holding the radio, or able to reach it, can sign as you. [Version 2](https://github.com/edleeman17/meshcore-companion/blob/main/SIGNING.md#version-2--a-protected-signing-key) signs with a separate key that is never on the radio. It's kept in a key file, encrypted, and opened with your passphrase for each signed message, then wiped.

To sign with one, make the key in meshcore-companion (Radio → Signing key; it needs a passphrase as well as any passkey) and download the key file. Then set its path in the config:

```toml
[messages]
signing_key_file = "/home/you/.config/meshcore-tui/signing-key.json"
```

Signed messages then ask for the passphrase on the compose line (`✍ passphrase ▸`) before they go. `esc` gives the message back to edit. The first signed message on a channel each day is preceded by the radio vouching for the key, so others can check it.

Checking version 2 needs nothing set up. On the air:

| Datagram | Bytes | Layout |
|---|---|---|
| `MC2` | 79 | the same as `MC1`, with the signing key's first 8 bytes; signed over `MeshCore-Companion signed channel v2`, the radio's first 8 key bytes, the channel hash, the timestamp and the text |
| `MCB` | 103 | `MCB`, the signing key, a timestamp, and the radio's signature: the radio vouching for the key |
| `MCR` | 103 | `MCR`, the signing key, a timestamp, and the key's own signature: a revocation |

How bindings and revocations are kept:

- A key can be bound to more than one radio, since anyone can bind a copy of a public key to their own radio. That gets them nothing: each signature names its radio, and only the key's holder can sign. A binding becomes *proven* once a signature by the key, naming that radio, checks out. At most 8 bindings are kept per key, unproven ones going first, so copies can't push out a proven one. At most 4096 are kept in all, half proven and half not, so neither kind can crowd out the other; past a limit, the least lately heard go.
- A binding or revocation dated more than an hour ahead is ignored.
- A revocation counts only for a key that's bound or pinned, so throwaway keys revoking themselves can't fill the database.
- Version 2 signatures have the same 15-minute window as version 1, and a signature that has already vouched for one message is a replay on any other.
- A radio's binding stops marking its version 1 signatures `radio-only` once it was signed more than 30 days ago, however recently it was heard: a replayed old binding doesn't keep it alive. To go back to version 1 sooner, revoke the key in meshcore-companion.
- If the binding doesn't go out, the next signed message tries again two minutes later, not a day later.

Pin the signing key, not the radio's: `K` on a version 2 message does that. Someone with your radio can bind a key of their own, but everyone who pinned yours then sees `⚠ not Bob's key`. The key file's format, and test vectors every implementation must reproduce, are in meshcore-companion's SIGNING.md.
