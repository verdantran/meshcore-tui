package chat

import (
	"encoding/hex"
	"net/url"
	"reflect"
	"strings"
	"testing"

	meshcore "github.com/OwlShack/meshcore-go"

	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/store"
)

func TestPlanChannel(t *testing.T) {
	s := newService(t, 3, true)
	p, err := s.PlanChannel("#Hilltop", "", 4)
	if err != nil || p.Kind != "hashtag" || p.Channel.Name != "#Hilltop" || p.Channel.Idx != 2 ||
		p.Channel.Secret != meshcore.DeriveHashtagPSK("#Hilltop") {
		t.Fatalf("hashtag = %+v %v", p, err)
	}
	// An emoji sequence keeps its joiner, so the secret is the one other apps derive from the same name.
	if p, err := s.PlanChannel("#👩\u200d🚀crew", "", 4); err != nil || p.Channel.Name != "#👩\u200d🚀crew" ||
		p.Channel.Secret != meshcore.DeriveHashtagPSK("#👩\u200d🚀crew") {
		t.Errorf("joined emoji = %+v %v", p, err)
	}
	if p, _ := s.PlanChannel("Family", "", 4); p.Kind != "new" || p.Channel.Secret == ([16]byte{}) {
		t.Errorf("new = %+v", p)
	}
	shared := "000102030405060708090a0b0c0d0e0f"
	if p, err := s.PlanChannel("Club", shared, 4); err != nil || p.Kind != "private" || p.Channel.Secret[15] != 0x0f {
		t.Errorf("hex secret = %+v %v", p, err)
	}
	if p, err := s.PlanChannel("Club", "AAECAwQFBgcICQoLDA0ODw==", 4); err != nil || p.Channel.Secret[15] != 0x0f {
		t.Errorf("base64 secret = %+v %v", p, err)
	}
	link := ChannelLink(radio.Channel{Name: "Club & Co", Secret: strong})
	if !strings.HasPrefix(link, ChannelLinkPrefix) || !strings.Contains(link, "Club+%26+Co") {
		t.Errorf("link = %s", link)
	}
	if p, err := s.PlanChannel(link, "", 4); err != nil || p.Channel.Name != "Club & Co" || p.Kind != "private" {
		t.Errorf("from link = %+v %v", p, err)
	}
	hashLink := ChannelLink(radio.Channel{Name: "#bath", Secret: meshcore.DeriveHashtagPSK("#bath")})
	if p, _ := s.PlanChannel(hashLink, "", 4); p.Kind != "hashtag" {
		t.Errorf("hashtag link = %+v", p)
	}

	for _, c := range []struct{ name, secret, msg string }{
		{"", "", "needs a name"},
		{"#two words", "", "one word"},
		{"#", "", "one word"},
		{"Club", "zz", "32 hex characters"},
		{strings.Repeat("x", 32), "", "at most 31 characters"},
		{ChannelLinkPrefix + "name=x", "", "needs a name and a secret"},
		{ChannelLinkPrefix + "name=x&secret=00", "", "32 hex"},
		{"Copy", "", ""},
		{"public", "000102030405060708090a0b0c0d0e0f", "already have a channel called Public"},
		{"#BRISTOL", "", "already have a channel called #bristol"},
		{ChannelLink(radio.Channel{Name: "#bath", Secret: [16]byte{9}}), "", "secret isn't #bath's"},
	} {
		_, err := s.PlanChannel(c.name, c.secret, 4)
		if c.msg == "" {
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%q %q: %v", c.name, c.secret, err)
		}
	}
	// #bristol is already slot 1 in the test radio, with this secret.
	s.channels[1].Secret = meshcore.DeriveHashtagPSK("#bristol")
	if _, err := s.PlanChannel("#bristol", "", 4); err == nil || !strings.Contains(err.Error(), "already in that channel, as #bristol") {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := s.PlanChannel("#extra", "", 2); err != ErrNoSlot {
		t.Errorf("full: %v", err)
	}
}

func TestChannelChanges(t *testing.T) {
	s := newService(t, 3, true)
	s.Incoming(radio.Incoming{At: t0, Channel: true, ChannelIdx: 1, Text: "Carol: hello"})
	if err := s.ForgetChannel(1); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := s.store.Messages(s.device, store.ChannelConvo(1), 10); len(msgs) != 0 {
		t.Error("history deleted")
	}
	s.ReplaceChannels([]radio.Channel{{Idx: 0, Name: "Public"}, {Idx: 3, Name: "Family"}})
	if ch, ok := s.ChannelFor(store.ChannelConvo(3)); !ok || ch.Name != "Family" {
		t.Error("channel for a convo")
	}
	if _, ok := s.ChannelFor(store.ChannelConvo(1)); ok {
		t.Error("removed")
	}
	if saved, _ := s.store.Channels(s.device); len(saved) != 2 {
		t.Error("saved")
	}
	var pub radio.Channel
	copy(pub.Secret[:], meshcore.PublicChannel().PSK)
	if !IsPublic(pub) || IsPublic(radio.Channel{}) {
		t.Error("public")
	}
}

func TestIsOpen(t *testing.T) {
	var pub radio.Channel
	copy(pub.Secret[:], meshcore.PublicChannel().PSK)
	pub.Name = "Public"
	tag := radio.Channel{Name: "#bristol", Secret: meshcore.DeriveHashtagPSK("#bristol")}
	fake := radio.Channel{Name: "#bristol", Secret: strong} // named like a hashtag, but with a private secret
	for _, c := range []struct {
		ch   radio.Channel
		open bool
	}{{pub, true}, {tag, true}, {fake, false}, {radio.Channel{Name: "Family", Secret: strong}, false}} {
		if IsOpen(c.ch) != c.open {
			t.Errorf("%s open = %v", c.ch.Name, !c.open)
		}
	}
}

// strong is a secret with nothing guessable about it.
var strong = [16]byte{0x3a, 0x91, 0x0c, 0xe7, 0x55, 0x12, 0xb8, 0x6f, 0xd4, 0x29, 0x80, 0x4e, 0xf3, 0x17, 0xaa, 0x6b}

func TestGuessableSecretsAreOpen(t *testing.T) {
	s := newService(t, 3, true)
	pub := hex.EncodeToString(meshcore.PublicChannel().PSK)
	tagged := meshcore.DeriveHashtagPSK("#test")
	for _, c := range []struct{ name, secret, msg string }{
		{ChannelLink(radio.Channel{Name: "Family", Secret: meshcore.DeriveHashtagPSK("#Family")}), "", "#Family's"},
		{"Family", hex.EncodeToString(tagged[:]), "too easy to guess"},
		{"Test", hex.EncodeToString(tagged[:]), "#Test's"},
		{"Family", pub, "Public channel's"},
		{"Family", "00000000000000000000000000000000", "too easy to guess"},
		{"Family", "01010101010101010101010101010102", "too easy to guess"},
	} {
		if _, err := s.PlanChannel(c.name, c.secret, 4); err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%q %q: %v", c.name, c.secret, err)
		}
	}
	// One made elsewhere is judged open wherever it's shown.
	for _, ch := range []radio.Channel{
		{Name: "Family", Secret: meshcore.DeriveHashtagPSK("#family")},
		{Name: "Family", Secret: tagged},
		{Name: "#bristol", Secret: tagged},
		{Name: "Family", Secret: [16]byte{7, 7}},
	} {
		if !IsOpen(ch) || IsHashtag(ch) {
			t.Errorf("%s %x: open %v, hashtag %v", ch.Name, ch.Secret[:4], IsOpen(ch), IsHashtag(ch))
		}
	}
	if !IsHashtag(radio.Channel{Name: "#bath", Secret: meshcore.DeriveHashtagPSK("#bath")}) || IsHashtag(radio.Channel{Name: "#bath", Secret: strong}) {
		t.Error("hashtag")
	}
}

func TestChannelNamesAreCleaned(t *testing.T) {
	s := newService(t, 3, true)
	secret := hex.EncodeToString(strong[:])
	for _, name := range []string{"Public​", "Public ", "Ｐublic", "Pub‮lic", "Рublic"} {
		link := ChannelLinkPrefix + "name=" + url.QueryEscape(name) + "&secret=" + secret
		if _, err := s.PlanChannel(link, "", 4); err == nil || !strings.Contains(err.Error(), "already have a channel called Public") {
			t.Errorf("link %q: %v", name, err)
		}
		if _, err := s.PlanChannel(name, secret, 4); err == nil || !strings.Contains(err.Error(), "already have a channel called Public") {
			t.Errorf("typed %q: %v", name, err)
		}
	}
	link := ChannelLinkPrefix + "name=" + url.QueryEscape("Club\x1b[2J\nJOINED  x") + "&secret=" + secret
	if p, err := s.PlanChannel(link, "", 4); err != nil || p.Channel.Name != "Club[2J JOINED x" {
		t.Errorf("cleaned = %q %v", p.Channel.Name, err)
	}
	if _, err := s.PlanChannel(ChannelLinkPrefix+"name=%E2%80%8B&secret="+secret, "", 4); err == nil {
		t.Error("a blank name is refused")
	}
}

// A channel removed in another app can move the rest down a slot. Each channel's history goes with it,
// and the gone channel's is set aside until it's back (issue #22).
func TestHistoryFollowsChannelsBetweenSlots(t *testing.T) {
	s := newService(t, 3, true)
	tag := func(n string) [16]byte { return meshcore.DeriveHashtagPSK(n) }
	pub, jokes, ham := radio.Channel{Idx: 0, Name: "Public"}, radio.Channel{Idx: 1, Name: "#jokes", Secret: tag("#jokes")}, radio.Channel{Idx: 2, Name: "#hamradio", Secret: tag("#hamradio")}
	copy(pub.Secret[:], meshcore.PublicChannel().PSK)
	if err := s.ReplaceChannels([]radio.Channel{pub, jokes, ham}); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Carol: public", "Carol: a joke", "Carol: 73"} {
		s.Incoming(radio.Incoming{At: t0, Channel: true, ChannelIdx: i, Text: text})
	}
	texts := func(c store.Convo) []string {
		msgs, _ := s.store.Messages(s.device, c, 10)
		var out []string
		for _, m := range msgs {
			out = append(out, m.Text)
		}
		return out
	}

	// Public went, the rest moved down, and the app learns of it on connecting.
	jokes.Idx, ham.Idx = 0, 1
	if err := s.Ready(radio.Ready{Self: radio.SelfInfo{Name: "MeshCore-k4", PubKey: [32]byte{0xC0}}, ChannelList: []radio.Channel{jokes, ham}}); err != nil {
		t.Fatal(err)
	}
	if got := texts(store.ChannelConvo(0)); !reflect.DeepEqual(got, []string{"a joke"}) {
		t.Errorf("#jokes, now in slot 0, has %q", got)
	}
	if got := texts(store.ChannelConvo(1)); !reflect.DeepEqual(got, []string{"73"}) {
		t.Errorf("#hamradio, now in slot 1, has %q", got)
	}
	if got := texts(store.ChannelConvo(2)); len(got) != 0 {
		t.Errorf("the empty slot 2 has %q", got)
	}
	infos, _ := s.Conversations("")
	for _, info := range infos {
		if info.Convo.IsParked() {
			t.Errorf("set-aside history listed as %+v", info)
		}
	}
	if found, _ := s.store.Search(s.device, "public", "", 10); len(found) != 0 {
		t.Errorf("search all finds set-aside history: %+v", found)
	}

	// Public comes back, in another slot.
	pub.Idx = 2
	if err := s.ReplaceChannels([]radio.Channel{jokes, ham, pub}); err != nil {
		t.Fatal(err)
	}
	if got := texts(store.ChannelConvo(2)); !reflect.DeepEqual(got, []string{"public"}) {
		t.Errorf("Public, back in slot 2, has %q", got)
	}
}

func TestParkedChannelSecretsNeverLeakIntoExports(t *testing.T) {
	s := newService(t, 3, true)
	secret := [16]byte{0xde, 0xad, 0xbe, 0xef, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc}
	secretHex := hex.EncodeToString(secret[:])
	if strings.Contains(string(store.ParkedConvo(secret)), secretHex) {
		t.Fatalf("ParkedConvo exposes raw secret: %q", store.ParkedConvo(secret))
	}
	if got := s.Title(store.ParkedConvo(secret)); strings.Contains(got, "chx:") {
		t.Errorf("Title exposes parked convo id: %q", got)
	}

	priv := radio.Channel{Idx: 1, Name: "SecretClub", Secret: secret}
	pub := PublicChannel()
	if err := s.ReplaceChannels([]radio.Channel{pub, priv}); err != nil {
		t.Fatal(err)
	}
	s.Incoming(radio.Incoming{At: t0, Channel: true, ChannelIdx: 0, Text: "Carol: hi public"})
	s.Incoming(radio.Incoming{At: t0, Channel: true, ChannelIdx: 1, Text: "Carol: top secret"})

	// Removing SecretClub outside the app parks its history; :export all must exclude it.
	if err := s.ReplaceChannels([]radio.Channel{pub}); err != nil {
		t.Fatal(err)
	}
	// Also test a legacy raw-hex parked row in the database.
	legacy := store.LegacyParkedConvo(secret)
	if err := s.store.AddMessage(s.device, &store.Message{Convo: legacy, Sender: "Bob", Text: "legacy parked", SentAt: t0, RecvAt: t0}); err != nil {
		t.Fatal(err)
	}

	var txt, js strings.Builder
	if _, err := s.Export(&txt, "", false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Export(&js, "", true, nil); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"text": txt.String(), "json": js.String()} {
		if strings.Contains(out, secretHex) || strings.Contains(out, "chx:") || strings.Contains(out, "top secret") || strings.Contains(out, "legacy parked") {
			t.Errorf("%s export leaked parked channel data:\n%s", name, out)
		}
		if !strings.Contains(out, "hi public") {
			t.Errorf("%s export missed active channel:\n%s", name, out)
		}
	}

	// Rejoining SecretClub re-attaches both new hashed and legacy parked rows.
	priv.Idx = 2
	if err := s.ReplaceChannels([]radio.Channel{pub, priv}); err != nil {
		t.Fatal(err)
	}
	msgs, err := s.store.Messages(s.device, store.ChannelConvo(2), 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("rejoined channel should merge parked + legacy rows, got %d (%v)", len(msgs), err)
	}
}

func TestPublicCanBeRejoined(t *testing.T) {
	s := newService(t, 3, true)
	pub := PublicChannel()
	pubHex, pubB64 := hex.EncodeToString(pub.Secret[:]), "izOH6cXN6mrJ5e26oRXNcg=="
	s.channels[0].Secret = pub.Secret
	if _, err := s.PlanChannel("Public", "", 4); err == nil || !strings.Contains(err.Error(), "already in that channel, as Public") {
		t.Errorf("while in it: %v", err)
	}
	s.ReplaceChannels([]radio.Channel{{Idx: 1, Name: "#bristol", Secret: meshcore.DeriveHashtagPSK("#bristol")}})
	for _, c := range []struct{ name, secret string }{
		{"Public", ""}, {"public", ""}, {" PUBLIC ", ""}, {"Public", pubHex}, {"public", pubB64},
		{ChannelLink(radio.Channel{Name: "public", Secret: pub.Secret}), ""},
	} {
		p, err := s.PlanChannel(c.name, c.secret, 4)
		if err != nil || p.Kind != "public" || p.Channel.Name != "Public" || !IsPublic(p.Channel) || p.Channel.Idx != 0 {
			t.Errorf("%q %q = %+v %v", c.name, c.secret, p, err)
		}
	}
	other := hex.EncodeToString(strong[:])
	for _, c := range []struct{ name, secret, msg string }{
		{"Family", pubHex, "Public channel's"},
		{ChannelLink(radio.Channel{Name: "Family", Secret: pub.Secret}), "", "Public channel's"},
		{"Public", other, "pass for it"},
		{"Рublic", other, "pass for it"},
		{ChannelLink(radio.Channel{Name: "Public", Secret: strong}), "", "pass for it"},
	} {
		if _, err := s.PlanChannel(c.name, c.secret, 4); err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%q %q: %v", c.name, c.secret, err)
		}
	}
}
