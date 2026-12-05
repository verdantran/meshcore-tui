# Chess over the mesh

Chess over MeshCore is based on [meshcore-companion](https://github.com/edleeman17/meshcore-companion), the web app by [edleeman17](https://github.com/edleeman17). `meshcore-tui` uses the same message format so both apps are designed to play each other (though cross-app play hasn't been tested yet). Thank you, edleeman17.

## Playing

Open a direct chat with a person and press `c`. Chess only works in direct chats with people — not in channels, room servers, or repeaters.

If no game is active, the board starts with you playing white: just make your first move and it sends the challenge automatically. To play black instead, press `n` then `b` and wait for their opening move. Once a game finishes, making any move starts a new one.

On your turn, you can move in three ways:

- **Keyboard:** Use the arrow keys (or `h j k l`) to move the cursor. Press `enter` or `space` to pick up a piece (legal squares light up), then press again to place it. Press `esc` to put it back.
- **Mouse:** Click a piece, then click where you want to move it.
- **Typing:** Press `i` and type a move like `Nf3`, `exd5`, `O-O`, or start/end squares like `g1f3`. For pawn promotions, add the piece: `e8=Q` or `e7e8q`.

When a pawn reaches the far side using the keyboard or mouse, choose what it promotes to with `←` `→` and `enter` (or press `q`, `r`, `b`, or `n`).

| Key | What it does |
|---|---|
| `f` | Flip the board round |
| `d` | Offer a draw, or accept an offer (making a move declines an offer) |
| `R` | Resign the game (asks to confirm) |
| `S` | Send your whole board if your two boards ever get out of sync |
| `r` | Resend your latest move if it wasn't delivered or their app missed it |
| `n` | Start a new game and pick a side (`w` white or `b` black) |
| `L` | Switch between board-only and board-beside-chat layouts |
| `tab` | Switch focus between the board and the chat beside it |
| `esc` | Leave the board open and return to the chat list (`c` or clicking jumps back) |
| `c` | Close the board |

Press `?` while the board is open to see this list at any time.

The board scales to fit your window with pixel-art pieces (or single symbols/letters on very small screens and in `--ascii` mode). Moves animate across the board and follow your app's animation setting (`reduced` keeps subtle flashes; `off` keeps everything still).

By default the board sits beside your chat so you can talk while playing; press `L` for board-only mode (your choice is saved as `chess_layout` in [Configuration](configuration.md)). On narrow windows, the chat moves underneath or hides until there's room.

Games are stored entirely in your chat history, so you can quit the app and pick up right where you left off.

In `--demo` mode, the pretend contacts play back — Dan even starts with a game already under way.

## How it works

Each move travels as one short direct message with a normal delivery receipt. Below the board you can see whether your last move arrived: `…` while sending, `✓` once delivered, or `✕` if it wasn't delivered (press `r` to resend).

Moves are plain text so any MeshCore app can show them; `meshcore-tui` displays them neatly in chat (like `♟ 12. Nf3`):

```
♟g3k new white        challenge: the sender plays white (or black)
♟g3k 12. Nf3 #a41c    white's 12th move, plus a board check code
♟g3k 12... Nf6 #0b3e  black's 12th move
♟g3k resign
♟g3k draw?            draw offer
♟g3k draw ok          draw accepted
♟g3k sync <FEN>       full board position to get back in sync
```

The short code (`g3k`) identifies each game so starting a new game in the same chat starts cleanly. The board always shows the latest game.

Every time a chess message arrives, the app rebuilds the game from the chat's messages in order. Duplicate copies are ignored, and delivered moves take priority over failed attempts.

Each move includes a 4-character check code (the first four hex digits of an FNV-1a hash of the board, turn, and castling rights). If a move goes missing and your two boards disagree, the app warns you; pressing `S` sends a `sync` message with your full position so both boards match again.

Incoming `sync` positions are checked for basic chess validity (one king per side, no pawns on the back ranks, valid castling/en passant, and the side that just moved not left in check) before being accepted.

Chess rules are powered by [corentings/chess](https://github.com/corentings/chess) (MIT), based on Logan Spears' original library.
