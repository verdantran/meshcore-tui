package ui

import (
	"cmp"
	"slices"

	"github.com/verdantran/meshcore-tui/internal/chat"
	"github.com/verdantran/meshcore-tui/internal/config"
	"github.com/verdantran/meshcore-tui/internal/store"
)

// channelOrder is the order channels are listed in, by config.ChannelID, and whether it's saved. The demo's is
// kept for the session only: its channels share secrets, and so IDs, with real ones.
func (m *Model) channelOrder() (*[]string, bool) {
	if m.opt.Config == nil || m.target.Kind == "SIM" {
		return &m.chats.order, false
	}
	return &m.opt.Config.Messages.ChannelOrder, true
}

// conversations lists conversations with the channels in the chosen order; ones never moved follow, by slot.
func (m *Model) conversations(open store.Convo) ([]chat.Info, error) {
	infos, err := m.chat.Conversations(open)
	if err != nil {
		return nil, err
	}
	o, _ := m.channelOrder()
	order := *o
	rank := func(info chat.Info) int {
		if ch, ok := m.chat.ChannelFor(info.Convo); ok {
			if i := slices.Index(order, config.ChannelID(ch.Secret)); i >= 0 {
				return i
			}
		}
		return len(order)
	}
	n := 0
	for n < len(infos) && infos[n].Kind == chat.KindChannel {
		n++
	}
	slices.SortStableFunc(infos[:n], func(a, b chat.Info) int { return cmp.Compare(rank(a), rank(b)) })
	return infos, nil
}

// moveChannel moves the selected channel one place up (-1) or down (+1) the list.
func (m *Model) moveChannel(by int) {
	c := &m.chats
	cur, ok := m.selectedConvo()
	if !ok || cur.Kind != chat.KindChannel {
		m.fail("MOVE  only channels can be moved; conversations are listed newest first")
		return
	}
	to := c.sel + by
	if to < 0 || to > m.lastChannel() {
		return
	}
	var ids []string
	for i := range m.lastChannel() + 1 {
		j := i
		switch i {
		case c.sel:
			j = to
		case to:
			j = c.sel
		}
		ch, ok := m.chat.ChannelFor(c.infos[j].Convo)
		if !ok {
			return
		}
		ids = append(ids, config.ChannelID(ch.Secret))
	}
	order, saved := m.channelOrder()
	for _, id := range *order {
		if !slices.Contains(ids, id) {
			ids = append(ids, id) // a channel on another radio keeps its place there
		}
	}
	*order = ids
	if saved {
		m.saveConfig()
	}
	m.refreshChats()
}
