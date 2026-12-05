package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/chat"
	"github.com/verdantran/meshcore-tui/internal/config"
)

func (h *harness) channelTitles() []string {
	var out []string
	for _, info := range h.m.chats.infos {
		if info.Kind == chat.KindChannel {
			out = append(out, info.Title)
		}
	}
	return out
}

func (h *harness) shift(code rune) {
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: code, Mod: tea.ModShift})
	h.start(cmd)
	h.settle()
}

func TestChannelOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cfg, _ := config.Load(t.TempDir() + "/config.toml")
	h.m.opt.Config = cfg
	h.openConvo("#bristol")
	before := h.channelTitles()
	at := slices.Index(before, "#bristol")
	if at < 1 {
		t.Fatalf("channels %v", before)
	}

	h.shift(tea.KeyUp)
	got := h.channelTitles()
	if got[at-1] != "#bristol" || got[at] != before[at-1] {
		t.Fatalf("after shift+↑: %v", got)
	}
	if cur, _ := h.m.selectedConvo(); cur.Title != "#bristol" {
		t.Errorf("the selection stayed on %s, not the moved channel", cur.Title)
	}
	h.keys("J")
	if got := h.channelTitles(); !slices.Equal(got, before) {
		t.Errorf("J moves it back down: %v", got)
	}
	if cfg.Messages.ChannelOrder != nil {
		t.Error("the demo's order reached the config file")
	}

	for range at + 2 { // past the top does nothing
		h.keys("K")
	}
	if got := h.channelTitles(); got[0] != "#bristol" || len(got) != len(before) {
		t.Errorf("at the top: %v", got)
	}

	// With a real radio, the order is saved by channel secret and read back.
	h.m.target.Kind = "USB"
	h.shift(tea.KeyDown)
	want := h.channelTitles()
	back, _ := config.Load(cfg.Path())
	if len(back.Messages.ChannelOrder) != len(want) {
		t.Fatalf("saved %v for %v", back.Messages.ChannelOrder, want)
	}
	h.m.opt.Config = back
	h.m.refreshChats()
	if got := h.channelTitles(); !slices.Equal(got, want) {
		t.Errorf("read back as %v, want %v", got, want)
	}
}

func TestChannelOrderOnlyChannels(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openConvo("Public")
	before := h.channelTitles()
	h.m.chats.sel = h.m.lastChannel() + 1
	if h.m.chats.sel >= len(h.m.chats.infos) {
		t.Skip("the demo has no direct conversation yet")
	}
	h.shift(tea.KeyUp)
	if got := h.channelTitles(); !slices.Equal(got, before) {
		t.Errorf("a direct conversation moved the channels: %v", got)
	}
	if !strings.Contains(h.screen(), "only channels can be moved") {
		t.Error("no word on why nothing moved")
	}
}
