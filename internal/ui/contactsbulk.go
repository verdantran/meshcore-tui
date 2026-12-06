package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/motion"
	"github.com/verdantran/meshcore-tui/internal/radio"
)

// heardFilters narrow Contacts to those not heard for a while.
var heardFilters = []struct {
	name string
	age  time.Duration
}{{"", 0}, {"not heard in a day", 24 * time.Hour}, {"not heard in a week", 7 * 24 * time.Hour},
	{"not heard in 30 days", 30 * 24 * time.Hour}, {"not heard in 90 days", 90 * 24 * time.Hour}}

// quiet reports whether a contact passes the last-heard filter; one never heard always does.
func (m *Model) quiet(ct radio.Contact) bool {
	age := heardFilters[m.contacts.heardFilter].age
	return age == 0 || ct.LastAdvert.Unix() <= 0 || m.now.Sub(ct.LastAdvert) > age
}

// bulkRemoval is removing marked contacts one at a time, so it shows progress and can stop.
type bulkRemoval struct {
	radio  radio.Radio // the one it started on: the same contacts on another are left alone
	keys   [][32]byte
	names  []string
	done   int
	failed []string
	stop   bool
}

type bulkRemovedMsg struct {
	key [32]byte
	err error
}

// mark toggles the selected contact's mark and moves down, as a file manager does.
func (m *Model) mark(ct radio.Contact) {
	c := &m.contacts
	if c.marks[ct.Key] {
		delete(c.marks, ct.Key)
	} else {
		c.marks[ct.Key] = true
	}
	c.sel++
}

// markShown marks every contact shown that isn't a favourite, or unmarks them if they all are already.
// Favourites are marked only one at a time.
func (m *Model) markShown() {
	c := &m.contacts
	rows := m.contactRows()
	var shown [][32]byte
	all := true
	for _, ct := range rows {
		if ct.Flags&radio.FlagFavourite == 0 {
			shown = append(shown, ct.Key)
			all = all && c.marks[ct.Key]
		}
	}
	if len(shown) == 0 {
		if len(rows) == 0 {
			m.fail("MARK  no contacts shown to mark")
		} else {
			m.fail("MARK  only favourites are shown — press space to mark favourites one at a time")
		}
		return
	}
	for _, k := range shown {
		if all {
			delete(c.marks, k)
		} else {
			c.marks[k] = true
		}
	}
}

// marked are the marked contacts still on the radio, in the table's order.
func (m *Model) marked() []radio.Contact {
	var out []radio.Contact
	for _, ct := range m.chat.Contacts() {
		if m.contacts.marks[ct.Key] {
			out = append(out, ct)
		}
	}
	return out
}

func (m *Model) startBulkRemove() tea.Cmd {
	c := &m.contacts
	b := &bulkRemoval{radio: m.radio}
	for _, ct := range m.marked() {
		b.keys, b.names = append(b.keys, ct.Key), append(b.names, ct.Name)
	}
	if len(b.keys) == 0 {
		c.overlay = noOverlay
		return nil
	}
	c.removing, c.overlay = b, removingOverlay
	return m.removeNext()
}

func (m *Model) removeNext() tea.Cmd {
	b := m.contacts.removing
	k, r := b.keys[b.done], b.radio
	return m.radioCall(func(ctx context.Context) tea.Msg { return bulkRemovedMsg{k, r.RemoveContact(ctx, k)} })
}

// bulkRemoved takes one removal's result, and goes on to the next unless it's finished or been stopped.
func (m *Model) bulkRemoved(msg bulkRemovedMsg) tea.Cmd {
	c := &m.contacts
	b := c.removing
	if b == nil {
		return nil
	}
	if msg.err != nil {
		b.failed = append(b.failed, b.names[b.done])
	} else {
		delete(c.marks, msg.key)
		if m.chat != nil {
			m.chat.RemoveContact(msg.key)
		}
	}
	b.done++
	b.stop = b.stop || m.radio != b.radio
	if b.done < len(b.keys) && !b.stop {
		return m.removeNext()
	}
	removed := b.done - len(b.failed)
	what := fmt.Sprintf("REMOVED  %s from the radio", plural(removed, "contact"))
	if b.stop && b.done < len(b.keys) {
		what += fmt.Sprintf(", stopped with %d to go", len(b.keys)-b.done)
	}
	tone := radio.ToneOK
	if len(b.failed) > 0 {
		what += fmt.Sprintf(" · %d couldn't be removed: %s", len(b.failed), nameList(b.failed, 3))
		tone = radio.ToneWarn
	}
	m.addLog(m.now, what, tone)
	c.removing, c.overlay, c.full, c.sel = nil, noOverlay, false, 0
	return m.syncContacts()
}

// forgetMarks drops marks and any removal under way, as when another radio is connected.
func (c *contactsModel) forgetMarks() {
	clear(c.marks)
	c.removing = nil
	if c.overlay == removeManyOverlay || c.overlay == removingOverlay {
		c.overlay = noOverlay
	}
}

// nameList is a few names, and how many more.
func nameList(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:n], ", ") + fmt.Sprintf(" and %d more", len(names)-n)
}

func (m *Model) removeManyLines() []string {
	th := m.th
	list := m.marked()
	var names []string
	for _, ct := range list {
		names = append(names, ct.Name)
	}
	heading := "REMOVE CONTACTS"
	if len(list) == 1 {
		heading = "REMOVE CONTACT"
	}
	out := []string{th.Fg(th.Red, true).Render(heading), "",
		th.Fg(th.Text, false).Render(fmt.Sprintf("Remove %s from the radio? Their message history stays here.", plural(len(list), "contact"))),
		th.Fg(th.Dim, false).Render(nameList(names, 5))}
	if len(list) >= 20 {
		out = append(out, "", th.Fg(th.Yellow, false).Render("This can't be undone — run :radio backup (or back up on the Device screen) first to keep a copy."))
	}
	return append(out, "", th.Fg(th.Dim, false).Render("y remove · any other key cancels"))
}

func (m *Model) removingLines(w int) []string {
	th, b := m.th, m.contacts.removing
	if b == nil {
		return nil
	}
	ramp := "…"
	if m.level.Allows(motion.Ramp) {
		ramp = motion.RampBar(m.now, 3)
	}
	n := len(b.keys)
	bar := max(min(w-4, 40), 10)
	filled := bar * b.done / max(n, 1)
	out := []string{th.Fg(th.Red, true).Render("REMOVING CONTACTS"), "",
		th.Fg(th.Yellow, true).Render(ramp) + th.Fg(th.Text, false).Render(fmt.Sprintf(" %d of %d", b.done, n)),
		th.Fg(th.Cyan, true).Render(strings.Repeat("█", filled)) + th.Fg(th.Line, false).Render(strings.Repeat("░", bar-filled))}
	if len(b.failed) > 0 {
		out = append(out, th.Fg(th.Yellow, false).Render(fmt.Sprintf("%d couldn't be removed so far", len(b.failed))))
	}
	hint := "press esc to stop after this contact"
	if b.stop {
		hint = "stopping…"
	}
	return append(out, "", th.Fg(th.Dim, false).Render(hint))
}
