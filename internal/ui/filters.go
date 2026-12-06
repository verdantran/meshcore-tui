package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/filter"
	"github.com/verdantran/meshcore-tui/internal/radio"
	"github.com/verdantran/meshcore-tui/internal/store"
	"github.com/verdantran/meshcore-tui/internal/untrusted"
)

// applyFilters compiles the config's filters for the chat service, reporting any rule that doesn't compile.
func (m *Model) applyFilters() {
	if m.chat == nil || m.opt.Config == nil {
		return
	}
	set, errs := filter.Compile(m.opt.Config.Messages.Filters)
	for _, err := range errs {
		m.addLog(m.now, "FILTER SKIPPED  "+err.Error(), radio.ToneWarn)
	}
	m.chat.SetFilters(set)
	m.refreshChats()
}

// dropFiltered counts the open conversation's filtered messages, and leaves out the hidden ones unless they're
// being shown.
func (m *Model) dropFiltered() {
	c := &m.chats
	c.filtered = 0
	kept := c.msgs[:0]
	for _, msg := range c.msgs {
		a := m.chat.Filtered(msg)
		if a != filter.None {
			c.filtered++
		}
		if a != filter.Hide || c.showFiltered {
			kept = append(kept, msg)
		}
	}
	c.msgs = kept
}

// filterForm is the Filters panel adding a rule, or editing one.
type filterForm struct {
	edit    int // the rule being edited, or -1 for a new one
	match   string
	action  string
	pattern lineEdit
	field   int // 0 match, 1 pattern, 2 action
	preview string
	bad     bool
}

// hideLike opens the Filters panel adding a rule that hides messages like msg, by its sender or its text.
func (m *Model) hideLike(msg store.Message, bySender bool) {
	if msg.Out || !msg.Convo.IsChannel() {
		m.addLog(m.now, "FILTER  only channel messages from others can be filtered", radio.ToneInfo)
		return
	}
	pattern, match := "^"+regexp.QuoteMeta(untrusted.Name(msg.Sender))+"$", "sender"
	if !bySender {
		words := strings.Fields(msg.Text)
		for i, w := range words {
			words[i] = regexp.QuoteMeta(w)
		}
		pattern, match = strings.Join(words, `\s+`), "text"
	}
	m.openFilters()
	m.openForm(-1, filter.Rule{Pattern: pattern, Match: match})
}

func (m *Model) openForm(edit int, r filter.Rule) {
	f := &filterForm{edit: edit, match: matchName(r), action: actionName(r), field: 1}
	f.pattern.set(r.Pattern)
	m.chats.form = f
	m.previewForm()
}

func (f *filterForm) rule() filter.Rule {
	r := filter.Rule{Pattern: f.pattern.text, Match: f.match, Action: f.action}
	if r.Match == "line" {
		r.Match = ""
	}
	if r.Action == "hide" {
		r.Action = ""
	}
	return r
}

// previewForm checks the rule being written, and counts what it would catch in the open conversation.
func (m *Model) previewForm() {
	f := m.chats.form
	r := f.rule()
	f.bad, f.preview = false, ""
	if r.Pattern == "" {
		f.preview = "Type a word, phrase, or pattern (start with (?i) to ignore capitals)."
		return
	}
	if err := r.Check(); err != nil {
		f.bad, f.preview = true, "✗ Invalid pattern: "+strings.TrimPrefix(err.Error(), "error parsing regexp: ")
		return
	}
	cur, ok := m.selectedConvo()
	if !ok || !cur.Convo.IsChannel() || m.chat == nil {
		return
	}
	set, _ := filter.Compile([]filter.Rule{r})
	msgs, _ := m.chat.Messages(cur.Convo, historyLen)
	n, of := 0, 0
	for _, msg := range msgs {
		if msg.Out {
			continue
		}
		of++
		if set.Check(cur.Title, untrusted.Name(msg.Sender), msg.Text) != filter.None {
			n++
		}
	}
	if of == 0 {
		f.preview = fmt.Sprintf("✓ valid pattern (no messages from others in %s yet)", cur.Title)
		return
	}
	f.preview = fmt.Sprintf("✓ would catch %d of the last %s in %s", n, plural(of, "message"), cur.Title)
}

// formKey takes every key while the form is open.
func (m *Model) formKey(s string) {
	c := &m.chats
	f := c.form
	cycle := func(opts []string, cur string, by int) string {
		i := slices.Index(opts, cur)
		return opts[(i+by+len(opts))%len(opts)]
	}
	switch s {
	case "esc":
		c.form = nil
		return
	case "enter":
		if f.bad || f.pattern.text == "" {
			return
		}
		rules := m.filterRules()
		if rules == nil {
			m.fail("FILTER  filters can't be saved without a config file")
			return
		}
		r := f.rule()
		if f.edit >= 0 && f.edit < len(*rules) {
			old := (*rules)[f.edit]
			r.Channels, r.Off = old.Channels, old.Off
			(*rules)[f.edit] = r
			m.addLog(m.now, "FILTER CHANGED  "+ruleText(f.edit, r), radio.ToneOK)
		} else {
			*rules = append(*rules, r)
			c.filterSel = len(*rules) - 1
			m.addLog(m.now, "FILTER ADDED  "+ruleText(len(*rules)-1, r), radio.ToneOK)
		}
		c.form = nil
		m.filtersChanged()
		return
	case "tab", "down":
		f.field = (f.field + 1) % 3
	case "shift+tab", "up":
		f.field = (f.field + 2) % 3
	default:
		switch f.field {
		case 1:
			f.pattern.key(s)
		default:
			by := map[string]int{"left": -1, "right": 1, "space": 1}[s]
			if by == 0 {
				return
			}
			if f.field == 0 {
				f.match = cycle([]string{"sender", "text", "line"}, f.match, by)
			} else {
				f.action = cycle([]string{"hide", "dim"}, f.action, by)
			}
		}
	}
	m.previewForm()
}

// formLines is the form, drawn inside the panel.
func (m *Model) formLines(inner int) []string {
	th, f := m.th, m.chats.form
	label := func(i int, name string) string {
		if f.field == i {
			return th.Paint(th.Magenta, true, "▶ "+name)
		}
		return th.Paint(th.Muted, false, "  "+name)
	}
	choices := func(i int, opts []string, cur string) string {
		var parts []string
		for _, o := range opts {
			switch {
			case o == cur && f.field == i:
				parts = append(parts, th.Paint(th.Cyan, true, "● "+o))
			case o == cur:
				parts = append(parts, th.Paint(th.Text, true, "● "+o))
			default:
				parts = append(parts, th.Paint(th.Dim, false, "○ "+o))
			}
		}
		return strings.Join(parts, "   ")
	}
	pattern := th.Paint(th.Text, false, clip(f.pattern.text, inner-12))
	if f.field == 1 {
		pattern = f.pattern.render(th, inner-12, false)
	}
	what := map[string]string{"sender": "the sender's name", "text": "the message text", "line": "sender and text (name: text)"}[f.match]
	effect := map[string]string{"hide": "hide from chat, no alerts", "dim": "keep faded in chat, no alerts"}[f.action]
	col := th.Green
	if f.bad {
		col = th.Red
	} else if f.pattern.text == "" {
		col = th.Muted
	}
	hints := []string{"tab next field", "←→ change", "enter save", "esc back"}
	if f.field == 1 {
		hints = []string{"tab next field", "enter save", "esc back"}
	}
	return []string{
		label(0, "Match    ") + choices(0, []string{"sender", "text", "line"}, f.match) + th.Paint(th.Dim, false, "  "+what),
		label(1, "Pattern  ") + pattern,
		label(2, "Then     ") + choices(2, []string{"hide", "dim"}, f.action) + th.Paint(th.Dim, false, "  "+effect),
		"",
		th.Paint(col, false, clip(f.preview, inner)),
		"",
		th.Paint(th.Dim, false, fitHints(hints, inner)),
	}
}

func matchName(r filter.Rule) string {
	if r.Match == "" {
		return "line"
	}
	return r.Match
}

func actionName(r filter.Rule) string {
	if r.Action == "" {
		return "hide"
	}
	return r.Action
}

func ruleText(i int, r filter.Rule) string {
	s := fmt.Sprintf("%d  %s %s /%s/", i+1, actionName(r), matchName(r), untrusted.Line(r.Pattern))
	if len(r.Channels) > 0 {
		s += " in " + untrusted.Line(strings.Join(r.Channels, ", "))
	}
	if r.Off {
		s += " · off"
	}
	return s
}

// filterRules are the config's filters, or nil when there's no config to keep them in.
func (m *Model) filterRules() *[]filter.Rule {
	if m.opt.Config == nil {
		return nil
	}
	return &m.opt.Config.Messages.Filters
}

func (m *Model) filtersChanged() {
	m.saveConfig()
	m.applyFilters()
}

// parseRule reads "[sender|text|line] <regex>" into a rule's match and pattern.
func parseRule(r *filter.Rule, a []string) error {
	r.Match = ""
	if len(a) > 0 && slices.Contains(filter.Matches, a[0]) {
		if a[0] != "line" {
			r.Match = a[0]
		}
		a = a[1:]
	}
	r.Pattern = strings.Join(a, " ")
	if err := r.Check(); err != nil {
		return fmt.Errorf("filter: %w", err)
	}
	return nil
}

func filterCommand() command {
	return command{name: "filter", args: "[add|dim|edit|on|off|remove|show] …",
		help: "manage spam filters (or press F in Chats); add/dim [sender|text|line] <pattern>, edit|on|off|remove <number>, or show to view hidden messages",
		run: func(m *Model, a []string) error {
			if len(a) == 0 || a[0] == "list" {
				m.openFilters()
				return nil
			}
			if a[0] == "show" {
				m.toggleFiltered()
				return nil
			}
			rules := m.filterRules()
			if rules == nil {
				return fmt.Errorf("filters can't be saved without a config file")
			}
			number := func(s string) (int, error) {
				n, err := strconv.Atoi(s)
				if err != nil || n < 1 || n > len(*rules) {
					return 0, fmt.Errorf("no filter numbered %s — press F in Chats to see your numbered filters", s)
				}
				return n - 1, nil
			}
			switch a[0] {
			case "add", "dim":
				r := filter.Rule{}
				if a[0] == "dim" {
					r.Action = "dim"
				}
				if err := parseRule(&r, a[1:]); err != nil {
					return err
				}
				*rules = append(*rules, r)
				m.chats.filterSel = len(*rules) - 1
				m.addLog(m.now, "FILTER ADDED  "+ruleText(len(*rules)-1, r), radio.ToneOK)
			case "edit":
				if len(a) < 3 {
					return fmt.Errorf("give a filter number and its new pattern, e.g. :filter edit 1 buy now")
				}
				i, err := number(a[1])
				if err != nil {
					return err
				}
				r := (*rules)[i]
				if err := parseRule(&r, a[2:]); err != nil {
					return err
				}
				(*rules)[i] = r
				m.addLog(m.now, "FILTER CHANGED  "+ruleText(i, r), radio.ToneOK)
			case "on", "off", "remove":
				if len(a) != 2 {
					return fmt.Errorf("give a filter number, e.g. :filter %s 1", a[0])
				}
				i, err := number(a[1])
				if err != nil {
					return err
				}
				if a[0] == "remove" {
					m.addLog(m.now, "FILTER REMOVED  "+ruleText(i, (*rules)[i]), radio.ToneInfo)
					*rules = slices.Delete(*rules, i, i+1)
				} else {
					(*rules)[i].Off = a[0] == "off"
					m.addLog(m.now, "FILTER "+strings.ToUpper(a[0])+"  "+ruleText(i, (*rules)[i]), radio.ToneInfo)
				}
			default:
				return fmt.Errorf("unknown action — use add, dim, edit, on, off, remove, or show")
			}
			m.filtersChanged()
			return nil
		},
		complete: func(*Model) []string { return []string{"add", "dim", "edit", "on", "off", "remove", "show"} }}
}

func (m *Model) toggleFiltered() {
	c := &m.chats
	c.showFiltered = !c.showFiltered
	m.refreshChats()
	if c.showFiltered {
		m.addLog(m.now, "SPAM FILTERS  showing filtered messages (dimmed)", radio.ToneInfo)
	} else {
		m.addLog(m.now, "SPAM FILTERS  hiding filtered messages", radio.ToneInfo)
	}
}

func (m *Model) openFilters() {
	m.setTab(0)
	m.chats.filtersOpen = true
	if rules := m.filterRules(); rules != nil {
		m.chats.filterSel = min(m.chats.filterSel, max(len(*rules)-1, 0))
	}
}

// filtersKey handles the keys the Filters panel takes while it's open, reporting whether it took this one.
func (m *Model) filtersKey(s string) (tea.Cmd, bool) {
	c := &m.chats
	rules := m.filterRules()
	var n int
	if rules != nil {
		n = len(*rules)
	}
	c.filterSel = min(c.filterSel, max(n-1, 0))
	if c.form != nil {
		m.formKey(s)
		return nil, true
	}
	switch s {
	case "esc", "F":
		c.filtersOpen = false
	case "up", "k":
		c.filterSel = max(c.filterSel-1, 0)
	case "down", "j":
		c.filterSel = min(c.filterSel+1, max(n-1, 0))
	case "n", "a":
		m.openForm(-1, filter.Rule{Match: "text"})
	case "s":
		m.toggleFiltered()
	case "e", "enter", "space", "d", "x":
		if n == 0 {
			return nil, true
		}
		i := c.filterSel
		r := &(*rules)[i]
		switch s {
		case "e", "enter":
			m.openForm(i, *r)
		case "space":
			r.Off = !r.Off
			m.filtersChanged()
		case "d":
			r.Action = map[string]string{"hide": "dim", "dim": ""}[actionName(*r)]
			m.filtersChanged()
		case "x":
			m.ask(fmt.Sprintf("Remove spam filter %d (%q)?", i+1, r.Pattern), "remove", func() tea.Cmd {
				*rules = slices.Delete(*rules, i, i+1)
				m.filtersChanged()
				return nil
			})
		}
	default:
		return nil, false
	}
	return nil, true
}

// overlayFilters draws the Filters panel over the middle of the screen.
func (m *Model) overlayFilters(lines []string) {
	c, th := &m.chats, m.th
	if !c.filtersOpen || !m.visible(0) || m.asking != nil || m.pal.open {
		return
	}
	w := min(m.w-4, 76)
	inner := w - 4
	var body []string
	rules := m.filterRules()
	title := "SPAM FILTERS"
	switch {
	case c.form != nil:
		title = "NEW SPAM FILTER"
		if c.form.edit >= 0 {
			title = fmt.Sprintf("EDIT SPAM FILTER %d", c.form.edit+1)
		}
		body = m.formLines(inner)
	case rules == nil || len(*rules) == 0:
		body = append(body, th.Paint(th.Muted, false, "No filters yet. Filters hide or dim unwanted channel messages —"),
			th.Paint(th.Muted, false, "type a word, phrase, or name to match (regex patterns work too)."),
			"",
			th.Paint(th.Text, false, "Press n to add one. Or select a message in a channel (→) and press"),
			th.Paint(th.Text, false, "h to hide its sender, or H to hide similar messages."))
	default:
		for i, r := range *rules {
			mark, col := "●", th.Green
			if r.Off {
				mark, col = "○", th.Dim
			}
			where := "every channel"
			if len(r.Channels) > 0 {
				where = untrusted.Line(strings.Join(r.Channels, ", "))
			}
			head := fmt.Sprintf("%2d %s %-4s %-6s ", i+1, mark, actionName(r), matchName(r))
			tail := "  " + where
			pat := clip("/"+untrusted.Line(r.Pattern)+"/", max(inner-visibleWidth(head)-visibleWidth(tail)-2, 8))
			row := th.Paint(col, false, head) + th.Paint(th.Text, !r.Off, pat) + th.Paint(th.Dim, false, tail)
			if i == c.filterSel {
				row = th.Paint(th.Magenta, true, "▶") + row
			} else {
				row = " " + row
			}
			body = append(body, row)
		}
	}
	if c.form == nil {
		body = append(body, m.panelHints(inner)...)
	}
	if w < 40 || len(body)+2 > len(lines) {
		return
	}
	box := m.panel(title, body, w, len(body)+2, th.Magenta, true)
	x, top := (m.w-w)/2, (len(lines)-len(box))/2
	for j, b := range box {
		head, _ := take(lines[top+j], x, "")
		lines[top+j] = head + "\x1b[0m" + b + skip(lines[top+j], x+w)
	}
}

func (m *Model) panelHints(inner int) []string {
	c, th := &m.chats, m.th
	shown := "s show hidden"
	if c.showFiltered {
		shown = "s hide them again"
	}
	if c.filtered > 0 {
		shown += fmt.Sprintf(" (%d here)", c.filtered)
	}
	return []string{"",
		th.Paint(th.Dim, false, fitHints([]string{"↑↓ choose", "n add", "e edit", "space on/off", "d hide/dim", "x remove"}, inner)),
		th.Paint(th.Dim, false, fitHints([]string{shown, "esc close"}, inner))}
}
