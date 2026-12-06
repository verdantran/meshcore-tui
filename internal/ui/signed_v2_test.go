package ui

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/config"
	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/signing"
	"github.com/verdantran/meshcore-tui/internal/store"
)

func (s signer) binding(radioKey signer, ts uint32) []byte {
	b := signing.Binding{Key: s.pub, TS: ts}
	copy(b.Sig[:], ed25519.Sign(radioKey.priv, signing.BindInput(radioKey.pub, s.pub, ts)))
	return b.Bytes()
}

func (s signer) datagramV2(radioKey [32]byte, channel string, ts uint32, text string) []byte {
	d := signing.DatagramV2{TS: ts, KeyID: [8]byte(s.pub[:8])}
	copy(d.Sig[:], ed25519.Sign(s.priv, signing.CanonicalV2(radioKey, channel, ts, text)))
	return d.Bytes()
}

func (s signer) revocation(ts uint32) []byte {
	r := signing.Revocation{Key: s.pub, TS: ts}
	copy(r.Sig[:], ed25519.Sign(s.priv, signing.RevokeInput(s.pub, ts)))
	return r.Bytes()
}

func TestSignedV2(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	zedRadio, zedKey, thief := newSigner("zed radio"), newSigner("zed signing key"), newSigner("thief")
	h.m.contacts.heard = append(h.m.contacts.heard, heardNode{radio.Contact{Key: zedRadio.pub, Name: "Zed"}, h.clk.t})
	h.openConvo("#bristol")
	idx := 1
	now := func() uint32 { return uint32(h.clk.t.Unix()) }

	// Without the binding, the signing key is unknown.
	ts := h.say(idx, "Zed", "meet at the hill")
	h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", ts, "meet at the hill"))
	if m := h.lastMessage(); m.Sig != store.SigUnknown {
		t.Fatalf("no binding = %+v", m.Sig)
	}

	// The radio vouches for the key; the next post verifies, and the key recorded is the signing key.
	h.datagram(idx, zedKey.binding(zedRadio, now()))
	h.clk.t = h.clk.t.Add(time.Minute)
	ts = h.say(idx, "Zed", "on my way")
	h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", ts, "on my way"))
	if m := h.lastMessage(); m.Sig != store.SigValid || [32]byte(m.SigKey) != zedKey.pub {
		t.Fatalf("v2 = %+v", m)
	}
	h.m.pin("Zed", zedKey.pub)

	// A signature naming another radio fails: a binding can't be borrowed.
	h.clk.t = h.clk.t.Add(time.Minute)
	ts = h.say(idx, "Zed", "borrowed")
	h.datagram(idx, zedKey.datagramV2(thief.pub, "#bristol", ts, "borrowed"))
	if m := h.lastMessage(); m.Sig != store.SigBad {
		t.Fatalf("other radio = %+v", m.Sig)
	}

	// Someone with Zed's radio binds a key of their own: valid, but not the pinned key.
	h.datagram(idx, thief.binding(zedRadio, now()))
	h.clk.t = h.clk.t.Add(time.Minute)
	ts = h.say(idx, "Zed", "send money")
	h.datagram(idx, thief.datagramV2(zedRadio.pub, "#bristol", ts, "send money"))
	if m := h.lastMessage(); m.Sig != store.SigValid || [32]byte(m.SigKey) != thief.pub || !strings.Contains(h.screen(), "⚠ not Zed's trusted key") {
		t.Fatalf("thief's key = %+v\n%s", m, h.screen())
	}

	// The radio's own (v1) signature now proves only the radio.
	h.clk.t = h.clk.t.Add(time.Minute)
	ts = h.say(idx, "Zed", "radio says hi")
	h.datagram(idx, zedRadio.datagram("#bristol", ts, "radio says hi"))
	if m := h.lastMessage(); m.Sig != store.SigRadioOnly || !strings.Contains(h.screen(), "signed by radio only") {
		t.Fatalf("v1 from a v2 radio = %+v\n%s", m.Sig, h.screen())
	}

	// A forged revocation is ignored; the real one sticks, even against a newer binding.
	h.datagram(idx, signing.Revocation{Key: zedKey.pub, TS: now()}.Bytes())
	if h.m.sigKeys().revoked[zedKey.pub] {
		t.Fatal("unsigned revocation accepted")
	}
	h.datagram(idx, zedKey.revocation(now()))
	h.datagram(idx, zedKey.binding(zedRadio, now()+10))
	h.clk.t = h.clk.t.Add(time.Minute)
	ts = h.say(idx, "Zed", "after revoking")
	h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", ts, "after revoking"))
	if m := h.lastMessage(); m.Sig != store.SigRevoked || !strings.Contains(h.screen(), "cancelled key") {
		t.Fatalf("revoked = %+v\n%s", m.Sig, h.screen())
	}
}

func TestSendingSignedV2(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cfg, _ := config.Load(t.TempDir() + "/config.toml")
	raw, err := os.ReadFile("../signing/testdata/v2-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Inputs     struct{ Passphrase string } `json:"inputs"`
		SigningPub string                      `json:"signing_pub"`
		Keyfile    json.RawMessage             `json:"keyfile"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	cfg.Messages.SigningKey = t.TempDir() + "/key.json"
	if err := os.WriteFile(cfg.Messages.SigningKey, v.Keyfile, 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.opt.Config = cfg
	h.openConvo("#bristol")
	h.keys("S")
	h.key(tea.KeyEnter)
	h.keys("hello all")
	h.key(tea.KeyEnter)
	if !strings.Contains(h.screen(), "passphrase ▸") || h.lastMessage().Text == "hello all" {
		t.Fatalf("asks for the passphrase before sending:\n%s", h.screen())
	}

	// A wrong passphrase asks again; nothing is sent.
	h.keys("not the right words")
	h.key(tea.KeyEnter)
	h.until("refused", func() bool { return h.m.chats.unlock != nil && h.m.chats.unlock.err != "" })
	if h.lastMessage().Text == "hello all" {
		t.Fatal("sent with a wrong passphrase")
	}

	// The right one sends it, signed with the v2 key, after the radio vouches for that key.
	h.keys(v.Inputs.Passphrase)
	h.key(tea.KeyEnter)
	h.until("signed v2", func() bool {
		m := h.lastMessage()
		return m.Out && m.Text == "hello all" && m.Sig == store.SigValid
	})
	pub, _ := hex.DecodeString(v.SigningPub)
	if m := h.lastMessage(); !bytes.Equal(m.SigKey, pub) {
		t.Errorf("signed with %x, want the key file's key", m.SigKey)
	}
	if !h.m.hasV2(h.m.ready.Self.PubKey) {
		t.Errorf("our binding isn't kept: %+v", h.m.sigKeys().binds)
	}
	if h.m.chats.bindSent[1].Sub(h.clk.t) < bindEvery-time.Minute {
		t.Errorf("binding marked sent until %v, want a day on", h.m.chats.bindSent[1])
	}

	// A failed signed message sent again asks for the passphrase and goes with the v2 key, not v1.
	cur, _ := h.m.selectedConvo()
	_, send, err := h.m.chat.Compose(cur.Convo, "try again", h.clk.t)
	if err != nil {
		t.Fatal(err)
	}
	failed, _, _ := h.m.chat.Result(send, radio.Sent{}, errors.New("no airtime"))
	failed.Out, failed.Text, failed.Convo = true, "try again", cur.Convo
	h.m.retry(failed)
	if h.m.chats.unlock == nil || h.m.chats.unlock.retry == nil {
		t.Fatalf("retrying on a signed channel with a key file doesn't ask for the passphrase:\n%s", h.screen())
	}
	h.keys(v.Inputs.Passphrase)
	h.key(tea.KeyEnter)
	h.until("retried v2", func() bool { m := h.lastMessage(); return m.Text == "try again" && m.Sig == store.SigValid })
	if m := h.lastMessage(); !bytes.Equal(m.SigKey, pub) {
		t.Errorf("retry signed with %x, want the key file's key", m.SigKey)
	}

	// Esc at the prompt gives the message back to edit.
	h.keys("second")
	h.key(tea.KeyEnter)
	h.key(tea.KeyEscape)
	if h.m.chats.unlock != nil || h.m.chats.input.text != "second" {
		t.Errorf("esc: unlock=%v input=%q", h.m.chats.unlock, h.m.chats.input.text)
	}
}

func TestSignedV2Attacks(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	zedRadio, zedKey, evilRadio, junk := newSigner("zed radio"), newSigner("zed signing key"), newSigner("evil radio"), newSigner("junk")
	for _, c := range []radio.Contact{{Key: zedRadio.pub, Name: "Zed"}, {Key: evilRadio.pub, Name: "Evil"}} {
		h.m.contacts.heard = append(h.m.contacts.heard, heardNode{c, h.clk.t})
	}
	h.openConvo("#bristol")
	idx := 1
	now := func() uint32 { return uint32(h.clk.t.Unix()) }
	signed := func(text string) store.Sig {
		h.clk.t = h.clk.t.Add(time.Minute)
		ts := h.say(idx, "Zed", text)
		h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", ts, text))
		return h.lastMessage().Sig
	}
	h.datagram(idx, zedKey.binding(zedRadio, now()))
	if s := signed("first"); s != store.SigValid {
		t.Fatalf("first = %v", s)
	}

	// Binding a copy of Zed's public key to another radio, now or far ahead, doesn't stop Zed's signatures.
	h.datagram(idx, zedKey.binding(evilRadio, now()))
	h.datagram(idx, zedKey.binding(evilRadio, now()+10*365*86400))
	if s := signed("still mine"); s != store.SigValid {
		t.Fatalf("after a takeover attempt = %v", s)
	}

	// Nor do more copies than a key keeps: Zed's binding is proven, so it stays.
	for i := range 20 {
		r := newSigner("spam radio " + string(rune('a'+i)))
		h.m.contacts.heard = append(h.m.contacts.heard, heardNode{radio.Contact{Key: r.pub, Name: "spam"}, h.clk.t})
		h.datagram(idx, zedKey.binding(r, now()))
	}
	if n := len(h.m.sigKeys().binds); n > 8 {
		t.Errorf("%d bindings kept for one key", n)
	}
	if s := signed("after the spam"); s != store.SigValid {
		t.Fatalf("after binding spam = %v", s)
	}

	// A message captured and sent again two hours on, to someone who missed it, is a replay.
	sent := h.clk.t.Add(time.Minute)
	h.clk.t = sent.Add(2 * time.Hour)
	h.m.Update(eventMsg{radio.Incoming{At: h.clk.t, SentAt: sent, Channel: true, ChannelIdx: idx, Hops: 1, Text: "Zed: come now"}})
	h.settle()
	h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", uint32(sent.Unix()), "come now"))
	if m := h.lastMessage(); m.Text != "come now" || m.Sig != store.SigStale {
		t.Fatalf("replay = %q %v", m.Text, m.Sig)
	}

	// A throwaway key revoking itself is ignored.
	h.datagram(idx, junk.revocation(now()))
	if h.m.sigKeys().revoked[junk.pub] {
		t.Error("revocation of a key nobody bound was kept")
	}

	// A month without hearing the binding, the radio's own signature counts again.
	if !h.m.hasV2(zedRadio.pub) {
		t.Fatal("zed's radio should have a live binding")
	}

	// Pinning Zed's v2 key flags a message signed with that key under another name.
	h.m.pin("Zed", zedKey.pub)
	h.clk.t = h.clk.t.Add(time.Minute)
	ts := h.say(idx, "Mallory", "impersonated")
	h.datagram(idx, zedKey.datagramV2(zedRadio.pub, "#bristol", ts, "impersonated"))
	if badge, _, _ := h.m.sigVerdict(h.lastMessage()); !strings.Contains(badge, "signed with Zed's key") {
		t.Errorf("v2 key under another name = %q", badge)
	}

	// Revoking Zed's v2 key turns previously stored SigValid messages into cancelled key,
	// and blocks pinning the revoked key.
	prevValid := h.lastMessage()
	h.datagram(idx, zedKey.revocation(now()))
	if badge, _, _ := h.m.sigVerdict(prevValid); !strings.Contains(badge, "cancelled key") {
		t.Errorf("previously valid message after revocation = %q", badge)
	}
	h.m.pinPicked(prevValid)
	if !strings.Contains(plainLog(h), "cancelled by its owner") {
		t.Errorf("pinPicked should refuse revoked key:\n%s", plainLog(h))
	}

	// Unproven v2 bindings from another radio cannot spoof ix.owner for a new v2 key.
	aliceRadio, aliceKey := newSigner("alice radio"), newSigner("alice v2 key")
	h.m.contacts.heard = append(h.m.contacts.heard, heardNode{radio.Contact{Key: aliceRadio.pub, Name: "AliceV2"}, h.clk.t})
	h.datagram(idx, aliceKey.binding(evilRadio, now())) // unproven binding by Evil
	h.datagram(idx, aliceKey.binding(aliceRadio, now()))
	h.clk.t = h.clk.t.Add(time.Minute)
	ts2 := h.say(idx, "AliceV2", "real v2 msg")
	h.datagram(idx, aliceKey.datagramV2(aliceRadio.pub, "#bristol", ts2, "real v2 msg"))
	if badge, _, _ := h.m.sigVerdict(h.lastMessage()); strings.Contains(badge, "Evil") {
		t.Errorf("unproven binding hijacked owner badge: %q", badge)
	}

	// Stolen radio cannot erase its own v2 downgrade watermark by binding, proving, and revoking 8 throwaway keys.
	for i := range 9 {
		k := newSigner(fmt.Sprintf("throwaway-%d", i))
		h.datagram(idx, k.binding(aliceRadio, now()))
		h.clk.t = h.clk.t.Add(time.Second)
		tMsg := h.say(idx, "AliceV2", fmt.Sprintf("dummy %d", i))
		h.datagram(idx, k.datagramV2(aliceRadio.pub, "#bristol", tMsg, fmt.Sprintf("dummy %d", i)))
		h.datagram(idx, k.revocation(now()))
	}
	if !h.m.hasV2(aliceRadio.pub) {
		t.Error("stolen radio erased its v2 downgrade protection via throwaway key cycling")
	}
	// Renewing a proven binding keeps the v2 watermark alive past bindLive from the original proof.
	h.clk.t = h.clk.t.Add(20 * 24 * time.Hour)
	h.m.now = h.clk.t
	h.datagram(idx, aliceKey.binding(aliceRadio, now()))
	h.clk.t = h.clk.t.Add(15 * 24 * time.Hour) // 35 days since original proof, 15 since renewal
	h.m.now = h.clk.t
	h.datagram(idx, aliceKey.revocation(now()))
	if !h.m.hasV2(aliceRadio.pub) {
		t.Error("renewed proven binding let the v2 watermark expire after 30 days")
	}
	old := now()
	h.clk.t = h.clk.t.Add(bindLive + time.Hour)
	h.m.now = h.clk.t
	if h.m.hasV2(zedRadio.pub) {
		t.Error("a binding unheard for a month still marks v1 signatures radio-only")
	}
	h.datagram(idx, zedKey.binding(zedRadio, old))
	if h.m.hasV2(zedRadio.pub) {
		t.Error("replaying a month-old binding brought it back")
	}
}
