package packets

import (
	"crypto/ed25519"
	"crypto/sha256"
	"strings"
	"testing"

	meshcore "github.com/OwlShack/meshcore-go"

	"github.com/verdantran/meshcore-tui/internal/mapview"
	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/signing"
)

func build(t *testing.T, route, typ byte, path, payload []byte) []byte {
	t.Helper()
	p := &meshcore.Packet{Header: meshcore.MakeHeader(route, typ, 0), PathLength: meshcore.MakePathLen(1, uint8(len(path))), Path: path, Payload: payload}
	raw, err := p.ToBytes()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// checkSpans makes sure fields tile the packet in order without gaps or overlaps.
func checkSpans(t *testing.T, d Decoded) {
	t.Helper()
	at := 0
	for _, f := range d.Fields {
		if f.Start != at || f.End <= f.Start || f.End > len(d.Raw) {
			t.Fatalf("field %q spans [%d,%d), expected to start at %d (len %d)", f.Name, f.Start, f.End, at, len(d.Raw))
		}
		at = f.End
	}
	if at != len(d.Raw) {
		t.Fatalf("fields end at %d of %d bytes", at, len(d.Raw))
	}
}

var dundry = radio.Contact{Key: [32]byte{0xA3, 1}, Name: "Dundry", Type: radio.TypeRepeater}
var kelston = radio.Contact{Key: [32]byte{0x5F, 1}, Name: "Kelston", Type: radio.TypeRepeater}
var lansdown = radio.Contact{Key: [32]byte{0x5F, 2}, Name: "Lansdown", Type: radio.TypeRepeater}

func TestAdvertSignedAndDecoded(t *testing.T) {
	seed := sha256.Sum256([]byte("node"))
	id := meshcore.NewLocalIdentityFromSeed([ed25519.SeedSize]byte(seed))
	adv, err := meshcore.NewAdvert(id, meshcore.AdvertAppData{Type: "REPEATER", Name: "Dundry", Lat: 51399000, Lon: -2639000, HasLocation: true}, 1760000000)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := adv.ToBytes()
	raw := build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAdvert, []byte{0xA3, 0x5F}, payload)
	d := Decode(raw, Book{Contacts: []radio.Contact{dundry, kelston, lansdown}})
	if d.Err != nil || !d.SigOK || d.Name != "Dundry" || d.Lat != 51.399 {
		t.Fatalf("advert = %+v", d)
	}
	checkSpans(t, d)
	if !strings.Contains(d.Summary, "Dundry · repeater · 51.3990, -2.6390") {
		t.Errorf("summary = %q", d.Summary)
	}
	if path := d.Fields[2].Value; path != "Dundry → 5F (Kelston or Lansdown)" {
		t.Errorf("path = %q", path)
	}
	// Tamper with the timestamp: the signature no longer holds.
	bad := append([]byte(nil), raw...)
	bad[len(raw)-len(payload)+33] ^= 0xFF
	if d := Decode(bad, Book{}); d.SigOK || !strings.Contains(d.Summary, "BAD SIGNATURE") {
		t.Errorf("tampered advert = %q", d.Summary)
	}
}

func TestChannelDecrypt(t *testing.T) {
	psk := meshcore.DeriveHashtagPSK("#bristol")
	gt, err := (&meshcore.GroupTextPayload{Timestamp: 1760000000, Sender: "Carol", Text: "Purdown is back"}).Encrypt(meshcore.DeriveChannelHash(psk), psk[:])
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := gt.ToBytes()
	raw := build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeGrpTxt, []byte{0xA3}, payload)

	with := Decode(raw, Book{Channels: []radio.Channel{{Idx: 1, Name: "#bristol", Secret: psk}}})
	if !with.Decrypted || with.Summary != "#bristol · Carol: Purdown is back" {
		t.Fatalf("with the key: %+v", with.Summary)
	}
	checkSpans(t, with)
	without := Decode(raw, Book{})
	if without.Decrypted || !strings.Contains(without.Summary, "no key") {
		t.Fatalf("without the key: %q", without.Summary)
	}
}

// Names can repeat, so the channel that decrypted a packet is named by slot and secret; this private
// "Public" even shares the real one's 1-byte hash.
func TestChannelDecryptNamesTheChannel(t *testing.T) {
	public := [16]byte(meshcore.PublicChannel().PSK)
	var private [16]byte
	for i := 0; meshcore.DeriveChannelHash(private) != meshcore.DeriveChannelHash(public); i++ {
		sum := sha256.Sum256([]byte{byte(i), byte(i >> 8)})
		private = [16]byte(sum[:16])
	}
	book := Book{Channels: []radio.Channel{{Idx: 0, Name: "Public", Secret: public}, {Idx: 3, Name: "Public", Secret: private}}}
	for _, want := range book.Channels {
		gt, err := (&meshcore.GroupTextPayload{Timestamp: 1760000000, Sender: "Carol", Text: "hi"}).Encrypt(meshcore.DeriveChannelHash(want.Secret), want.Secret[:])
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := gt.ToBytes()
		d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeGrpTxt, nil, payload), book)
		if !d.Decrypted || d.ChannelIdx != want.Idx || d.ChannelSecret != want.Secret {
			t.Errorf("decrypted by slot %d, want %d", d.ChannelIdx, want.Idx)
		}
	}
}

func TestOtherTypesAndMalformed(t *testing.T) {
	book := Book{Self: [32]byte{0xC0}, Contacts: []radio.Contact{dundry}}
	msg := build(t, meshcore.RouteTypeDirect, meshcore.PayloadTypeTxtMsg, []byte{0xA3}, append([]byte{0xC0, 0xA3, 1, 2}, make([]byte, 16)...))
	if d := Decode(msg, book); d.Summary != "encrypted direct message · 16 B · addressed to your hash" {
		t.Errorf("text message = %q", d.Summary)
	} else {
		checkSpans(t, d)
	}
	ack := build(t, meshcore.RouteTypeDirect, meshcore.PayloadTypeAck, nil, []byte{0x33, 0x1A, 0x2E, 0x9F})
	if d := Decode(ack, book); d.Summary != "delivery receipt 9F2E1A33" {
		t.Errorf("ack = %q", d.Summary)
	} else {
		checkSpans(t, d)
	}
	tr, _ := (&meshcore.Trace{Tag: 7, PathHashes: []byte{0xA3, 0xC0}}).ToBytes()
	if d := Decode(build(t, meshcore.RouteTypeDirect, meshcore.PayloadTypeTrace, nil, tr), book); d.Summary != "trace via Dundry → me" {
		t.Errorf("trace = %q", d.Summary)
	} else {
		checkSpans(t, d)
	}
	if d := Decode([]byte{0x15}, book); d.Err == nil || !strings.HasPrefix(d.Summary, "malformed") {
		t.Errorf("one byte = %+v", d)
	}
	// Same payload by two routes: the packet hash ignores the path, so duplicates group.
	a := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAck, []byte{0xA3}, []byte{1, 2, 3, 4}), book)
	b := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAck, []byte{0x5F, 0xA3}, []byte{1, 2, 3, 4}), book)
	if a.Hash != b.Hash {
		t.Error("the same packet heard by two routes should share a hash")
	}
}

func TestEveryPayloadType(t *testing.T) {
	book := Book{Self: [32]byte{0xC0}, Contacts: []radio.Contact{dundry}}
	addressed := append([]byte{0xA3, 0xC0, 9, 9}, make([]byte, 16)...)
	anon := append(append([]byte{0xA3}, make([]byte, 32)...), append([]byte{1, 2}, make([]byte, 16)...)...)
	discover := (meshcore.NewDiscoverRequest(meshcore.DiscoverRequest{Tag: 1}))
	discoverBytes, _ := discover.ToBytes()
	reply := meshcore.NewDiscoverResponse(meshcore.DiscoverResponse{Tag: 1}, true)
	replyBytes, _ := reply.ToBytes()
	for _, c := range []struct {
		route, typ byte
		payload    []byte
		want       string
	}{
		{meshcore.RouteTypeFlood, meshcore.PayloadTypePath, addressed, "encrypted route reply · 16 B · sent from your hash"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeReq, addressed, "encrypted request · 16 B · sent from your hash"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeResponse, addressed, "encrypted response · 16 B · sent from your hash"},
		{meshcore.RouteTypeFlood, meshcore.PayloadTypeAnonReq, anon, "encrypted anonymous request · 16 B"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeControl, discoverBytes, "neighbour discovery request"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeControl, replyBytes, "neighbour discovery reply"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeControl, []byte{0x30, 1}, "control subtype 3"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeMultiPart, []byte{1, 2, 3}, "multi_part · 3 B"},
		{meshcore.RouteTypeDirect, meshcore.PayloadTypeRawCustom, []byte{1, 2}, "raw_custom · 2 B"},
	} {
		d := Decode(build(t, c.route, c.typ, nil, c.payload), book)
		if d.Summary != c.want {
			t.Errorf("%s: %q, want %q", d.Type, d.Summary, c.want)
			continue
		}
		checkSpans(t, d)
	}
}

func TestMalformedPayloads(t *testing.T) {
	for typ, want := range map[byte]string{
		meshcore.PayloadTypeAdvert:  "advert, malformed",
		meshcore.PayloadTypeGrpTxt:  "channel message, malformed",
		meshcore.PayloadTypeTxtMsg:  "direct message (truncated)",
		meshcore.PayloadTypeTrace:   "trace, malformed",
		meshcore.PayloadTypeAnonReq: "anonymous request, malformed",
	} {
		d := Decode(build(t, meshcore.RouteTypeFlood, typ, nil, []byte{1}), Book{})
		if !strings.HasPrefix(d.Summary, want) {
			t.Errorf("type %d: %q, want %q", typ, d.Summary, want)
		}
	}
	if d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeControl, nil, nil), Book{}); d.Summary != "control, malformed" {
		t.Errorf("empty control = %q", d.Summary)
	}
}

func TestChannelEdgeCases(t *testing.T) {
	psk := meshcore.DeriveHashtagPSK("#bristol")
	hash := meshcore.DeriveChannelHash(psk)
	// Group data on a known channel isn't text, so it isn't decrypted.
	data := build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeGrpData, nil, append([]byte{hash, 1, 2}, make([]byte, 16)...))
	if d := Decode(data, Book{Channels: []radio.Channel{{Name: "#bristol", Secret: psk}}}); d.Summary != "#bristol · 16 B of data" {
		t.Errorf("group data = %q", d.Summary)
	}
	// A matching hash with the wrong secret (a hash collision) can't decrypt.
	junk := build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeGrpTxt, nil, append([]byte{hash, 1, 2}, make([]byte, 16)...))
	if d := Decode(junk, Book{Channels: []radio.Channel{{Name: "#bristol", Secret: psk}}}); d.Decrypted || d.Summary != "#bristol · 16 B, can't decrypt" {
		t.Errorf("collision = %q", d.Summary)
	}
	// Transport-routed packets carry region codes.
	p := &meshcore.Packet{Header: meshcore.MakeHeader(meshcore.RouteTypeTransportFlood, meshcore.PayloadTypeAck, 0), TransportCode1: 0x1234,
		PathLength: meshcore.MakePathLen(2, 1), Path: []byte{0xA3, 0x01}, Payload: []byte{1, 2, 3, 4}}
	raw, _ := p.ToBytes()
	d := Decode(raw, Book{})
	if !d.HasTransport || d.Fields[1].Name != "transport codes" || d.HashSize != 2 || d.Fields[3].Value != "A301" {
		t.Errorf("transport packet = %+v", d.Fields)
	}
	checkSpans(t, d)
	// An advert with no name, type or location still decodes.
	seed := sha256.Sum256([]byte("anon"))
	adv, _ := meshcore.NewAdvert(meshcore.NewLocalIdentityFromSeed([ed25519.SeedSize]byte(seed)), meshcore.AdvertAppData{}, 1)
	payload, _ := adv.ToBytes()
	if d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAdvert, nil, payload), Book{}); d.Summary != "unnamed · unknown type" {
		t.Errorf("bare advert = %q", d.Summary)
	}
}

// Traffic between other people names nobody, and its address bytes are masked wherever they're shown.
func TestOthersPrivateTrafficIsNotNamed(t *testing.T) {
	alice := radio.Contact{Key: [32]byte{0x3A}, Name: "Alice"}
	book := Book{Self: [32]byte{0xC0, 0x01}, Contacts: []radio.Contact{dundry, alice}}
	between := append([]byte{0xA3, 0x3A, 9, 9}, make([]byte, 16)...)
	for _, typ := range []byte{meshcore.PayloadTypeTxtMsg, meshcore.PayloadTypePath, meshcore.PayloadTypeReq, meshcore.PayloadTypeResponse} {
		d := Decode(build(t, meshcore.RouteTypeDirect, typ, []byte{0x1E}, between), book)
		all := d.Summary
		for _, f := range d.Fields {
			all += " " + f.Value
		}
		if strings.Contains(all, "Dundry") || strings.Contains(all, "Alice") || strings.Contains(all, "your hash") {
			t.Errorf("%s names someone: %s", d.Type, all)
		}
		masked := d.MaskedHex()
		at := strings.Index(masked, "····")
		if at < 0 || strings.Contains(masked, "a33a") || !d.Hidden(at/2) {
			t.Errorf("%s: addresses not masked: %s", d.Type, masked)
		}
	}

	// An anonymous request carries the sender's real public key, so it's hidden unless it's ours.
	someone := append(append([]byte{0xA3}, bytesOf(0x77, 32)...), append([]byte{1, 2}, make([]byte, 16)...)...)
	d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAnonReq, nil, someone), book)
	if !strings.Contains(d.MaskedHex(), strings.Repeat("··", 33)) || strings.Contains(d.MaskedHex(), "7777") {
		t.Errorf("anonymous sender shown: %s", d.MaskedHex())
	}
	ours := append(append([]byte{0xA3}, book.Self[:]...), append([]byte{1, 2}, make([]byte, 16)...)...)
	if d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAnonReq, nil, ours), book); !strings.HasSuffix(d.Summary, "sent by you") || d.Hidden(3) {
		t.Errorf("our own anonymous request = %q", d.Summary)
	}
	toUs := append(append([]byte{0xC0}, bytesOf(0x77, 32)...), append([]byte{1, 2}, make([]byte, 16)...)...)
	if d := Decode(build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeAnonReq, nil, toUs), book); !strings.Contains(d.Summary, "addressed to your hash") {
		t.Errorf("to us = %q", d.Summary)
	}
	if d := Decode(build(t, meshcore.RouteTypeDirect, meshcore.PayloadTypeTxtMsg, nil, between), Book{}); d.Hidden(0) || !strings.Contains(d.MaskedHex(), "····") {
		t.Error("with no identity of our own, nothing matches")
	}
}

func bytesOf(b byte, n int) []byte { return []byte(strings.Repeat(string([]byte{b}), n)) }

func channelData(t *testing.T, psk [16]byte, dataType uint16, data []byte) []byte {
	t.Helper()
	plain, _ := meshcore.BuildGroupDataPayload(meshcore.GroupDataPayload{DataType: dataType, Data: data})
	gd, err := meshcore.NewGroupData(meshcore.DeriveChannelHash(psk), psk[:], plain)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := gd.ToBytes()
	return build(t, meshcore.RouteTypeFlood, meshcore.PayloadTypeGrpData, []byte{0xA3}, payload)
}

func TestChannelDatagrams(t *testing.T) {
	psk := meshcore.DeriveHashtagPSK("#bristol")
	book := Book{Channels: []radio.Channel{{Idx: 1, Name: "#bristol", Secret: psk}}}
	sig := signing.Datagram{KeyID: [8]byte{0xAB, 0xCD, 1, 2, 3, 4, 5, 6}, TS: 1760000000}
	sig.Sig[0] = 0x5A

	d := Decode(channelData(t, psk, signing.DataType, sig.Bytes()), book)
	checkSpans(t, d)
	if d.Type != "GRP_DATA" || !d.Decrypted || d.Channel != "#bristol" || d.Signature == nil || *d.Signature != sig {
		t.Fatalf("signature = %+v", d)
	}
	if !strings.Contains(d.Summary, "#bristol · signature by key AB CD 01 02") {
		t.Errorf("summary = %q", d.Summary)
	}
	names := map[string]string{}
	for _, f := range d.Fields {
		names[f.Name] = f.Value
	}
	if v := names["ciphertext, decrypted"]; !strings.Contains(v, "key AB CD 01 02 03 04 05 06") || !strings.Contains(v, "2025-10-09 08:53:20 UTC") || !strings.Contains(v, "5A 00") {
		t.Errorf("fields = %v", names)
	}

	// Another kind of datagram, one that isn't a signature, and one on a channel we don't hold.
	other := Decode(channelData(t, psk, 0x1234, []byte("hello")), book)
	if other.Signature != nil || other.DataType != 0x1234 || !strings.Contains(other.Summary, "data type 0x1234 · 5 B") {
		t.Errorf("other data = %+v", other)
	}
	if junk := Decode(channelData(t, psk, signing.DataType, []byte("MC1 too short")), book); junk.Signature != nil {
		t.Error("not a signature")
	}
	if far := Decode(channelData(t, meshcore.DeriveHashtagPSK("#elsewhere"), signing.DataType, sig.Bytes()), book); far.Decrypted || far.Signature != nil {
		t.Error("a channel we don't hold")
	}
}

// Two repeaters share a first key byte: a 2-byte path tells them apart, and a 1-byte one is a guess by where
// they are, or both names when nothing places them.
func TestPathHopsSharingAFirstByte(t *testing.T) {
	path := func(size uint8, hops ...byte) []byte {
		p := &meshcore.Packet{Header: meshcore.MakeHeader(meshcore.RouteTypeFlood, meshcore.PayloadTypeAck, 0),
			PathLength: meshcore.MakePathLen(size, uint8(len(hops))/size), Path: hops, Payload: []byte{1, 2, 3, 4}}
		raw, _ := p.ToBytes()
		return raw
	}
	book := Book{Contacts: []radio.Contact{dundry, kelston, lansdown}}
	d := Decode(path(2, 0xA3, 0x01, 0x5F, 0x02), book)
	if got := d.Fields[2].Value; got != "Dundry → Lansdown" {
		t.Errorf("2-byte path = %q", got)
	}
	if len(d.Hops) != 2 || d.Hops[1].Key != lansdown.Key || d.Hops[1].Guess {
		t.Errorf("2-byte hops = %+v", d.Hops)
	}
	if got := Decode(path(1, 0xA3, 0x5F), book).Fields[2].Value; got != "Dundry → 5F (Kelston or Lansdown)" {
		t.Errorf("1-byte path, nothing placed = %q", got)
	}

	placed := book
	placed.Contacts = []radio.Contact{dundry, kelston, lansdown}
	placed.Contacts[0].Lat, placed.Contacts[0].Lon = 51.399, -2.639
	placed.Contacts[1].Lat, placed.Contacts[1].Lon = 51.399, -2.431
	placed.Contacts[2].Lat, placed.Contacts[2].Lon = 52.9, -1.2 // far off the route
	placed.Nodes = append([]mapview.Node{{Name: "me", Kind: mapview.KindSelf, Pos: mapview.LatLon{Lat: 51.44, Lon: -2.5}}}, placed.nodes()[1:]...)
	d = Decode(path(1, 0xA3, 0x5F), placed)
	if got := d.Fields[2].Value; got != "Dundry → Kelston?" {
		t.Errorf("1-byte path, placed = %q", got)
	}
	if !d.Hops[1].Guess || d.Hops[1].Key != kelston.Key {
		t.Errorf("1-byte hops = %+v", d.Hops)
	}

	tr, _ := (&meshcore.Trace{Tag: 7, Flags: 1, PathHashes: []byte{0x5F, 0x01, 0xA3, 0x01}}).ToBytes()
	if d := Decode(build(t, meshcore.RouteTypeDirect, meshcore.PayloadTypeTrace, nil, tr), book); d.Summary != "trace via Kelston → Dundry" {
		t.Errorf("2-byte trace = %q", d.Summary)
	}
}
