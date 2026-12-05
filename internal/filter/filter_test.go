package filter

import "testing"

func TestCheck(t *testing.T) {
	s, errs := Compile([]Rule{
		{Pattern: `(?i)buy now`, Match: "text"},
		{Pattern: `^Spammo$`, Match: "sender", Channels: []string{"public"}},
		{Pattern: `^Zed: .*\?$`, Action: "dim"},
		{Pattern: `anything`, Off: true},
		{Pattern: `(unclosed`},
		{Pattern: `x`, Match: "body"},
	})
	if len(errs) != 2 {
		t.Fatalf("errors %v", errs)
	}
	for _, c := range []struct {
		channel, sender, text string
		want                  Action
	}{
		{"#bristol", "Alice", "BUY NOW cheap", Hide},
		{"Public", "Spammo", "hello", Hide},
		{"#bristol", "Spammo", "hello", None},
		{"#bristol", "Zed", "coming?", Dim},
		{"#bristol", "Zed", "buy now?", Hide},
		{"#bristol", "Alice", "anything", None},
	} {
		if got := s.Check(c.channel, c.sender, c.text); got != c.want {
			t.Errorf("%s %s: %q = %v, want %v", c.channel, c.sender, c.text, got, c.want)
		}
	}
	var none *Set
	if !none.Empty() || none.Check("Public", "a", "b") != None {
		t.Error("a nil set filters nothing")
	}
}
