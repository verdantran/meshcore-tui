// Package store keeps contacts, channels and message history in SQLite, per local radio.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/verdantran/meshcore-tui/internal/privfile"
	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/untrusted"
)

// Convo identifies a conversation: "ch:<idx>" for a channel, "dm:<key hex>" for a contact,
// or "dm?:<prefix hex>" for a sender we don't have as a contact. "chx:<hash hex>" holds the history of
// a channel no longer on the radio, set aside until it comes back.
type Convo string

func ChannelConvo(idx int) Convo { return Convo(fmt.Sprintf("ch:%d", idx)) }

func (c Convo) IsChannel() bool { return strings.HasPrefix(string(c), "ch:") }

const parkedDomain = "meshcore-tui parked channel v1\x00"

// ParkedConvo keys a set-aside channel by a one-way hash of its secret so raw channel keys never sit in convo IDs.
func ParkedConvo(secret [16]byte) Convo {
	h := sha256.New()
	h.Write([]byte(parkedDomain))
	h.Write(secret[:])
	return Convo("chx:" + hex.EncodeToString(h.Sum(nil)))
}

// LegacyParkedConvo matches rows parked before ParkedConvo hashed the secret, so rejoining still re-attaches them.
func LegacyParkedConvo(secret [16]byte) Convo { return Convo("chx:" + hex.EncodeToString(secret[:])) }

func (c Convo) IsParked() bool        { return strings.HasPrefix(string(c), "chx:") }
func ContactConvo(key [32]byte) Convo { return Convo("dm:" + radio.KeyHex(key[:])) }
func UnknownConvo(p [6]byte) Convo    { return Convo("dm?:" + radio.KeyHex(p[:])) }

type State int

const (
	Received  State = iota
	Pending         // queued to send, not yet accepted by the radio
	Sent            // the radio transmitted it; a direct message now waits for its ack
	Delivered       // acked
	Failed          // every attempt went unacked, or the radio refused it
)

type Message struct {
	ID       int64
	Convo    Convo
	Out      bool
	Sender   string
	Text     string
	SentAt   time.Time
	RecvAt   time.Time
	Hops     int // -1 for a direct route
	SNR      float32
	HasSNR   bool
	Signed   bool
	State    State
	Ack      uint32
	Attempts int
	RTT      time.Duration
	Flood    bool
	Repeats  int     // copies of an outgoing channel message heard coming back from repeaters
	Path     []byte  // the repeaters a received message came through, from its packet; empty if not known
	PathHash int     // bytes per repeater in Path
	Sig      Sig     // a channel message's signature, when one came with it
	SigKey   []byte  // the signer's public key; for a key we don't know, just the 8 bytes the signature named
	Author   []byte  // a room post's writer, as the room server names them: the first 4 bytes of their key
	EchoSNR  float32 // the best SNR among the repeats heard of an outgoing message
	HasEcho  bool
}

// Copy is one copy of a message heard on air: for a received message, the copy the radio took and any
// repeats of it; for one we sent, each repeater passing it on.
type Copy struct {
	At       time.Time
	SNR      float32
	RSSI     int
	Path     []byte // the repeaters it came through, the last nearest us
	PathHash int    // bytes per repeater in Path
}

// Sig is what a channel message's signature showed. Whether a valid one is the sender's pinned key is
// worked out when it's shown, so pinning a key later changes how earlier messages read.
type Sig int

const (
	Unsigned     Sig = iota
	SigValid         // verified with the key in SigKey
	SigBad           // a signature came, but it doesn't match the message
	SigUnknown       // signed by a key we've never heard an advert from, so it can't be checked
	SigStale         // a valid signature, but on a message sent long before it arrived, or already used: a replay
	SigRadioOnly     // a valid v1 signature from a radio that has a v2 signing key: the radio alone signed it
	SigRevoked       // a valid v2 signature by a key its holder has revoked
)

type Summary struct {
	Convo  Convo
	Last   Message
	Unread int
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS contacts (
	device TEXT NOT NULL, key TEXT NOT NULL, name TEXT NOT NULL, type INTEGER NOT NULL, flags INTEGER NOT NULL,
	path_len INTEGER NOT NULL, path BLOB, last_advert INTEGER NOT NULL, lat REAL NOT NULL, lon REAL NOT NULL,
	PRIMARY KEY (device, key));
CREATE TABLE IF NOT EXISTS channels (
	device TEXT NOT NULL, idx INTEGER NOT NULL, name TEXT NOT NULL, secret BLOB,
	PRIMARY KEY (device, idx));
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT, device TEXT NOT NULL, convo TEXT NOT NULL, out INTEGER NOT NULL,
	sender TEXT NOT NULL, text TEXT NOT NULL, sent_at INTEGER NOT NULL, recv_at INTEGER NOT NULL,
	hops INTEGER NOT NULL, snr REAL NOT NULL, has_snr INTEGER NOT NULL, signed INTEGER NOT NULL,
	state INTEGER NOT NULL, ack INTEGER NOT NULL, attempts INTEGER NOT NULL, rtt_ms INTEGER NOT NULL, flood INTEGER NOT NULL,
	repeats INTEGER NOT NULL DEFAULT 0, path BLOB, path_hash INTEGER NOT NULL DEFAULT 0,
	sig INTEGER NOT NULL DEFAULT 0, sig_key BLOB, author BLOB, echo_snr REAL);
CREATE INDEX IF NOT EXISTS messages_convo ON messages (device, convo, id);
CREATE INDEX IF NOT EXISTS messages_sent ON messages (device, convo, sent_at);
CREATE INDEX IF NOT EXISTS messages_recv ON messages (device, recv_at);
CREATE INDEX IF NOT EXISTS messages_unfinished ON messages (device) WHERE out = 1 AND state IN (1, 2);
CREATE TABLE IF NOT EXISTS copies (
	device TEXT NOT NULL, msg INTEGER NOT NULL, at INTEGER NOT NULL, snr REAL NOT NULL, rssi INTEGER NOT NULL,
	path BLOB, path_hash INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS copies_msg ON copies (device, msg);
CREATE INDEX IF NOT EXISTS copies_at ON copies (at);
CREATE TABLE IF NOT EXISTS seen (
	device TEXT PRIMARY KEY, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS reads (
	device TEXT NOT NULL, convo TEXT NOT NULL, last_read INTEGER NOT NULL,
	PRIMARY KEY (device, convo));
CREATE TABLE IF NOT EXISTS pins (
	name TEXT PRIMARY KEY, key BLOB NOT NULL, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS node_status (
	node BLOB NOT NULL, at INTEGER NOT NULL, room INTEGER NOT NULL, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS sig_bindings (
	key BLOB NOT NULL, radio BLOB NOT NULL, ts INTEGER NOT NULL, seen INTEGER NOT NULL, proven INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (key, radio));
CREATE TABLE IF NOT EXISTS sig_revoked (key BLOB PRIMARY KEY, ts INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sig_v2_radios (radio BLOB PRIMARY KEY, ts INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS node_status_at ON node_status (node, at);
`

// private makes the database's folder and files readable by their owner only: it holds message history.
// SQLite gives its journal files the database's permissions, and installs from before this get theirs
// tightened too.
func private(path string) error {
	dir := filepath.Dir(path)
	if err := privfile.Dir(dir); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Open opens (or creates) the database file; ":memory:" gives a throwaway store for tests.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := private(path); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(3000)&_pragma=synchronous(NORMAL)&_pragma=secure_delete(ON)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; an in-memory database also needs a single connection
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.PruneStatus(time.Now()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// migrate brings a database made by an earlier version up to the schema: columns it doesn't have, and
// status history keyed by the node's key rather than its hex.
func migrate(db *sql.DB) error {
	for _, col := range []struct{ name, def string }{
		{"repeats", "INTEGER NOT NULL DEFAULT 0"},
		{"path", "BLOB"},
		{"path_hash", "INTEGER NOT NULL DEFAULT 0"},
		{"sig", "INTEGER NOT NULL DEFAULT 0"},
		{"sig_key", "BLOB"},
		{"author", "BLOB"},
		{"echo_snr", "REAL"},
	} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('messages') WHERE name = ?`, col.name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN ` + col.name + ` ` + col.def); err != nil {
				return err
			}
		}
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS sig_keys`); err != nil { // the unreleased first draft of sig_bindings
		return err
	}
	if err := hashLegacyParked(db); err != nil {
		return err
	}
	var hexKeys int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('node_status') WHERE name = 'node' AND type = 'TEXT'`).Scan(&hexKeys); err != nil {
		return err
	}
	if hexKeys == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`CREATE TABLE node_status_bytes (node BLOB NOT NULL, at INTEGER NOT NULL, room INTEGER NOT NULL, data BLOB NOT NULL)`,
		`INSERT INTO node_status_bytes SELECT unhex(node), at, room, data FROM node_status WHERE length(node) = 64 AND unhex(node) IS NOT NULL ORDER BY rowid`,
		`DROP TABLE node_status`,
		`ALTER TABLE node_status_bytes RENAME TO node_status`,
		`CREATE INDEX node_status_at ON node_status (node, at)`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func hashLegacyParked(db *sql.DB) error {
	rows, err := db.Query(`SELECT DISTINCT convo FROM messages WHERE convo LIKE 'chx:%' AND length(convo) = 36
		UNION SELECT DISTINCT convo FROM reads WHERE convo LIKE 'chx:%' AND length(convo) = 36`)
	if err != nil {
		return err
	}
	var old []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		old = append(old, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(old) == 0 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range old {
		b, err := hex.DecodeString(strings.TrimPrefix(c, "chx:"))
		if err != nil || len(b) != 16 {
			continue
		}
		hashed := string(ParkedConvo([16]byte(b)))
		if _, err := tx.Exec(`UPDATE messages SET convo = ? WHERE convo = ?`, hashed, c); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE OR REPLACE reads SET convo = ? WHERE convo = ?`, hashed, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SaveContacts replaces the device's contact list with what the radio holds now.
func (s *Store) SaveContacts(device string, cs []radio.Contact) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM contacts WHERE device = ?`, device); err != nil {
		return err
	}
	for _, c := range cs {
		if err := upsertContact(tx, device, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func upsertContact(e execer, device string, c radio.Contact) error {
	_, err := e.Exec(`INSERT OR REPLACE INTO contacts VALUES (?,?,?,?,?,?,?,?,?,?)`,
		device, radio.KeyHex(c.Key[:]), c.Name, int(c.Type), int(c.Flags), c.PathLen, c.Path, c.LastAdvert.Unix(), c.Lat, c.Lon)
	return err
}

func (s *Store) UpsertContact(device string, c radio.Contact) error {
	return upsertContact(s.db, device, c)
}

func (s *Store) Contacts(device string) ([]radio.Contact, error) {
	rows, err := s.db.Query(`SELECT key, name, type, flags, path_len, path, last_advert, lat, lon FROM contacts WHERE device = ? ORDER BY name COLLATE NOCASE`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []radio.Contact
	for rows.Next() {
		var c radio.Contact
		var keyHex string
		var typ, flags int
		var advert int64
		if err := rows.Scan(&keyHex, &c.Name, &typ, &flags, &c.PathLen, &c.Path, &advert, &c.Lat, &c.Lon); err != nil {
			return nil, err
		}
		hex.Decode(c.Key[:], []byte(keyHex))
		c.Name = untrusted.Line(c.Name) // kept before names were cleaned as they arrived
		c.Type, c.Flags, c.LastAdvert = radio.ContactType(typ), byte(flags), time.Unix(advert, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveChannels(device string, cs []radio.Channel) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM channels WHERE device = ?`, device); err != nil {
		return err
	}
	for _, c := range cs {
		if _, err := tx.Exec(`INSERT INTO channels VALUES (?,?,?,?)`, device, c.Idx, c.Name, c.Secret[:]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Channels(device string) ([]radio.Channel, error) {
	rows, err := s.db.Query(`SELECT idx, name, secret FROM channels WHERE device = ? ORDER BY idx`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []radio.Channel
	for rows.Next() {
		var c radio.Channel
		var secret []byte
		if err := rows.Scan(&c.Idx, &c.Name, &secret); err != nil {
			return nil, err
		}
		copy(c.Secret[:], secret)
		c.Name = untrusted.Line(c.Name)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AddMessage(device string, m *Message) error {
	r, err := s.db.Exec(`INSERT INTO messages (device, convo, out, sender, text, sent_at, recv_at, hops, snr, has_snr, signed, state, ack, attempts, rtt_ms, flood, path, path_hash, author)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		device, string(m.Convo), b2i(m.Out), m.Sender, m.Text, m.SentAt.UnixMilli(), m.RecvAt.UnixMilli(), m.Hops, m.SNR,
		b2i(m.HasSNR), b2i(m.Signed), int(m.State), m.Ack, m.Attempts, m.RTT.Milliseconds(), b2i(m.Flood), m.Path, m.PathHash, m.Author)
	if err != nil {
		return err
	}
	m.ID, err = r.LastInsertId()
	return err
}

// UpdateDelivery records progress on an outgoing message.
func (s *Store) UpdateDelivery(m Message) error {
	_, err := s.db.Exec(`UPDATE messages SET state = ?, ack = ?, attempts = ?, rtt_ms = ?, flood = ? WHERE id = ?`,
		int(m.State), m.Ack, m.Attempts, m.RTT.Milliseconds(), b2i(m.Flood), m.ID)
	return err
}

func (s *Store) DeleteMessage(id int64) error {
	if _, err := s.db.Exec(`DELETE FROM copies WHERE msg = ?`, id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM messages WHERE id = ?`, id)
	return err
}

// SetSig records what a message's signature showed.
func (s *Store) SetSig(id int64, sig Sig, key []byte) error {
	_, err := s.db.Exec(`UPDATE messages SET sig = ?, sig_key = ? WHERE id = ?`, int(sig), key, id)
	return err
}

// SetSigAt records a message's signature and aligns its sent_at timestamp (for outgoing signed messages,
// matching the whole-second radio timestamp so SignedBefore catches self-replays across restarts).
func (s *Store) SetSigAt(id int64, sig Sig, key []byte, sentAt time.Time) error {
	if sentAt.IsZero() {
		return s.SetSig(id, sig, key)
	}
	_, err := s.db.Exec(`UPDATE messages SET sig = ?, sig_key = ?, sent_at = ? WHERE id = ?`, int(sig), key, sentAt.UnixMilli(), id)
	return err
}

// AwaitingSig lists a channel conversation's received messages sent at a time that have no valid signature
// yet, for pairing with a signature that's arrived: the two carry the same timestamp.
func (s *Store) AwaitingSig(device string, c Convo, sentAt time.Time) ([]Message, error) {
	return s.queryMessages(`SELECT `+messageCols+` FROM messages WHERE device = ? AND convo = ? AND out = 0 AND sig != ? AND sent_at = ? ORDER BY id`,
		device, string(c), int(SigValid), sentAt.UnixMilli())
}

// SignedBefore reports whether another message on this device, with the same time and text, already
// carries a valid signature by a key: a copy of it (even in another channel sharing a 1-byte hash) is a replay.
func (s *Store) SignedBefore(device string, _ Convo, sentAt time.Time, text string, key []byte, not int64) (bool, error) {
	msgs, err := s.queryMessages(`SELECT `+messageCols+` FROM messages WHERE device = ? AND sent_at = ? AND sig = ? AND sig_key = ? AND id != ?`,
		device, sentAt.UnixMilli(), int(SigValid), key, not)
	for _, m := range msgs {
		if m.Text == text {
			return true, err
		}
	}
	return false, err
}

// Seen records that the app was connected to a radio at a time.
func (s *Store) Seen(device string, at time.Time) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO seen VALUES (?, ?)`, device, at.UnixMilli())
	return err
}

// LastSeen is when the app was last connected to a radio, as far as the store knows: the later of when it
// last said so and the last message it kept. Zero if never.
func (s *Store) LastSeen(device string) (time.Time, error) {
	var at sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(at) FROM (SELECT at FROM seen WHERE device = ? UNION ALL SELECT MAX(recv_at) FROM messages INDEXED BY messages_recv WHERE device = ?)`, device, device).Scan(&at)
	if err != nil || !at.Valid {
		return time.Time{}, err
	}
	return time.UnixMilli(at.Int64), nil
}

// SigKey is a radio vouching for a v2 signing key (SIGNING.md, "Version 2"). A key may be bound to more than
// one radio: anyone can bind a copy of a public key to their own radio, but only the key's holder can sign
// for it, which marks that binding proven.
type SigKey struct {
	Key, Radio [32]byte
	TS         uint32
	Seen       time.Time // when the binding was last heard
	Proven     bool      // a signature by the key, naming this radio, has verified
}

// Most bindings kept per key, where unproven ones go first so copies of a key can't push out a proven binding;
// and in all, half for proven and half for unproven, so neither kind can crowd out the other. Past a limit,
// the least lately heard go.
const (
	bindsPerKey = 8
	bindsMax    = 4096
	revokedMax  = 4096
)

// SigKeys are the signing keys radios have vouched for, and the keys revoked.
func (s *Store) SigKeys() ([]SigKey, map[[32]byte]bool, error) {
	rows, err := s.db.Query(`SELECT key, radio, ts, seen, proven FROM sig_bindings ORDER BY proven DESC, seen DESC, rowid DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []SigKey
	for rows.Next() {
		var key, radio []byte
		var seen int64
		var k SigKey
		if err := rows.Scan(&key, &radio, &k.TS, &seen, &k.Proven); err != nil {
			return nil, nil, err
		}
		if len(key) != 32 || len(radio) != 32 {
			continue
		}
		k.Key, k.Radio, k.Seen = [32]byte(key), [32]byte(radio), time.UnixMilli(seen)
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	revoked := map[[32]byte]bool{}
	rrows, err := s.db.Query(`SELECT key FROM sig_revoked`)
	if err != nil {
		return nil, nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var key []byte
		if err := rrows.Scan(&key); err != nil {
			return nil, nil, err
		}
		if len(key) == 32 {
			revoked[[32]byte(key)] = true
		}
	}
	return out, revoked, rrows.Err()
}

// V2Radios returns the latest proven v2 binding timestamp for each radio, so cycling throwaway keys
// cannot erase a radio's v2 downgrade protection within bindLive.
func (s *Store) V2Radios() (map[[32]byte]uint32, error) {
	rows, err := s.db.Query(`SELECT radio, ts FROM sig_v2_radios`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[32]byte]uint32{}
	for rows.Next() {
		var r []byte
		var ts uint32
		if err := rows.Scan(&r, &ts); err != nil {
			return nil, err
		}
		if len(r) == 32 {
			out[[32]byte(r)] = ts
		}
	}
	return out, rows.Err()
}

// BindSigKey records a radio vouching for a signing key, heard at a time.
const bindsPerRadio = 8

func (s *Store) BindSigKey(k SigKey, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var revoked int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sig_revoked WHERE key = ?`, k.Key[:]).Scan(&revoked); err != nil {
		return err
	}
	if revoked > 0 {
		return tx.Commit() // never bind or refresh an already-revoked key
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO sig_bindings (key, radio, ts, seen) VALUES (?, ?, ?, ?)
			ON CONFLICT (key, radio) DO UPDATE SET ts = max(ts, excluded.ts), seen = excluded.seen`,
			[]any{k.Key[:], k.Radio[:], k.TS, at.UnixMilli()}},
		{`INSERT INTO sig_v2_radios (radio, ts)
			SELECT radio, ts FROM sig_bindings WHERE key = ? AND radio = ? AND proven = 1
			ON CONFLICT (radio) DO UPDATE SET ts = max(ts, excluded.ts)`,
			[]any{k.Key[:], k.Radio[:]}},
		{`DELETE FROM sig_bindings WHERE rowid IN (SELECT rowid FROM sig_bindings WHERE key = ?
			ORDER BY proven DESC, (radio IN (SELECT key FROM pins)) DESC, seen DESC, rowid DESC LIMIT -1 OFFSET ?)`,
			[]any{k.Key[:], bindsPerKey}},
		{`DELETE FROM sig_bindings WHERE rowid IN (SELECT rowid FROM sig_bindings WHERE radio = ? AND proven = 0
			AND key NOT IN (SELECT key FROM pins) AND radio NOT IN (SELECT key FROM pins)
			ORDER BY (key NOT IN (SELECT key FROM sig_revoked)) DESC, seen DESC, rowid DESC LIMIT -1 OFFSET ?)`,
			[]any{k.Radio[:], bindsPerRadio}},
		{`DELETE FROM sig_bindings WHERE rowid IN (SELECT rowid FROM sig_bindings WHERE radio = ? AND proven = 1
			AND key NOT IN (SELECT key FROM pins) AND radio NOT IN (SELECT key FROM pins)
			ORDER BY (key NOT IN (SELECT key FROM sig_revoked)) DESC, seen DESC, rowid DESC LIMIT -1 OFFSET ?)`,
			[]any{k.Radio[:], bindsPerRadio}},
		{`DELETE FROM sig_bindings WHERE rowid IN (SELECT rowid FROM sig_bindings WHERE proven = 0
			AND key NOT IN (SELECT key FROM pins) AND radio NOT IN (SELECT key FROM pins)
			ORDER BY (key NOT IN (SELECT key FROM sig_revoked)) DESC, seen DESC, rowid DESC LIMIT -1 OFFSET ?)`,
			[]any{bindsMax / 2}},
		{`DELETE FROM sig_bindings WHERE rowid IN (SELECT rowid FROM sig_bindings WHERE proven = 1
			AND key NOT IN (SELECT key FROM pins) AND radio NOT IN (SELECT key FROM pins)
			ORDER BY (key NOT IN (SELECT key FROM sig_revoked)) DESC, seen DESC, rowid DESC LIMIT -1 OFFSET ?)`,
			[]any{bindsMax / 2}},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ProveSigKey marks a binding proven: its key has signed a message naming its radio, and records a
// watermark so the radio cannot later erase its v2 history by cycling throwaway keys.
func (s *Store) ProveSigKey(key, radio [32]byte) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE sig_bindings SET proven = 1 WHERE key = ? AND radio = ?`, key[:], radio[:]); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO sig_v2_radios (radio, ts)
		SELECT radio, ts FROM sig_bindings WHERE key = ? AND radio = ?
		ON CONFLICT (radio) DO UPDATE SET ts = max(ts, excluded.ts)`, key[:], radio[:]); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sig_v2_radios WHERE rowid IN (SELECT rowid FROM sig_v2_radios
		WHERE radio NOT IN (SELECT key FROM pins)
		AND radio NOT IN (SELECT radio FROM sig_bindings WHERE key IN (SELECT key FROM pins))
		ORDER BY ts DESC, rowid DESC LIMIT -1 OFFSET ?)`, bindsMax); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeSigKey marks a signing key revoked. Past revokedMax, the oldest revocations of keys no longer bound
// or pinned go, so binding and revoking throwaway keys can't grow the table or un-revoke a pinned key.
func (s *Store) RevokeSigKey(key [32]byte, ts uint32) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO sig_revoked (key, ts) VALUES (?, ?) ON CONFLICT (key) DO NOTHING`, key[:], ts); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sig_revoked WHERE rowid IN (SELECT rowid FROM sig_revoked
		WHERE key NOT IN (SELECT key FROM sig_bindings) AND key NOT IN (SELECT key FROM pins)
		ORDER BY rowid DESC LIMIT -1
		OFFSET max(0, ? - (SELECT COUNT(*) FROM sig_revoked WHERE key IN (SELECT key FROM sig_bindings) OR key IN (SELECT key FROM pins))))`, revokedMax); err != nil {
		return err
	}
	return tx.Commit()
}

// Pin is the key a display name is trusted to sign with.
type Pin struct {
	Key   [32]byte
	At    time.Time
	Clash bool // another pin kept under a name that reads the same had a different key; this one is newer
}

func (s *Store) Pins() (map[string]Pin, error) {
	rows, err := s.db.Query(`SELECT name, key, at FROM pins`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Pin{}
	for rows.Next() {
		var name string
		var key []byte
		var at int64
		if err := rows.Scan(&name, &key, &at); err != nil {
			return nil, err
		}
		var p Pin
		copy(p.Key[:], key)
		p.At = time.UnixMilli(at)
		name = untrusted.Name(name)
		if o, ok := out[name]; ok {
			clash := o.Clash || o.Key != p.Key
			if o.At.After(p.At) {
				p = o
			}
			p.Clash = clash
		}
		out[name] = p
	}
	return out, rows.Err()
}

// SetPin pins a name in its canonical form (untrusted.Name), replacing any pin that reads the same.
func (s *Store) SetPin(name string, key [32]byte, at time.Time) error {
	if err := s.Unpin(name); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO pins VALUES (?, ?, ?)`, untrusted.Name(name), key[:], at.UnixMilli())
	return err
}

// Unpin removes every pin whose name reads the same as this one, including any kept before names were
// made canonical.
func (s *Store) Unpin(name string) error {
	rows, err := s.db.Query(`SELECT name FROM pins`)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		if untrusted.Name(n) == untrusted.Name(name) {
			gone = append(gone, n)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range gone {
		if _, err := s.db.Exec(`DELETE FROM pins WHERE name = ?`, n); err != nil {
			return err
		}
	}
	return nil
}

// SetPath records the repeaters a received message came through.
func (s *Store) SetPath(id int64, path []byte, hashSize int) error {
	_, err := s.db.Exec(`UPDATE messages SET path = ?, path_hash = ? WHERE id = ?`, path, hashSize, id)
	return err
}

// Unrouted finds the newest received message in a conversation since a time whose path isn't known yet,
// from a sender and with a text when those are given.
func (s *Store) Unrouted(device string, c Convo, sender, text string, since time.Time) (Message, bool, error) {
	q := `SELECT ` + messageCols + ` FROM messages INDEXED BY messages_recv WHERE device = ? AND convo = ? AND out = 0 AND path_hash = 0 AND recv_at >= ?`
	args := []any{device, string(c), since.UnixMilli()}
	if sender != "" {
		q, args = q+` AND sender = ?`, append(args, sender)
	}
	if text != "" {
		q, args = q+` AND text = ?`, append(args, text)
	}
	msgs, err := s.queryMessages(q+` ORDER BY id DESC LIMIT 1`, args...)
	if err != nil || len(msgs) == 0 {
		return Message{}, false, err
	}
	return msgs[0], true, nil
}

// AddCopy keeps a heard copy of a message, and for one we sent, its best SNR so far.
func (s *Store) AddCopy(device string, id int64, c Copy) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO copies VALUES (?,?,?,?,?,?,?)`, device, id, c.At.UnixMilli(), c.SNR, c.RSSI, c.Path, c.PathHash); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE messages SET echo_snr = MAX(COALESCE(echo_snr, ?), ?) WHERE id = ? AND out = 1`, c.SNR, c.SNR, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Copies are the copies heard of a message, in the order they came.
func (s *Store) Copies(device string, id int64) ([]Copy, error) {
	rows, err := s.db.Query(`SELECT at, snr, rssi, path, path_hash FROM copies WHERE device = ? AND msg = ? ORDER BY at, rowid`, device, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Copy
	for rows.Next() {
		var c Copy
		var at int64
		if err := rows.Scan(&at, &c.SNR, &c.RSSI, &c.Path, &c.PathHash); err != nil {
			return nil, err
		}
		c.At = time.UnixMilli(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// AddRepeat counts one more copy of an outgoing message heard from a repeater, and returns the total.
func (s *Store) AddRepeat(id int64) (int, error) {
	var n int
	err := s.db.QueryRow(`UPDATE messages SET repeats = repeats + 1 WHERE id = ? RETURNING repeats`, id).Scan(&n)
	return n, err
}

const messageCols = `id, convo, out, sender, text, sent_at, recv_at, hops, snr, has_snr, signed, state, ack, attempts, rtt_ms, flood, repeats, path, path_hash, sig, sig_key, author, echo_snr`

// scanMessage reads messageCols, plus any extra columns that follow them.
func scanMessage(sc interface{ Scan(...any) error }, extra ...any) (Message, error) {
	var m Message
	var convo string
	var out, hasSNR, signed, state, flood int
	var sent, recv, rtt int64
	var echo sql.NullFloat64
	dest := []any{&m.ID, &convo, &out, &m.Sender, &m.Text, &sent, &recv, &m.Hops, &m.SNR, &hasSNR, &signed, &state, &m.Ack, &m.Attempts, &rtt, &flood, &m.Repeats, &m.Path, &m.PathHash, &m.Sig, &m.SigKey, &m.Author, &echo}
	err := sc.Scan(append(dest, extra...)...)
	m.Sender, m.Text = untrusted.Line(m.Sender), untrusted.Text(m.Text)
	m.Convo, m.Out, m.HasSNR, m.Signed, m.State, m.Flood = Convo(convo), out == 1, hasSNR == 1, signed == 1, State(state), flood == 1
	m.SentAt, m.RecvAt, m.RTT = time.UnixMilli(sent), time.UnixMilli(recv), time.Duration(rtt)*time.Millisecond
	m.EchoSNR, m.HasEcho = float32(echo.Float64), echo.Valid
	return m, err
}

// Messages returns up to limit of the latest messages in a conversation, oldest first.
func (s *Store) Messages(device string, c Convo, limit int) ([]Message, error) {
	return s.queryMessages(`SELECT `+messageCols+` FROM (SELECT * FROM messages WHERE device = ? AND convo = ? ORDER BY id DESC LIMIT ?) ORDER BY id`, device, string(c), limit)
}

// Unfinished lists outgoing messages still waiting on the radio or an ack, e.g. after a restart.
func (s *Store) Unfinished(device string) ([]Message, error) {
	// The states are written out, as Pending and Sent, so the query can use messages_unfinished.
	return s.queryMessages(`SELECT `+messageCols+` FROM messages INDEXED BY messages_unfinished WHERE device = ? AND out = 1 AND state IN (1, 2) ORDER BY id`, device)
}

// Conversations summarises every conversation with messages: the latest one and the unread count.
func (s *Store) Conversations(device string) ([]Summary, error) {
	rows, err := s.db.Query(`
		WITH latest AS (SELECT MAX(id) AS id FROM messages WHERE device = ? GROUP BY convo)
		SELECT m.`+strings.ReplaceAll(messageCols, ", ", ", m.")+`, (SELECT COUNT(*) FROM messages u WHERE u.device = m.device AND u.convo = m.convo AND u.out = 0
			AND u.id > COALESCE((SELECT last_read FROM reads r WHERE r.device = m.device AND r.convo = m.convo), 0))
		FROM latest JOIN messages m ON m.id = latest.id
		ORDER BY m.id DESC`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Summary
	for rows.Next() {
		var sum Summary
		m, err := scanMessage(rows, &sum.Unread)
		if err != nil {
			return nil, err
		}
		sum.Convo, sum.Last = m.Convo, m
		out = append(out, sum)
	}
	return out, rows.Err()
}

// UnreadMentioning returns the text of a conversation's unread incoming messages that have an @ in them.
func (s *Store) UnreadMentioning(device string, c Convo) ([]string, error) {
	rows, err := s.db.Query(`SELECT text FROM messages WHERE device = ? AND convo = ? AND out = 0
		AND id > COALESCE((SELECT last_read FROM reads WHERE device = ? AND convo = ?), 0) AND instr(text, '@') > 0`,
		device, string(c), device, string(c))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, untrusted.Text(t))
	}
	return out, rows.Err()
}

// MoveConvos renames conversations, each from to moves[from], in one transaction. The moves may swap or
// chain; two moving to the same place merge.
func (s *Store) MoveConvos(device string, moves map[Convo]Convo) error {
	if len(moves) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	step := func(from, to Convo) error {
		for _, q := range []string{`UPDATE messages SET convo = ? WHERE device = ? AND convo = ?`,
			`UPDATE OR REPLACE reads SET convo = ? WHERE device = ? AND convo = ?`} {
			if _, err := tx.Exec(q, string(to), device, string(from)); err != nil {
				return err
			}
		}
		return nil
	}
	for from, to := range moves { // out of the way first, so a move never lands on history still to leave
		if err := step(from, "mv:"+to); err != nil {
			return err
		}
	}
	for _, to := range moves {
		if err := step("mv:"+to, to); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteConvo removes a conversation's history, for a channel whose slot is being freed.
func (s *Store) DeleteConvo(device string, c Convo) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM copies WHERE device = ? AND msg IN (SELECT id FROM messages WHERE device = ? AND convo = ?)`, device, device, string(c)); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM messages WHERE device = ? AND convo = ?`, `DELETE FROM reads WHERE device = ? AND convo = ?`} {
		if _, err := tx.Exec(q, device, string(c)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) MarkRead(device string, c Convo) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO reads VALUES (?, ?, COALESCE((SELECT MAX(id) FROM messages WHERE device = ? AND convo = ?), 0))`,
		device, string(c), device, string(c))
	return err
}

func (s *Store) queryMessages(query string, args ...any) ([]Message, error) {
	return s.queryMessagesContext(context.Background(), query, args...)
}

func (s *Store) queryMessagesContext(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// Search finds messages whose text or sender contains q, newest first. An empty convo searches everything.
func (s *Store) Search(device, q string, c Convo, limit int) ([]Message, error) {
	return s.SearchContext(context.Background(), device, q, c, limit)
}

// SearchContext is Search, given up when ctx is done. Both queries walk ids from the newest down, so they
// stop once they have limit matches rather than sorting every match first.
func (s *Store) SearchContext(ctx context.Context, device, q string, c Convo, limit int) ([]Message, error) {
	if strings.TrimSpace(q) == "" {
		return nil, nil
	}
	if c == "" {
		return s.queryMessagesContext(ctx, `SELECT `+messageCols+` FROM messages NOT INDEXED WHERE device = ? AND convo NOT LIKE 'chx:%' AND (text LIKE ? ESCAPE '\' OR sender LIKE ? ESCAPE '\') ORDER BY id DESC LIMIT ?`,
			device, likePattern(q), likePattern(q), limit)
	}
	return s.queryMessagesContext(ctx, `SELECT `+messageCols+` FROM messages INDEXED BY messages_convo WHERE device = ? AND convo = ? AND (text LIKE ? ESCAPE '\' OR sender LIKE ? ESCAPE '\') ORDER BY id DESC LIMIT ?`,
		device, string(c), likePattern(q), likePattern(q), limit)
}

// ChessMessages returns the newest messages in a conversation that could be chess moves (up to 2000),
// oldest first: a game is rebuilt from them without unbounded query cost.
func (s *Store) ChessMessages(device string, c Convo) ([]Message, error) {
	return s.queryMessages(`SELECT `+messageCols+` FROM (SELECT `+messageCols+` FROM messages INDEXED BY messages_convo WHERE device = ? AND convo = ? AND text LIKE '♟%' ORDER BY id DESC LIMIT 2000) ORDER BY id`,
		device, string(c))
}

// All returns every message in a conversation, or in all of them when convo is empty, oldest first.
func (s *Store) All(device string, c Convo) ([]Message, error) {
	var out []Message
	err := s.Each(context.Background(), device, c, func(m Message) error {
		out = append(out, m)
		return nil
	})
	return out, err
}

// eachBatch is how many messages Each reads at a time; between batches the connection is free for others.
const eachBatch = 1000

// Each calls fn for every message in a conversation, or in all of them by conversation when convo is
// empty, oldest first, reading them a batch at a time.
func (s *Store) Each(ctx context.Context, device string, c Convo, fn func(Message) error) error {
	var after Message
	for {
		var batch []Message
		var err error
		switch {
		case c != "":
			batch, err = s.queryMessagesContext(ctx, `SELECT `+messageCols+` FROM messages WHERE device = ? AND convo = ? AND id > ? ORDER BY id LIMIT ?`,
				device, string(c), after.ID, eachBatch)
		case after.ID == 0:
			batch, err = s.queryMessagesContext(ctx, `SELECT `+messageCols+` FROM messages INDEXED BY messages_convo WHERE device = ? AND convo NOT LIKE 'chx:%' ORDER BY convo, id LIMIT ?`,
				device, eachBatch)
		default:
			batch, err = s.queryMessagesContext(ctx, `SELECT `+messageCols+` FROM messages INDEXED BY messages_convo WHERE device = ? AND convo NOT LIKE 'chx:%' AND (convo, id) > (?, ?) ORDER BY convo, id LIMIT ?`,
				device, string(after.Convo), after.ID, eachBatch)
		}
		if err != nil {
			return err
		}
		for _, m := range batch {
			if err := fn(m); err != nil {
				return err
			}
		}
		if len(batch) < eachBatch {
			return nil
		}
		after = batch[len(batch)-1]
	}
}

// Unread returns the incoming messages in a conversation that haven't been read yet.
func (s *Store) Unread(device string, c Convo) ([]Message, error) {
	return s.queryMessages(`SELECT `+messageCols+` FROM messages WHERE device = ? AND convo = ? AND out = 0
		AND id > COALESCE((SELECT last_read FROM reads WHERE device = ? AND convo = ?), 0) ORDER BY id`,
		device, string(c), device, string(c))
}

// devices lists every radio with messages kept, visiting them through the index.
const devices = `WITH RECURSIVE devices(d) AS (
		SELECT MIN(device) FROM messages
		UNION ALL SELECT (SELECT MIN(device) FROM messages WHERE device > d) FROM devices WHERE d IS NOT NULL)
	SELECT d FROM devices WHERE d IS NOT NULL`

// unfinished matches outgoing messages still waiting on the radio or an ack, which pruning leaves alone.
const unfinished = `out = 1 AND state IN (1, 2)`

// CountOlder counts the messages, across every radio, that pruning at a cutoff would delete.
func (s *Store) CountOlder(cutoff time.Time) (int, error) {
	var older, kept int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM messages INDEXED BY messages_recv WHERE device IN (`+devices+`) AND recv_at < ?`, cutoff.UnixMilli()).Scan(&older)
	if err != nil {
		return 0, err
	}
	err = s.db.QueryRow(`SELECT COUNT(*) FROM messages INDEXED BY messages_unfinished WHERE `+unfinished+` AND recv_at < ?`, cutoff.UnixMilli()).Scan(&kept)
	return older - kept, err
}

// pruneBatch is how many messages one transaction deletes; between batches the connection is free for others.
var pruneBatch = 1000

// PruneMessages deletes every radio's messages received before a cutoff, except unfinished sends, a batch at
// a time until ctx is done. It returns how many went.
func (s *Store) PruneMessages(ctx context.Context, cutoff time.Time) (int, error) {
	rows, err := s.db.QueryContext(ctx, devices)
	if err != nil {
		return 0, err
	}
	var devs []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return 0, err
		}
		devs = append(devs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, d := range devs {
		// LastSeen falls back on the latest message, so keep its time in case that one goes.
		if _, err := s.db.ExecContext(ctx, `INSERT INTO seen SELECT device, MAX(recv_at) FROM messages INDEXED BY messages_recv WHERE device = ? AND recv_at < ? GROUP BY device
			ON CONFLICT (device) DO UPDATE SET at = MAX(at, excluded.at)`, d, cutoff.UnixMilli()); err != nil {
			return n, err
		}
		for {
			r, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE id IN (SELECT id FROM messages INDEXED BY messages_recv
				WHERE device = ? AND recv_at < ? AND NOT (`+unfinished+`) LIMIT ?)`, d, cutoff.UnixMilli(), pruneBatch)
			if err != nil {
				return n, err
			}
			gone, _ := r.RowsAffected()
			n += int(gone)
			if gone < int64(pruneBatch) {
				break
			}
		}
	}
	for {
		r, err := s.db.ExecContext(ctx, `DELETE FROM copies WHERE rowid IN (SELECT rowid FROM copies WHERE at < ? LIMIT ?)`, cutoff.UnixMilli(), pruneBatch)
		if err != nil {
			return n, err
		}
		if gone, _ := r.RowsAffected(); gone < int64(pruneBatch) {
			break
		}
	}
	return n, nil
}

// StatusRow is one status reply from a watched repeater or room server, as the node sent it.
type StatusRow struct {
	At   time.Time
	Room bool
	Data []byte
}

// statusKeep is how long watched nodes' status history is kept.
const statusKeep = 90 * 24 * time.Hour

// AddStatus keeps a status reply. Status history belongs to the node, not to the radio that asked.
func (s *Store) AddStatus(node [32]byte, r StatusRow) error {
	if _, err := s.db.Exec(`INSERT INTO node_status VALUES (?,?,?,?)`, node[:], r.At.UnixMilli(), b2i(r.Room), r.Data); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM node_status WHERE node = ? AND at < ?`, node[:], r.At.Add(-statusKeep).UnixMilli())
	return err
}

// PruneStatus drops every node's status history older than statusKeep, including nodes no longer polled.
// It visits the nodes through the index, so it costs little however much history there is.
func (s *Store) PruneStatus(now time.Time) error {
	_, err := s.db.Exec(`WITH RECURSIVE nodes(n) AS (
			SELECT MIN(node) FROM node_status
			UNION ALL SELECT (SELECT MIN(node) FROM node_status WHERE node > n) FROM nodes WHERE n IS NOT NULL)
		DELETE FROM node_status WHERE node IN (SELECT n FROM nodes WHERE n IS NOT NULL) AND at < ?`, now.Add(-statusKeep).UnixMilli())
	return err
}

// Status returns a node's status history since a time, oldest first.
func (s *Store) Status(node [32]byte, since time.Time) ([]StatusRow, error) {
	rows, err := s.db.Query(`SELECT at, room, data FROM node_status WHERE node = ? AND at >= ? ORDER BY at`, node[:], since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatusRow
	for rows.Next() {
		var r StatusRow
		var at int64
		var room int
		if err := rows.Scan(&at, &room, &r.Data); err != nil {
			return nil, err
		}
		r.At, r.Room = time.UnixMilli(at), room == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClearStatus deletes a node's status history.
func (s *Store) ClearStatus(node [32]byte) error {
	_, err := s.db.Exec(`DELETE FROM node_status WHERE node = ?`, node[:])
	return err
}
