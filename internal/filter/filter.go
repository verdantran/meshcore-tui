// Package filter hides or dims channel messages that match regular expressions, for spam.
package filter

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Rule is one entry of config.toml's [[messages.filters]].
type Rule struct {
	Pattern  string   `toml:"pattern"`
	Match    string   `toml:"match,omitempty"`    // sender, text, or line (the default): "sender: text"
	Channels []string `toml:"channels,omitempty"` // channel names it applies to; every channel when empty
	Action   string   `toml:"action,omitempty"`   // hide (the default) or dim
	Off      bool     `toml:"off,omitempty"`
}

type Action int

const (
	None Action = iota
	Dim
	Hide
)

var Matches = []string{"line", "sender", "text"}

const (
	maxRules      = 200
	maxPatternLen = 512
)

// Check reports what's wrong with a rule, if anything.
func (r Rule) Check() error {
	if r.Pattern == "" {
		return fmt.Errorf("no pattern")
	}
	if len(r.Pattern) > maxPatternLen {
		return fmt.Errorf("pattern is longer than %d bytes", maxPatternLen)
	}
	if r.Match != "" && !slices.Contains(Matches, r.Match) {
		return fmt.Errorf("match %q isn't sender, text or line", r.Match)
	}
	if r.Action != "" && r.Action != "hide" && r.Action != "dim" {
		return fmt.Errorf("action %q isn't hide or dim", r.Action)
	}
	_, err := regexp.Compile(r.Pattern)
	return err
}

func (r Rule) action() Action {
	if r.Action == "dim" {
		return Dim
	}
	return Hide
}

type compiled struct {
	re       *regexp.Regexp
	match    string
	channels []string
	action   Action
}

// Set is the rules that are on, compiled once.
type Set struct{ rules []compiled }

// Compile builds a Set from the rules that are on, leaving out any that don't check, with an error for each by
// its number from 1.
func Compile(rules []Rule) (*Set, []error) {
	s := &Set{}
	var errs []error
	for i, r := range rules {
		if r.Off {
			continue
		}
		if len(s.rules) >= maxRules {
			errs = append(errs, fmt.Errorf("filter %d: at most %d active filters are supported", i+1, maxRules))
			break
		}
		if err := r.Check(); err != nil {
			errs = append(errs, fmt.Errorf("filter %d: %w", i+1, err))
			continue
		}
		s.rules = append(s.rules, compiled{regexp.MustCompile(r.Pattern), r.Match, r.Channels, r.action()})
	}
	return s, errs
}

func (s *Set) Empty() bool { return s == nil || len(s.rules) == 0 }

// Check is what the rules do to a channel message: hiding wins over dimming. sender should already be cleaned
// (untrusted.Name), so invisible characters can't slip past a rule.
func (s *Set) Check(channel, sender, text string) Action {
	if s == nil {
		return None
	}
	out := None
	for _, r := range s.rules {
		if r.action <= out || len(r.channels) > 0 && !slices.ContainsFunc(r.channels, func(c string) bool { return strings.EqualFold(c, channel) }) {
			continue
		}
		subject := sender + ": " + text
		switch r.match {
		case "sender":
			subject = sender
		case "text":
			subject = text
		}
		if r.re.MatchString(subject) {
			out = r.action
		}
	}
	return out
}
