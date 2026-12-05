package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/config"
)

func (h *harness) info(title string) (unread int, mention bool) {
	h.m.refreshChats()
	for _, info := range h.m.chats.infos {
		if info.Title == title {
			return info.Unread, info.Mention
		}
	}
	h.t.Fatalf("no conversation %s", title)
	return 0, false
}

func (h *harness) shown(sender string) bool {
	for _, msg := range h.m.chats.msgs {
		if msg.Sender == sender {
			return true
		}
	}
	return false
}

func TestFilters(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cfg, _ := config.Load(t.TempDir() + "/config.toml")
	h.m.opt.Config = cfg
	h.openConvo("Public")
	me := "@[" + h.m.ready.Self.Name + "] "

	h.m.runCommand("filter add text (?i)buy now")
	h.m.notes.pending = nil
	before, _ := h.info("#bristol")
	h.say(1, "Spammo", me+"BUY NOW, cheap")
	if n, mention := h.info("#bristol"); n != before || mention || len(h.m.notes.pending) != 0 {
		t.Fatalf("filtered spam counted: unread %d → %d, mention %v, %d notifications", before, n, mention, len(h.m.notes.pending))
	}
	h.say(1, "Alice", me+"hello")
	if n, mention := h.info("#bristol"); n != before+1 || !mention || len(h.m.notes.pending) != 1 {
		t.Fatalf("a real mention: unread %d, mention %v, %d notifications", n, mention, len(h.m.notes.pending))
	}
	h.m.applyFilters() // counted again from the store
	if n, mention := h.info("#bristol"); n != before+1 || !mention {
		t.Errorf("recounted: unread %d, mention %v", n, mention)
	}

	h.openConvo("#bristol")
	if h.shown("Spammo") || !h.shown("Alice") || !strings.Contains(h.screen(), "1 filtered (F)") {
		t.Fatalf("hidden:\n%s", h.screen())
	}

	// F opens the panel: s shows what's hidden, space switches a rule off, x removes it.
	h.keys("F")
	if scr := h.screen(); !strings.Contains(scr, "SPAM FILTERS") || !strings.Contains(scr, "/(?i)buy now/") || !strings.Contains(scr, "every channel") {
		t.Fatalf("panel:\n%s", scr)
	}
	h.keys("s")
	if !h.shown("Spammo") || !strings.Contains(h.screen(), "filtered · ") {
		t.Fatalf("shown:\n%s", h.screen())
	}
	h.keys("s")
	h.key(tea.KeySpace)
	if !h.shown("Spammo") || h.m.chats.filtered != 0 || !cfg.Messages.Filters[0].Off {
		t.Error("a rule that's off still filters")
	}
	h.keys("d")
	if cfg.Messages.Filters[0].Action != "dim" {
		t.Error("d didn't make the rule dim")
	}
	h.keys("x")
	h.keys("y")
	h.key(tea.KeyEscape)
	if h.m.chats.filtersOpen {
		t.Error("esc didn't close the panel")
	}
	if back, _ := config.Load(cfg.Path()); len(back.Messages.Filters) != 0 {
		t.Errorf("saved %v", back.Messages.Filters)
	}

	// h on a message opens the panel's form with a rule hiding its sender, to edit before it's added.
	h.say(1, "Spam.Bot", "spam spam")
	h.key(tea.KeyRight)
	h.keys("h")
	f := h.m.chats.form
	if f == nil || f.match != "sender" || f.pattern.text != `^Spam\.Bot$` || h.m.pal.open {
		t.Fatalf("form %+v", f)
	}
	if scr := h.screen(); !strings.Contains(scr, "NEW SPAM FILTER") || !strings.Contains(scr, "would catch 1 of the last") {
		t.Fatalf("form:\n%s", scr)
	}
	h.key(tea.KeyEnter)
	h.key(tea.KeyEscape)
	if h.shown("Spam.Bot") {
		t.Error("the rule from h didn't hide the sender")
	}
	if back, _ := config.Load(cfg.Path()); len(back.Messages.Filters) != 1 || back.Messages.Filters[0].Match != "sender" {
		t.Errorf("saved %+v", back.Messages.Filters)
	}

	h.m.runCommand("filter dim sender ^Alice$")
	if !h.shown("Alice") || !strings.Contains(h.screen(), "filtered · ") {
		t.Errorf("dimmed:\n%s", h.screen())
	}

	h.m.runCommand("filter edit 2 text ^hello")
	if r := cfg.Messages.Filters[1]; r.Match != "text" || r.Pattern != "^hello" || r.Action != "dim" {
		t.Errorf("edited %+v", r)
	}

	h.m.runCommand("filter add text (unclosed")
	if len(cfg.Messages.Filters) != 2 || !strings.Contains(h.m.log[len(h.m.log)-1].text, "filter:") {
		t.Errorf("a bad pattern was added, or not reported: %q", h.m.log[len(h.m.log)-1].text)
	}
}

func TestFilterKeyNeedsAChannelMessage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openConvo("#bristol")
	h.m.chats.reading = false
	h.say(1, "Alice", "hello")
	h.key(tea.KeyRight)
	h.keys("H")
	if f := h.m.chats.form; f == nil || f.match != "text" || f.pattern.text != "hello" {
		t.Errorf("H opened %+v", f)
	}
}

func TestFilterForm(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cfg, _ := config.Load(t.TempDir() + "/config.toml")
	h.m.opt.Config = cfg
	h.openConvo("#bristol")
	h.say(1, "Alice", "buy now please")
	h.keys("F")
	h.keys("n")
	h.keys("(buy")
	if f := h.m.chats.form; !f.bad || !strings.Contains(h.screen(), "✗ Invalid pattern: missing closing )") {
		t.Fatalf("a bad pattern:\n%s", h.screen())
	}
	h.key(tea.KeyEnter)
	if len(cfg.Messages.Filters) != 0 {
		t.Fatal("a bad pattern was saved")
	}
	h.key(tea.KeyHome)
	h.key(tea.KeyDelete)
	h.key(tea.KeyEnd)
	h.keys(" now")
	h.key(tea.KeyTab) // to Then
	h.key(tea.KeyRight)
	h.key(tea.KeyEnter)
	if r := cfg.Messages.Filters; len(r) != 1 || r[0].Pattern != "buy now" || r[0].Match != "text" || r[0].Action != "dim" {
		t.Fatalf("saved %+v", r)
	}
	if h.m.chats.form != nil || !h.m.chats.filtersOpen {
		t.Error("saving should go back to the list")
	}

	h.keys("e")
	h.key(tea.KeyTab)
	h.key(tea.KeyTab) // round to Match
	h.key(tea.KeyRight)
	h.key(tea.KeyEnter)
	if r := cfg.Messages.Filters[0]; r.Match != "" || r.Pattern != "buy now" {
		t.Errorf("edited %+v", r)
	}
	h.keys("e")
	h.key(tea.KeyEscape)
	if h.m.chats.form != nil || !h.m.chats.filtersOpen {
		t.Error("esc in the form goes back to the list")
	}
}
