package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/sim"
)

// A trip's worth of contacts: three heard 40 days ago, one a favourite, and one heard this morning.
func tripHarness(t *testing.T) *harness {
	t.Helper()
	start := time.Date(2026, 10, 14, 10, 0, 0, 0, time.UTC) // the harness's clock
	s := sim.New(5).Fast().Lossless().Quiet()
	for i, n := range []string{"Nantes 1", "Nantes 2", "Nantes 3", "Nantes Fav", "Nantes New"} {
		ct := radio.Contact{Key: [32]byte{0x44, byte(i)}, Name: n, Type: radio.TypeChat, PathLen: -1, LastAdvert: start.Add(-40 * 24 * time.Hour)}
		if n == "Nantes Fav" {
			ct.Flags |= radio.FlagFavourite
		}
		if n == "Nantes New" {
			ct.LastAdvert = start.Add(-time.Hour)
		}
		s.SaveContact(context.Background(), ct)
	}
	h := newHarnessWith(t, s)
	h.keys("2")
	return h
}

func (h *harness) contactNames() []string {
	var out []string
	for _, ct := range h.m.chat.Contacts() {
		out = append(out, ct.Name)
	}
	return out
}

func TestSearchMarkAllAndRemove(t *testing.T) {
	t.Parallel()
	h := tripHarness(t)
	before := len(h.m.chat.Contacts())
	h.keys("/")
	h.typeLine("nantes")
	h.keys("*")
	if n := len(h.m.marked()); n != 4 || h.m.contacts.marks[[32]byte{0x44, 3}] {
		t.Fatalf("* marks the four shown that aren't favourites, got %d", n)
	}
	if !strings.Contains(h.screen(), "4 MARKED") {
		t.Errorf("the count shows:\n%s", h.screen())
	}
	h.keys("x")
	scr := h.screen()
	for _, want := range []string{"REMOVE CONTACTS", "Remove 4 contacts from the radio?", "Nantes 1", "y remove · any other key cancels"} {
		if !strings.Contains(scr, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, scr)
		}
	}
	h.keys("y")
	h.until("the removal", func() bool { return h.m.contacts.removing == nil })
	h.until("the resync", func() bool { return len(h.m.chat.Contacts()) == before-4 })
	names := strings.Join(h.contactNames(), ",")
	if !strings.Contains(names, "Nantes Fav") || strings.Contains(names, "Nantes 1") || !strings.Contains(names, "Alice") {
		t.Errorf("left: %s", names)
	}
	if !strings.Contains(h.lastLog(), "REMOVED  4 contacts") || len(h.m.contacts.marks) != 0 {
		t.Errorf("log %q, marks %d", h.lastLog(), len(h.m.contacts.marks))
	}
}

func TestMarkingOneByOneAndClearing(t *testing.T) {
	t.Parallel()
	h := tripHarness(t)
	h.keys("/")
	h.typeLine("nantes fav")
	h.keys("*")
	if len(h.m.marked()) != 0 || !strings.Contains(h.lastLog(), "only favourites are shown") {
		t.Fatalf("* leaves favourites: %d marked, %q", len(h.m.marked()), h.lastLog())
	}
	h.key(tea.KeySpace)
	if len(h.m.marked()) != 1 {
		t.Fatal("space marks a favourite")
	}
	h.key(tea.KeyEscape) // clears the search
	if len(h.m.marked()) != 1 || h.m.contacts.filter.text != "" {
		t.Fatal("esc clears the search first")
	}
	h.key(tea.KeyEscape)
	if len(h.m.marked()) != 0 {
		t.Error("then the marks")
	}
	h.keys("*")
	h.keys("*")
	if len(h.m.marked()) != 0 {
		t.Error("* again unmarks them")
	}
	h.keys("x")
	if h.m.contacts.overlay != removeOverlay {
		t.Error("with nothing marked, x removes the selected contact, as before")
	}
}

func TestNotHeardLately(t *testing.T) {
	t.Parallel()
	h := tripHarness(t)
	h.keys("HH") // not heard in a week
	var names []string
	for _, ct := range h.m.contactRows() {
		names = append(names, ct.Name)
	}
	got := strings.Join(names, ",")
	if !strings.Contains(got, "Nantes 1") || strings.Contains(got, "Nantes New") || !strings.Contains(h.screen(), "not heard in a week") {
		t.Errorf("not heard in a week: %s\n%s", got, h.screen())
	}
	h.keys("HHH")
	if h.m.contacts.heardFilter != 0 || len(h.m.contactRows()) != len(h.m.chat.Contacts()) {
		t.Error("H comes round to all again")
	}
}

func TestBulkRemovalStopsAndReportsFailures(t *testing.T) {
	t.Parallel()
	h := tripHarness(t)
	c := &h.m.contacts
	c.removing = &bulkRemoval{radio: h.m.radio, keys: [][32]byte{{1}, {2}, {3}, {4}}, names: []string{"A", "B", "C", "D"}}
	c.overlay = removingOverlay
	if cmd := h.m.bulkRemoved(bulkRemovedMsg{key: [32]byte{1}, err: errors.New("no")}); cmd == nil {
		t.Fatal("goes on after a failure")
	}
	if !strings.Contains(h.screen(), "1 of 4") || !strings.Contains(h.screen(), "1 couldn't be removed") {
		t.Errorf("progress:\n%s", h.screen())
	}
	h.key(tea.KeyEscape)
	h.m.bulkRemoved(bulkRemovedMsg{key: [32]byte{2}})
	if c.removing != nil || c.overlay != noOverlay {
		t.Fatal("esc stops after the one under way")
	}
	if l := h.lastLog(); !strings.Contains(l, "REMOVED  1 contact") || !strings.Contains(l, "stopped with 2 to go") || !strings.Contains(l, "1 couldn't be removed: A") {
		t.Errorf("summary: %q", l)
	}
}

func TestAnotherRadioTakesNoneOfTheMarks(t *testing.T) {
	t.Parallel()
	h := tripHarness(t)
	c := &h.m.contacts
	c.removing = &bulkRemoval{radio: h.m.radio, keys: [][32]byte{{1}, {2}, {3}}, names: []string{"A", "B", "C"}}
	c.overlay = removingOverlay
	h.m.radio = &stubRadio{ch: make(chan radio.Event)} // as if another radio had been connected meanwhile
	if cmd := h.m.bulkRemoved(bulkRemovedMsg{key: [32]byte{1}}); cmd == nil || c.removing != nil {
		t.Fatal("a removal stops when the radio changes, and resyncs")
	}
	if l := h.lastLog(); !strings.Contains(l, "stopped with 2 to go") {
		t.Errorf("summary: %q", l)
	}

	c.marks[[32]byte{0x44, 0}] = true
	c.removing, c.overlay = &bulkRemoval{}, removingOverlay
	h.m.dial(Target{Kind: "SIM", Addr: "demo"})
	if len(c.marks) != 0 || c.removing != nil || c.overlay != noOverlay {
		t.Error("connecting a radio drops the marks and any removal")
	}
}
