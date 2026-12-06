package ui

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/admin"
	"github.com/verdantran/meshcore-tui/internal/chat"
	"github.com/verdantran/meshcore-tui/internal/packets"
	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/signing"
	"github.com/verdantran/meshcore-tui/internal/store"
	"github.com/verdantran/meshcore-tui/internal/theme"
	"github.com/verdantran/meshcore-tui/internal/untrusted"
)

// Signed channel messages (meshcore-companion's SIGNING.md): a signed message is sent as usual, then a datagram on
// the same channel carries the radio's signature over it. They arrive separately and pair up by channel and
// timestamp. Checking signatures costs nothing, so it always runs; signing your own is chosen per channel,
// and per message with ctrl+s, since each signed message is two packets.

const (
	sigHold    = 15 * time.Minute    // every signature is kept this long, for messages it may yet be for
	sigHeld    = 256                 // and at most this many at once
	sigFresh   = 15 * time.Minute    // a message that took longer than this to arrive is too old to vouch for
	sigQueued  = 24 * time.Hour      // the same for one the radio held while the app was away
	sigWait    = 30 * time.Second    // after this, a message from someone who signs, without a signature, is flagged
	signingMin = "v1.15.0"           // the firmware that sends and receives channel datagrams
	senderMax  = 24                  // cells a sender's name may take in a message's header
	bindEvery  = 24 * time.Hour      // how often our binding goes out again on a channel we sign on
	bindRetry  = 2 * time.Minute     // and how soon after one that didn't go
	bindLive   = 30 * 24 * time.Hour // a radio's binding signed longer ago than this no longer marks its v1 signatures radio-only
	keySkew    = time.Hour           // a binding or revocation dated further ahead than this is refused
)

type pendingSig struct {
	idx   int
	d     signing.Datagram
	v2    bool
	at    time.Time
	on    int64     // the message it was put on, if any
	onSig store.Sig // and what it showed there
}

// usedSig is the message a signature was valid for, so the same signature on another is known as a replay.
type usedSig struct {
	idx int
	id  int64
	at  time.Time
}

// canSign says why signing isn't possible on this radio, or nil.
func (m *Model) canSign() error {
	if _, ok := m.radio.(radio.Signer); !ok {
		return errors.New("this radio can't sign messages")
	}
	if fw := m.ready.Device.Firmware; fw != "" && admin.CompareVersions(fw, signingMin) < 0 {
		return fmt.Errorf("signing needs firmware %s or later; this radio has %s", signingMin, fw)
	}
	return nil
}

// signedChannel reports whether your messages in a conversation's channel are signed. The setting goes by the
// channel's secret, so a later channel that reuses its name or slot doesn't take it on.
func (m *Model) signedChannel(c store.Convo) bool {
	if m.opt.Config == nil || m.chat == nil {
		return false
	}
	ch, ok := m.chat.ChannelFor(c)
	return ok && m.opt.Config.Signs(ch.Secret)
}

// signThis reports whether the message being written will be signed: the channel's setting, flipped by ctrl+s.
func (m *Model) signThis() bool {
	cur, ok := m.selectedConvo()
	return ok && cur.Kind == chat.KindChannel && m.signedChannel(cur.Convo) != m.chats.signFlip
}

// moveSigning turns signing settings kept by channel name into ones kept by secret, for the channels on
// this radio. Names it doesn't have are dropped: a channel added under one later is another channel.
func (m *Model) moveSigning() {
	cfg := m.opt.Config
	if cfg == nil || m.chat == nil || len(cfg.Messages.SignChannels) == 0 {
		return
	}
	secrets := map[string][16]byte{}
	for _, ch := range m.chat.Channels() {
		secrets[ch.Name] = ch.Secret
	}
	cfg.MoveSigning(secrets)
	m.saveConfig()
}

// forgetSigs drops what's held about a channel's signatures once it's left, since its slot may be reused.
func (m *Model) forgetSigs(idx int) {
	m.chats.sigs = slices.DeleteFunc(m.chats.sigs, func(p pendingSig) bool { return p.idx == idx })
	for k := range m.chats.signedMsgs {
		if strings.HasPrefix(k, fmt.Sprintf("%d|", idx)) {
			delete(m.chats.signedMsgs, k)
		}
	}
	for sig, u := range m.chats.usedSigs {
		if u.idx == idx {
			delete(m.chats.usedSigs, sig)
		}
	}
}

// toggleChannelSigning turns signing your messages on an open channel on or off.
func (m *Model) toggleChannelSigning() {
	cur, ok := m.selectedConvo()
	if !ok || cur.Kind != chat.KindChannel {
		m.fail("SIGNING  only channel messages are signed; direct messages are already private to one person")
		return
	}
	if err := m.canSign(); err != nil && !m.signedChannel(cur.Convo) {
		m.fail("SIGNING  " + err.Error())
		return
	}
	cfg := m.opt.Config
	if cfg == nil {
		m.fail("SIGNING  there's no config file to keep the setting in")
		return
	}
	ch, ok := m.chat.ChannelFor(cur.Convo)
	if !ok {
		m.fail("SIGNING  that channel isn't on the radio")
		return
	}
	on := !m.signedChannel(cur.Convo)
	cfg.SetSigning(ch.Secret, on)
	if on {
		m.addLog(m.now, "SIGNING ON  "+cur.Title+": your messages here are signed (each message sends an extra signature packet)", radio.ToneOK)
	} else {
		m.addLog(m.now, "SIGNING OFF  "+cur.Title, radio.ToneInfo)
	}
	m.saveConfig()
}

type signedSentMsg struct {
	send    chat.Send
	signErr error
	key     []byte // the radio's, or a v2 signing key
	sig     [64]byte
	ts      uint32 // radio timestamp used for signing, for self-replay detection across restarts
	bound   bool   // our binding went out first
}

// unlocking is the composer asking for the signing key's passphrase.
type unlocking struct {
	text  string
	convo store.Convo
	retry *store.Message // a failed message being sent again, rather than text being composed
	pass  lineEdit
	busy  bool
	err   string
}

type unlockedMsg struct {
	priv ed25519.PrivateKey
	err  error
}

func (m *Model) keyfilePath() string {
	if m.opt.Config == nil {
		return ""
	}
	return m.opt.Config.Messages.SigningKey
}

func (m *Model) unlockKey(s string) (tea.Cmd, bool) {
	u := m.chats.unlock
	if u.busy {
		return nil, true
	}
	switch s {
	case "esc":
		if u.retry == nil {
			m.chats.input = lineEdit{}
			m.chats.input.insert(u.text)
		}
		m.chats.unlock = nil
	case "enter":
		u.busy, u.err = true, ""
		pass, path := u.pass.text, m.keyfilePath()
		u.pass = lineEdit{}
		return func() tea.Msg {
			k, err := signing.LoadKeyfile(path)
			if err != nil {
				return unlockedMsg{err: err}
			}
			priv, err := k.UnlockPassphrase(pass)
			return unlockedMsg{priv: priv, err: err}
		}, true
	default:
		u.pass.key(s)
	}
	return nil, true
}

func (m *Model) unlocked(r unlockedMsg) tea.Cmd {
	u := m.chats.unlock
	if u == nil { // gave up meanwhile
		signing.Wipe(r.priv)
		return nil
	}
	if r.err != nil {
		u.busy, u.err = false, r.err.Error()
		return nil
	}
	m.chats.unlock = nil
	var send chat.Send
	var err error
	if u.retry != nil {
		_, send, err = m.chat.Retry(*u.retry, m.now)
	} else {
		_, send, err = m.chat.Compose(u.convo, u.text, m.now)
	}
	if err != nil {
		signing.Wipe(r.priv)
		m.fail(err.Error())
		return nil
	}
	if u.retry != nil {
		delete(m.chats.failed, u.retry.ID)
		m.addLog(m.now, "RETRYING  "+m.chat.Title(u.convo), radio.ToneInfo)
	} else {
		m.chats.input, m.chats.scroll, m.chats.signFlip, m.chats.emoji = lineEdit{}, 0, false, nil
	}
	m.refreshChats()
	return m.signedSendV2Cmd(send, m.chat.Title(u.convo), r.priv)
}

// signedSendV2Cmd signs with an unlocked v2 key, wiped after, sending the radio's binding first once a day.
func (m *Model) signedSendV2Cmd(s chat.Send, channel string, priv ed25519.PrivateKey) tea.Cmd {
	signer, ok := m.radio.(radio.Signer)
	if !ok {
		signing.Wipe(priv)
		return func() tea.Msg {
			return sendResultMsg{send: s, err: errors.New("this radio can't sign messages")}
		}
	}
	self := m.ready.Self.PubKey
	pub := [32]byte(priv.Public().(ed25519.PublicKey))
	if m.chats.bindSent == nil {
		m.chats.bindSent = map[int]time.Time{}
	}
	bind := !m.now.Before(m.chats.bindSent[s.Idx])
	if bind {
		m.chats.bindSent[s.Idx] = m.now.Add(bindRetry) // until it's known to have gone
	}
	bindTS := uint32(m.now.Unix())
	if err := m.chat.BindSigKey(store.SigKey{Key: pub, Radio: self, TS: bindTS}, m.now); err == nil {
		m.clearSigKeys()
	}
	return func() tea.Msg {
		defer signing.Wipe(priv)
		ctx, cancel := context.WithTimeout(context.Background(), sendLimit)
		defer cancel()
		if bind {
			rsig, err := signer.Sign(ctx, signing.BindInput(self, pub, bindTS))
			if err == nil {
				err = signer.SendChannelData(ctx, s.Idx, signing.DataType, signing.Binding{Key: pub, TS: bindTS, Sig: rsig}.Bytes())
			}
			if err != nil {
				return sendResultMsg{send: s, err: fmt.Errorf("your radio couldn't vouch for the signing key: %w", err)}
			}
		}
		ts, err := signer.SendChannelAt(ctx, s.Idx, s.Text)
		if err != nil {
			return sendResultMsg{send: s, err: err}
		}
		d := signing.DatagramV2{TS: ts, KeyID: [8]byte(pub[:8])}
		copy(d.Sig[:], ed25519.Sign(priv, signing.CanonicalV2(self, channel, ts, s.Text)))
		err = signer.SendChannelData(ctx, s.Idx, signing.DataType, d.Bytes())
		return signedSentMsg{send: s, signErr: err, key: pub[:], sig: d.Sig, ts: ts, bound: bind}
	}
}

// signedSendCmd sends a channel message, then its signature: the radio signs the message with its own key.
func (m *Model) signedSendCmd(s chat.Send, channel string) tea.Cmd {
	signer, ok := m.radio.(radio.Signer)
	if !ok {
		return func() tea.Msg {
			return sendResultMsg{send: s, err: errors.New("this radio can't sign messages")}
		}
	}
	self := m.ready.Self.PubKey
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), sendLimit)
		defer cancel()
		ts, err := signer.SendChannelAt(ctx, s.Idx, s.Text)
		if err != nil {
			return sendResultMsg{send: s, err: err}
		}
		sig, err := signer.Sign(ctx, signing.Canonical(channel, ts, s.Text))
		if err == nil {
			err = signer.SendChannelData(ctx, s.Idx, signing.DataType, signing.Datagram{TS: ts, Sig: sig, KeyID: [8]byte(self[:8])}.Bytes())
		}
		return signedSentMsg{send: s, signErr: err, key: self[:], sig: sig, ts: ts}
	}
}

func (m *Model) signedSent(r signedSentMsg) tea.Cmd {
	cmd := m.chatResult(sendResultMsg{send: r.send})
	if r.bound {
		m.chats.bindSent[r.send.Idx] = m.now.Add(bindEvery)
	}
	if r.signErr != nil {
		m.addLog(m.now, "SENT UNSIGNED  your message was sent, but its signature couldn't be sent: "+radio.Explain(r.signErr), radio.ToneWarn)
		return cmd
	}
	var sentAt time.Time
	if r.ts != 0 {
		sentAt = time.Unix(int64(r.ts), 0)
	}
	if err := m.chat.SetSigAt(r.send.ID, store.SigValid, r.key, sentAt); err != nil {
		m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
	}
	if r.sig != ([64]byte{}) {
		if m.chats.usedSigs == nil {
			m.chats.usedSigs = map[[64]byte]usedSig{}
		}
		m.chats.usedSigs[r.sig] = usedSig{idx: r.send.Idx, id: r.send.ID, at: m.now}
	}
	m.chatsChanged(sendConvo(r.send))
	return cmd
}

// pins are the keys names are trusted to sign with, read from the store the first time they're wanted.
func (m *Model) pins() map[string]store.Pin {
	if m.chats.pins == nil && m.chat != nil {
		p, err := m.chat.Pins()
		if err != nil {
			m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
		}
		for _, n := range slices.Sorted(maps.Keys(p)) {
			k := p[n].Key
			if p[n].Clash {
				m.addLog(m.now, fmt.Sprintf("TRUST CONFLICT  two trusted entries match %s with different keys: kept the newer one (key %s)", n, radio.KeyHex(k[:4])), radio.ToneWarn)
			}
		}
		m.chats.pins = p
		m.chats.pinsRev++
	}
	return m.chats.pins
}

func (m *Model) pin(name string, key [32]byte) {
	if err := m.chat.Pin(name, key, m.now); err != nil {
		m.fail("TRUST  " + err.Error())
		return
	}
	m.chats.pins = nil
	m.addLog(m.now, fmt.Sprintf("TRUSTED  %s (key %s): their signed messages show ✓ verified, and impostors under that name are flagged", name, radio.KeyHex(key[:4])), radio.ToneOK)
}

func (m *Model) unpin(name string) {
	if err := m.chat.Unpin(name); err != nil {
		m.fail("TRUST  " + err.Error())
		return
	}
	m.chats.pins = nil
	m.addLog(m.now, "UNTRUSTED  "+name, radio.ToneInfo)
}

// knownKeys are full public keys we could check a signature with: us, contacts, nodes heard, and pins.
func (m *Model) knownKeys() [][32]byte {
	seen := map[[32]byte]bool{}
	var keys [][32]byte
	add := func(k [32]byte) {
		if k != ([32]byte{}) && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	add(m.ready.Self.PubKey)
	if m.chat != nil {
		for _, c := range m.chat.Contacts() {
			add(c.Key)
		}
	}
	for _, h := range m.contacts.heard {
		add(h.c.Key)
	}
	for _, p := range m.pins() {
		add(p.Key)
	}
	return keys
}

// check verifies a signature over a message with every known key it could be. A valid one is stale when the
// message is old or the signature has already vouched for another.
func (m *Model) check(d signing.Datagram, v2 bool, channel string, msg store.Message) (store.Sig, []byte) {
	if v2 {
		return m.checkV2(signing.DatagramV2(d), channel, msg)
	}
	tried := false
	for _, k := range m.knownKeys() {
		if !d.Matches(k) {
			continue
		}
		tried = true
		if d.Verify(k, channel, msg.Text) {
			if m.hasV2(k) {
				return store.SigRadioOnly, k[:]
			}
			if m.replayed(d.Sig, msg, k) {
				return store.SigStale, k[:]
			}
			return store.SigValid, k[:]
		}
	}
	if !tried {
		return store.SigUnknown, d.KeyID[:]
	}
	return store.SigBad, d.KeyID[:]
}

// replayed reports whether a valid signature is on a message that took too long to arrive, or already vouched
// for another. v1 and v2 share the window.
func (m *Model) replayed(sig [64]byte, msg store.Message, key [32]byte) bool {
	fresh := sigFresh
	if _, ok := m.chats.queued[msg.ID]; ok {
		fresh = sigQueued
		if last := m.chat.LastRun(); !last.IsZero() {
			fresh = min(fresh, max(msg.RecvAt.Sub(last), 0)+sigFresh) // so it was sent since the app last had the radio
		}
	}
	if u, ok := m.chats.usedSigs[sig]; ok && u.id != msg.ID || msg.RecvAt.Sub(msg.SentAt).Abs() > fresh {
		return true
	}
	again, err := m.chat.SignedBefore(msg, key[:])
	if err != nil {
		m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
	}
	return again || err != nil
}

type sigKeyState struct {
	binds    []store.SigKey
	revoked  map[[32]byte]bool
	v2Radios map[[32]byte]uint32
}

func (m *Model) clearSigKeys() {
	m.chats.sigKeys = nil
	m.chats.sigKeysRev++
}

func (m *Model) sigKeys() *sigKeyState {
	if m.chats.sigKeys == nil && m.chat != nil {
		b, r, err := m.chat.SigKeys()
		if err != nil {
			m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
		}
		v2r, err := m.chat.V2Radios()
		if err != nil {
			m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
		}
		if r == nil {
			r = map[[32]byte]bool{}
		}
		if v2r == nil {
			v2r = map[[32]byte]uint32{}
		}
		m.chats.sigKeys = &sigKeyState{b, r, v2r}
	}
	if m.chats.sigKeys == nil {
		return &sigKeyState{revoked: map[[32]byte]bool{}, v2Radios: map[[32]byte]uint32{}}
	}
	return m.chats.sigKeys
}

// hasV2 reports whether a radio has lately vouched for a signing key that isn't revoked, or proved a v2 key
// within bindLive. A binding signed more than bindLive ago stops counting, so someone who goes back to v1
// isn't flagged for good, however often an old binding is replayed.
func (m *Model) hasV2(radioKey [32]byte) bool {
	ks := m.sigKeys()
	if ts, ok := ks.v2Radios[radioKey]; ok && m.now.Sub(time.Unix(int64(ts), 0)) < bindLive {
		return true
	}
	for _, k := range ks.binds {
		if k.Radio == radioKey && !ks.revoked[k.Key] && m.now.Sub(time.Unix(int64(k.TS), 0)) < bindLive {
			return true
		}
	}
	return false
}

func (m *Model) knownSigKey(key [32]byte) bool {
	for _, k := range m.sigKeys().binds {
		if k.Key == key {
			return true
		}
	}
	for _, p := range m.pins() {
		if p.Key == key {
			return true
		}
	}
	return false
}

// checkV2 tries each radio the named key is bound to. The key recorded is the signing key, so pinning pins that.
func (m *Model) checkV2(d signing.DatagramV2, channel string, msg store.Message) (store.Sig, []byte) {
	tried := false
	ks := m.sigKeys()
	for _, k := range ks.binds {
		if !d.Matches(k.Key) {
			continue
		}
		tried = true
		if !d.Verify(k.Key, k.Radio, channel, msg.Text) {
			continue
		}
		if ks.revoked[k.Key] {
			return store.SigRevoked, k.Key[:]
		}
		if m.replayed(d.Sig, msg, k.Key) {
			return store.SigStale, k.Key[:]
		}
		if !k.Proven {
			if err := m.chat.ProveSigKey(k.Key, k.Radio); err != nil {
				m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
			}
			m.clearSigKeys()
		}
		return store.SigValid, k.Key[:]
	}
	if !tried {
		return store.SigUnknown, d.KeyID[:]
	}
	return store.SigBad, d.KeyID[:]
}

// onKeyData takes a binding or a revocation. A binding counts only if it verifies against a radio we know; a
// revocation only for a key bound or pinned, so throwaway keys revoking themselves can't fill the store.
func (m *Model) onKeyData(data []byte) bool {
	ahead := func(ts uint32) bool { return time.Unix(int64(ts), 0).Sub(m.now) > keySkew }
	if b, ok := signing.ParseBinding(data); ok {
		if ahead(b.TS) {
			return true
		}
		for _, r := range m.knownKeys() {
			if b.Verify(r) {
				if err := m.chat.BindSigKey(store.SigKey{Key: b.Key, Radio: r, TS: b.TS}, m.now); err != nil {
					m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
				}
				m.clearSigKeys()
				return true
			}
		}
		return true // from a radio not heard yet: its next advert lets a later copy count
	}
	if r, ok := signing.ParseRevocation(data); ok {
		if ahead(r.TS) || m.sigKeys().revoked[r.Key] || !m.knownSigKey(r.Key) {
			return true
		}
		if err := m.chat.RevokeSigKey(r.Key, r.TS); err != nil {
			m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
		}
		m.clearSigKeys()
		m.addLog(m.now, fmt.Sprintf("KEY CANCELLED  key %s: its owner marked it as no longer trusted", radio.KeyHex(r.Key[:4])), radio.ToneWarn)
		return true
	}
	return false
}

func (m *Model) channelName(idx int) (string, bool) {
	for _, ch := range m.chat.Channels() {
		if ch.Idx == idx {
			return ch.Name, true
		}
	}
	return "", false
}

// onChannelData pairs a signature with the message it signs, and holds it for any message at its timestamp
// still to come: a forgery that arrives first mustn't stop the real signature counting.
func (m *Model) onChannelData(e radio.ChannelData) {
	if e.Type != signing.DataType || m.chat == nil {
		return
	}
	if m.onKeyData(e.Data) {
		return
	}
	d, ok := signing.Parse(e.Data)
	v2 := false
	if !ok {
		var d2 signing.DatagramV2
		if d2, ok = signing.ParseV2(e.Data); !ok {
			return
		}
		d, v2 = signing.Datagram(d2), true
	}
	live := m.chats.sigs[:0]
	for _, p := range m.chats.sigs {
		if m.now.Sub(p.at) < sigHold {
			live = append(live, p)
		}
	}
	if len(live) >= sigHeld {
		live = append(live[:0], live[len(live)-sigHeld+1:]...)
	}
	m.chats.sigs = append(live, pendingSig{idx: e.Idx, d: d, v2: v2, at: m.now})
	for sig, u := range m.chats.usedSigs {
		if m.now.Sub(u.at) > sigHold+sigFresh {
			delete(m.chats.usedSigs, sig)
		}
	}
	m.applySig(&m.chats.sigs[len(m.chats.sigs)-1])
}

func sigRank(s store.Sig) int {
	return slices.Index([]store.Sig{store.Unsigned, store.SigBad, store.SigUnknown, store.SigStale, store.SigRevoked, store.SigRadioOnly, store.SigValid}, s)
}

// applySig checks a signature against the channel's messages sent at its timestamp, recording the outcome
// where it's better than what the message shows.
func (m *Model) applySig(p *pendingSig) {
	name, ok := m.channelName(p.idx)
	if !ok {
		return
	}
	msgs, err := m.chat.AwaitingSig(p.idx, time.Unix(int64(p.d.TS), 0))
	if err != nil {
		m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
	}
	// Two messages can share a second; the signature's text decides which it's for. One that fits none
	// marks only the first message without a signature.
	var best store.Message
	sig, key := store.Unsigned, []byte(nil)
	for _, msg := range msgs {
		if msg.Sig == store.SigStale {
			continue // a replay stays one, even once its signature's been forgotten
		}
		s, k := m.check(p.d, p.v2, name, msg)
		failed := s == store.SigBad || s == store.SigUnknown
		if failed && (p.on != 0 || msg.Sig != store.Unsigned) || sigRank(s) <= sigRank(msg.Sig) || sigRank(s) <= sigRank(sig) {
			continue
		}
		best, sig, key = msg, s, k
	}
	if sig == store.Unsigned {
		return
	}
	if p.on != 0 && p.on != best.ID {
		for _, msg := range msgs {
			if msg.ID == p.on && msg.Sig == p.onSig {
				m.setSig(msg, p.idx, p.d.TS, store.Unsigned, nil)
			}
		}
	}
	p.on, p.onSig = best.ID, sig
	if sig == store.SigValid {
		m.chats.usedSigs[p.d.Sig] = usedSig{p.idx, best.ID, m.now}
	}
	m.setSig(best, p.idx, p.d.TS, sig, key)
	switch {
	case sig == store.SigBad:
		m.addLog(m.now, fmt.Sprintf("SIGNATURE  %s's message in %s has an invalid signature", best.Sender, name), radio.ToneFail)
	case sig == store.SigStale:
		m.addLog(m.now, fmt.Sprintf("SIGNATURE  %s's message in %s reuses an old signature", best.Sender, name), radio.ToneFail)
	case sig == store.SigRadioOnly:
		m.addLog(m.now, fmt.Sprintf("SIGNATURE  %s's message in %s was signed by their radio alone, not their protected signing key", best.Sender, name), radio.ToneFail)
	case sig == store.SigRevoked:
		m.addLog(m.now, fmt.Sprintf("SIGNATURE  %s's message in %s was signed with a cancelled key", best.Sender, name), radio.ToneFail)
	case sig == store.SigValid && m.pinnedOther(best.Sender, key):
		m.addLog(m.now, fmt.Sprintf("SIGNATURE  a message claiming to be %s in %s didn't match their trusted key", best.Sender, name), radio.ToneFail)
	}
	m.chatsChanged(best.Convo)
}

func (m *Model) setSig(msg store.Message, idx int, ts uint32, sig store.Sig, key []byte) {
	if err := m.chat.SetSig(msg.ID, sig, key); err != nil {
		m.addLog(m.now, "CHAT STORE  "+err.Error(), radio.ToneWarn)
	}
	msg.Sig, msg.SigKey = sig, key
	m.keepSigned(sigKey(idx, ts), msg)
}

// sigArrived tries the signatures held for a channel message's timestamp on it.
func (m *Model) sigArrived(msg store.Message) {
	var idx int
	if _, err := fmt.Sscanf(string(msg.Convo), "ch:%d", &idx); err != nil {
		return
	}
	for i, p := range m.chats.sigs {
		if p.idx == idx && int64(p.d.TS) == msg.SentAt.Unix() {
			m.applySig(&m.chats.sigs[i])
		}
	}
}

// judge is what a signature is judged against: who's pinned, revoked v2 keys, and the look-alike index.
type judge struct {
	th      theme.Theme
	now     time.Time
	pins    map[string]store.Pin
	revoked map[[32]byte]bool
	ix      *nameIndex
}

func (m *Model) judge() judge {
	return judge{th: m.th, now: m.now, pins: m.pins(), revoked: m.sigKeys().revoked, ix: m.names()}
}

// frozenJudge judges as things stand now, from another goroutine: the pins and index it holds are only
// ever replaced, never changed, and it keeps its own memo of names.
func (m *Model) frozenJudge() judge {
	j := m.judge()
	ix := *j.ix
	ix.skel, ix.canon = map[string]string{}, map[string]string{}
	j.ix = &ix
	return j
}

func (m *Model) pinOf(name string) (store.Pin, bool) { return m.judge().pinOf(name) }

func (j judge) pinOf(name string) (store.Pin, bool) {
	p, ok := j.pins[j.ix.canonical(name)]
	return p, ok
}

func (m *Model) pinnedOther(name string, key []byte) bool {
	p, ok := m.pinOf(name)
	return ok && !bytes.Equal(p.Key[:], key)
}

func (m *Model) lookalike(name string) (string, store.Pin, bool) { return m.judge().lookalike(name) }

// lookalike is the pinned name a name could be taken for on screen, other than its own.
func (j judge) lookalike(name string) (string, store.Pin, bool) {
	pins := j.pins
	if len(pins) == 0 {
		return "", store.Pin{}, false
	}
	ix := j.ix
	canon, like := ix.canonical(name), ""
	for _, n := range ix.pinned[ix.skeleton(name)] {
		if n != canon && (like == "" || n < like) {
			like = n
		}
	}
	return like, pins[like], like != ""
}

func (m *Model) namesake(name string, key []byte) string { return m.judge().namesake(name, key) }

// namesake is the name of a contact or heard node that reads like name but has another key, contacts first.
func (j judge) namesake(name string, key []byte) string {
	ix := j.ix
	var k32 [32]byte
	have32 := len(key) == 32
	if have32 {
		copy(k32[:], key)
	}
	for _, c := range ix.named[ix.skeleton(name)] {
		if bytes.Equal(c.Key[:], key) {
			continue
		}
		if have32 && ix.bound[v2Pair{k32, c.Key}] {
			continue // key is an active v2 signing key bound to this contact's radio
		}
		return c.Name
	}
	return ""
}

type v2Pair struct{ sig, radio [32]byte }

// nameIndex is what the look-alike checks compare with, worked out when contacts, heard nodes or pins
// change rather than for every message drawn.
type nameIndex struct {
	rev    [5]int
	named  map[string][]radio.Contact // contacts, then heard nodes, by skeleton
	owner  map[[32]byte]string        // whose each key is, contacts first
	bound  map[v2Pair]bool            // active v2 signing key -> radio bindings
	pinned map[string][]string        // pinned names by skeleton
	shared map[[4]byte]int            // how many known keys start with each 4 bytes

	skel  map[string]string // the skeletons and canonical forms of names asked about
	canon map[string]string
}

const nameMemo = 8192

func (ix *nameIndex) skeleton(name string) string {
	if sk, ok := ix.skel[name]; ok {
		return sk
	}
	if len(ix.skel) >= nameMemo {
		clear(ix.skel)
	}
	ix.skel[name] = untrusted.Skeleton(name)
	return ix.skel[name]
}

func (ix *nameIndex) canonical(name string) string {
	if n, ok := ix.canon[name]; ok {
		return n
	}
	if len(ix.canon) >= nameMemo {
		clear(ix.canon)
	}
	ix.canon[name] = untrusted.Name(name)
	return ix.canon[name]
}

// names is the look-alike index as things stand, rebuilt if they've changed.
func (m *Model) names() *nameIndex {
	ix := &m.chats.names
	pins := m.pins()
	ks := m.sigKeys()
	rev := [5]int{-1, m.contacts.heardRev, len(m.contacts.heard), m.chats.pinsRev, m.chats.sigKeysRev}
	if m.chat != nil {
		rev[0] = m.chat.Rev()
	}
	if ix.skel == nil {
		ix.skel, ix.canon = map[string]string{}, map[string]string{}
	} else if ix.named != nil && ix.rev == rev {
		return ix
	}
	ix.rev = rev
	ix.named, ix.owner, ix.bound, ix.pinned, ix.shared = map[string][]radio.Contact{}, map[[32]byte]string{}, map[v2Pair]bool{}, map[string][]string{}, map[[4]byte]int{}
	var nodes []radio.Contact
	if m.chat != nil {
		nodes = m.chat.Contacts()
	}
	for _, h := range m.contacts.heard {
		nodes = append(nodes, h.c)
	}
	keys := map[[32]byte]bool{m.ready.Self.PubKey: true}
	for _, c := range nodes {
		sk := ix.skeleton(c.Name)
		ix.named[sk] = append(ix.named[sk], c)
		if _, ok := ix.owner[c.Key]; !ok {
			ix.owner[c.Key] = c.Name
		}
		keys[c.Key] = true
	}
	for n, p := range pins {
		sk := ix.skeleton(n)
		ix.pinned[sk] = append(ix.pinned[sk], n)
		if prev, ok := ix.owner[p.Key]; !ok || n < prev {
			ix.owner[p.Key] = n
		}
		keys[p.Key] = true
	}
	for _, k := range ks.binds {
		if !k.Proven || ks.revoked[k.Key] {
			continue
		}
		ix.bound[v2Pair{k.Key, k.Radio}] = true
		if owner := ix.owner[k.Radio]; owner != "" {
			if _, ok := ix.owner[k.Key]; !ok {
				ix.owner[k.Key] = owner
			}
		}
	}
	for k := range keys {
		ix.shared[[4]byte(k[:4])]++
	}
	return ix
}

// sigBadge describes a message's signature for the line above it, against who's pinned now.
func (m *Model) sigBadge(msg store.Message) string {
	text, col, bold := m.sigVerdict(msg)
	if text == "" {
		return ""
	}
	return m.th.Paint(col, bold, text)
}

func (m *Model) sigVerdict(msg store.Message) (string, theme.RGB, bool) {
	return m.judge().verdict(msg)
}

// verdict is what a message's signature shows, and how loudly.
func (j judge) verdict(msg store.Message) (string, theme.RGB, bool) {
	th := j.th
	if msg.Out {
		if msg.Sig == store.SigValid {
			return "✍ signed", th.Green, false
		}
		return "", th.Text, false
	}
	p, pinned := j.pinOf(msg.Sender)
	if like, lp, ok := j.lookalike(msg.Sender); !pinned && ok && !(msg.Sig == store.SigValid && bytes.Equal(lp.Key[:], msg.SigKey)) {
		return "⚠ name looks like " + like, th.Red, true
	}
	if len(msg.Author) == 4 && pinned && !bytes.HasPrefix(p.Key[:], msg.Author) {
		return "⚠ not " + msg.Sender + "'s trusted key", th.Red, true
	}
	switch msg.Sig {
	case store.SigValid:
		if len(msg.SigKey) == 32 && j.revoked[[32]byte(msg.SigKey)] {
			return "⚠ cancelled key", th.Red, true
		}
		switch {
		case !pinned:
			if owner := j.keyOwner(msg.SigKey); owner != "" && j.ix.canonical(owner) != j.ix.canonical(msg.Sender) {
				return "⚠ signed with " + owner + "'s key", th.Red, true
			}
			if other := j.namesake(msg.Sender, msg.SigKey); other != "" {
				return "⚠ another " + other + " has a different key", th.Red, true
			}
			return "signed (not yet trusted)", th.Yellow, false
		case bytes.Equal(p.Key[:], msg.SigKey):
			return "✓ verified", th.Green, true
		}
		return "⚠ not " + msg.Sender + "'s trusted key", th.Red, true
	case store.SigBad:
		return "⚠ invalid signature", th.Red, true
	case store.SigUnknown:
		if pinned {
			return "⚠ not " + msg.Sender + "'s trusted key", th.Red, true
		}
		return "signed (unknown sender key)", th.Yellow, false
	case store.SigStale:
		return "⚠ repeated old signature", th.Red, true
	case store.SigRadioOnly:
		return "⚠ signed by radio only", th.Red, true
	case store.SigRevoked:
		return "⚠ cancelled key", th.Red, true
	}
	if pinned && msg.Convo.IsChannel() && msg.RecvAt.After(p.At) && j.now.Sub(msg.RecvAt) > sigWait {
		return "⚠ not signed · " + msg.Sender + " usually signs", th.Red, true
	}
	return "", th.Text, false
}

func sigKey(idx int, ts uint32) string { return fmt.Sprintf("%d|%d", idx, ts) }

// signatureSummary is the Packets screen's line for a signature: the message it signs and the verdict, as
// they stand now.
func (m *Model) signatureSummary(dec packets.Decoded) string {
	d := dec.Signature
	ch, found := m.packetChannel(dec)
	msg, ok := m.chats.signedMsgs[sigKey(ch.Idx, d.TS)]
	if !found || !ok {
		return fmt.Sprintf("%s · signature from key %s (message wasn't received)", dec.Channel, radio.KeyHex(d.KeyID[:4]))
	}
	verdict, _, _ := m.sigVerdict(msg)
	return fmt.Sprintf("%s · signature for %s: %s · %s", dec.Channel, untrusted.Line(msg.Sender), untrusted.Line(msg.Text), verdict)
}

// roomAuthor describes who the room server says wrote a post: the 4 key bytes it names them by, which don't
// prove anything, and a warning when more than one known key starts with them.
func (m *Model) roomAuthor(msg store.Message) string {
	th := m.th
	out := th.Paint(th.Dim, false, " · room post")
	if len(msg.Author) != 4 {
		return out
	}
	hex := radio.KeyHex(msg.Author)
	out += th.Paint(th.Dim, false, " · ID "+hex)
	if n := m.names().shared[[4]byte(msg.Author)]; n > 1 {
		out += th.Paint(th.Dim, false, " · ") + th.Paint(th.Red, true, fmt.Sprintf("⚠ %d radios share ID %s", n, hex))
	}
	return out
}

func (m *Model) keyOwner(key []byte) string { return m.judge().keyOwner(key) }

// keyOwner is the name of the contact or heard node with a key, if any.
func (j judge) keyOwner(key []byte) string {
	if len(key) != 32 {
		return ""
	}
	return j.ix.owner[[32]byte(key)]
}

// pinPicked pins the key a picked message was signed with to its sender's name. Replacing a pin is a
// separate key, since that's what an impersonator would want you to do.
func (m *Model) pinPicked(msg store.Message) {
	if msg.Sig != store.SigValid || len(msg.SigKey) != 32 || msg.Out {
		m.fail("TRUST  only a message with a valid signature can be trusted")
		return
	}
	key := [32]byte(msg.SigKey)
	if m.sigKeys().revoked[key] {
		m.fail("TRUST  this key was cancelled by its owner and can't be trusted")
		return
	}
	p, pinned := m.pinOf(msg.Sender)
	like, _, looks := m.lookalike(msg.Sender)
	switch {
	case pinned && bytes.Equal(p.Key[:], msg.SigKey):
		m.unpin(msg.Sender)
	case pinned:
		m.ask(msg.Sender+" already has a different trusted key. Replace it only if you're sure this is really them?", "replace", func() tea.Cmd {
			m.pin(msg.Sender, key)
			return nil
		})
	case m.keyOwner(msg.SigKey) != "" && m.names().canonical(m.keyOwner(msg.SigKey)) != m.names().canonical(msg.Sender):
		owner := m.keyOwner(msg.SigKey)
		m.ask("That key belongs to "+owner+". Trust it for "+msg.Sender+" anyway (letting them post as "+msg.Sender+")?", "trust", func() tea.Cmd {
			m.pin(msg.Sender, key)
			return nil
		})
	case looks:
		m.ask(msg.Sender+" looks like "+like+", who you already trust. Trust this key for "+msg.Sender+" as well?", "trust", func() tea.Cmd {
			m.pin(msg.Sender, key)
			return nil
		})
	case m.namesake(msg.Sender, msg.SigKey) != "":
		m.ask("Another "+m.namesake(msg.Sender, msg.SigKey)+" has a different key. Trust this one if you're sure it's really them?", "trust", func() tea.Cmd {
			m.pin(msg.Sender, key)
			return nil
		})
	default:
		m.pin(msg.Sender, key)
	}
}
