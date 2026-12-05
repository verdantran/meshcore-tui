package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/motion"
	"github.com/verdantran/meshcore-tui/internal/untrusted"
)

const bleScanFor = 10 * time.Second

type connectModel struct {
	ports    func() []Target
	saved    func() []Target
	items    []Target
	sel      int
	mode     string // "" for a companion radio, or ModeRepeater
	modeAt   time.Time
	editing  bool
	input    lineEdit
	openedAt time.Time

	scanning bool
	stop     context.CancelFunc
	scanCh   <-chan scanMsg // the running scan's; messages from a stopped one are ignored
	found    []Target       // Bluetooth radios from the latest scan
	scanErr  string
}

type scanMsg struct {
	t    Target
	err  error
	done bool
	next <-chan scanMsg
}

func waitScan(ch <-chan scanMsg) tea.Cmd {
	return func() tea.Msg {
		msg := <-ch
		msg.next = ch
		return msg
	}
}

// startScan looks for Bluetooth radios for a while, adding each to the list as it's heard.
func (m *Model) startScan() tea.Cmd {
	c := &m.connect
	if c.scanning {
		return nil
	}
	stopped, stop := context.WithCancel(context.Background())
	ch := make(chan scanMsg, 16)
	c.scanning, c.stop, c.scanCh, c.scanErr = true, stop, ch, ""
	scan := m.opt.Scan
	go func() {
		defer close(ch) // frees a waitScan left waiting on a stopped scan
		ctx, cancel := context.WithTimeout(stopped, bleScanFor)
		defer cancel()
		err := scan(ctx, func(t Target) {
			select {
			case ch <- scanMsg{t: t}:
			case <-ctx.Done():
			}
		})
		select {
		case ch <- scanMsg{err: err, done: true}:
		case <-stopped.Done():
		}
	}()
	return waitScan(ch)
}

func (c *connectModel) stopScan() {
	if c.stop != nil {
		c.stop()
	}
	c.scanning, c.scanCh = false, nil
}

func (c *connectModel) scanned(msg scanMsg) tea.Cmd {
	if msg.next != c.scanCh {
		return nil
	}
	if msg.done {
		c.stopScan()
		if msg.err != nil {
			c.scanErr = untrusted.Line(msg.err.Error())
		}
		return nil
	}
	t := msg.t
	t.Kind, t.Addr, t.Detail = "BLE", untrusted.Line(t.Addr), untrusted.Line(t.Detail)
	updated := false
	for i := range c.found {
		if c.found[i].Addr == t.Addr {
			c.found[i], updated = t, true
		}
	}
	if !updated && len(c.found) < 64 {
		c.found = append(c.found, t)
	}
	c.rescan()
	return waitScan(msg.next)
}

// newConnect starts in the mode of the device used last.
func newConnect(ports, saved func() []Target) connectModel {
	c := connectModel{ports: ports, saved: saved}
	if saved != nil {
		if s := saved(); len(s) > 0 {
			c.mode = s[0].Mode
		}
	}
	c.rescan()
	return c
}

func (c *connectModel) setMode(mode string) {
	if mode != c.mode {
		c.mode, c.sel = mode, 0
		c.rescan()
	}
}

// rescan lists the mode's saved devices first, then any other detected ports.
func (c *connectModel) rescan() {
	c.items = nil
	known := map[string]bool{}
	if c.saved != nil {
		for _, t := range c.saved() {
			if t.Mode == c.mode && (c.mode == "" || t.Kind == "USB") {
				c.items = append(c.items, t)
				known[t.Kind+t.Addr] = true
			}
		}
	}
	if c.ports != nil {
		for _, t := range c.ports() {
			if !known[t.Kind+t.Addr] {
				t.Mode = c.mode
				c.items = append(c.items, t)
			}
		}
	}
	if c.mode == "" {
		for _, t := range c.found {
			if !known[t.Kind+t.Addr] {
				c.items = append(c.items, t)
			}
		}
	}
	if c.mode == ModeRepeater {
		c.items = append(c.items, Target{Kind: "SIM", Addr: "demo", Detail: "demo repeater · try managing a repeater without one", Mode: ModeRepeater})
	} else {
		c.items = append(c.items,
			Target{Kind: "TCP", Detail: "WiFi radio · enter its IP address or host name"},
			Target{Kind: "SIM", Addr: "demo", Detail: "demo mode · try the app with a simulated network"},
		)
	}
	c.sel = min(c.sel, len(c.items)-1)
}

// key handles the connect screen; it returns the chosen target once one is picked.
func (c *connectModel) key(s string, now time.Time) (Target, bool, bool) {
	if c.editing {
		switch s {
		case "esc":
			c.editing = false
		case "enter":
			if addr := strings.TrimSpace(c.input.text); addr != "" {
				return Target{Kind: "TCP", Addr: addr}, true, false
			}
		case "space":
		default:
			c.input.key(s)
		}
		return Target{}, false, false
	}
	switch s {
	case "q":
		return Target{}, false, true
	case "up", "k":
		c.sel = (c.sel + len(c.items) - 1) % len(c.items)
	case "down", "j":
		c.sel = (c.sel + 1) % len(c.items)
	case "r":
		c.rescan()
	case "m", "left", "right", "h", "l":
		c.modeAt = now
		if c.mode == ModeRepeater {
			c.setMode("")
		} else {
			c.setMode(ModeRepeater)
		}
	case "enter":
		t := c.items[c.sel]
		if t.Kind == "TCP" {
			c.editing = true
			return Target{}, false, false
		}
		return t, true, false
	}
	return Target{}, false, false
}

func (m *Model) renderConnect() []string {
	th, c := m.th, &m.connect
	width := min(max(m.w-8, 44), 84)
	inner := width - 4
	body := append([]string{""}, m.modeSwitch(inner)...)
	body = append(body, "")
	for i, t := range c.items {
		kind := fmt.Sprintf("%-3s", t.Kind)
		addr := t.Addr
		if t.Kind == "TCP" {
			addr = "IP address or host"
			if c.editing && i == c.sel {
				addr = c.input.before() + "█" + c.input.text[c.input.pos:]
				if r := []rune(addr); len(r) > 22 {
					addr = "…" + string(r[len(r)-21:])
				}
			}
		}
		mark := " "
		if t.Saved != "" {
			mark = "★"
		}
		line := fmt.Sprintf("%s%s  %-22s %s", mark, kind, truncate(addr, 22), t.Detail)
		line = truncate(line, inner-2)
		if i == c.sel {
			body = append(body, th.Fg(th.Magenta, true).Render("▌")+m.raised(fit(line, inner-1)))
			continue
		}
		body = append(body, " "+th.Fg(th.Muted, false).Render(line))
	}
	body = append(body, "")
	switch {
	case c.scanning:
		body = append(body, th.Fg(th.Cyan, false).Render(truncate(string(motion.RampRune(m.now))+" looking for Bluetooth radios…", inner)), "")
	case c.scanErr != "":
		body = append(body, th.Fg(th.Red, false).Render(truncate("BLUETOOTH  "+c.scanErr, inner)), "")
	}
	hs := []hint{{"↑↓", "choose"}, {"enter", "connect"}}
	if c.mode == "" && m.opt.Scan != nil {
		hs = append(hs, hint{"b", "Bluetooth"})
	}
	hs = append(hs, hint{"m", "mode"}, hint{"x", "forget"}, hint{"r", "rescan"}, hint{"T", "theme"}, hint{"q", "quit"})
	if c.editing {
		hs = []hint{{"", "type address (e.g. 192.168.1.40)"}, {"enter", "connect"}, {"esc", "cancel"}}
	}
	if m.asking != nil {
		body = append(body, truncate(m.askLine(), inner))
	} else {
		for _, l := range hintLines(hs, inner) {
			body = append(body, th.Fg(th.Dim, false).Render(truncate(l, inner)))
		}
	}
	box := m.panel("CONNECT TO A RADIO", body, width, len(body)+2, th.Magenta, true)
	block := append(m.logo(c.openedAt), "")
	block = append(block, box...)
	return centre(block, m.w, m.h)
}

var modeHelp = map[string]string{
	"":           "chat, view the map and inspect traffic using your own radio",
	ModeRepeater: "manage a repeater or room server plugged straight into USB",
}

// modeSwitch shows the two modes with the chosen one lit; a new choice decodes into place.
func (m *Model) modeSwitch(w int) []string {
	th, c := m.th, &m.connect
	part := func(label, mode string) string {
		if c.mode != mode {
			return th.Fg(th.Muted, false).Render(" " + label + " ")
		}
		if m.level.Allows(motion.Decode) && motion.Running(c.modeAt, wipeDur*2, m.now) {
			label = motion.DecodeText(label, 0x30de, motion.Progress(c.modeAt, wipeDur*2, m.now))
		}
		return th.Fg(th.Magenta, true).Render("▌") + m.raised(label) + th.Fg(th.Magenta, true).Render("▐")
	}
	line := th.Fg(th.Dim, true).Render(" MODE  ") + part("COMPANION", "") + "  " + part("REPEATER ADMIN", ModeRepeater)
	return []string{line, th.Fg(th.Dim, false).Render("       " + truncate(modeHelp[c.mode], w-8))}
}
