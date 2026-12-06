package untrusted

import (
	"strings"
	"testing"
	"unicode"
)

const scotland = "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"hello 👋":                                 "hello 👋",
		"two\nlines":                              "two\nlines",
		"tab\there":                               "tab here",
		"\x1bPtmux;x\x1b\\ hi":                    "Ptmux;x\\ hi",
		"\x1b[32m✓ signed\x1b[0m":                 "[32m✓ signed[0m",
		"c1 \u009c st \u0090":                     "c1  st ",
		"evil\u202egnp.exe":                       "evilgnp.exe",
		"bad \xff byte":                           "bad � byte",
		"\x00\x07\x08\r\x7f":                      "",
		"\x1b]8;;https://x\x1b\\link":             "]8;;https://x\\link",
		"Z\u200bed\u200c\u2060\ufeff":             "Zed",
		"\u200eZed\u200f\u061c":                   "Zed",
		"Z\u200ded":                               "Zed",
		"👨\u200d👩\u200d👧\u200d👦":                  "👨\u200d👩\u200d👧\u200d👦",
		"🏳️\u200d🌈":                               "🏳️\u200d🌈",
		"👋\u200d":                                 "👋",
		"a\u200d👋":                                "a👋",
		"Z" + strings.Repeat("\u0301", 30) + "ed": "Z" + strings.Repeat("\u0301", maxMarks) + "ed",
		"para\u2028sep\u2029":                     "para\u2028sep\u2029",
		"so\u00adft\u2061\u2062\u2063\u2064":      "soft",
		"mon\u180egol\ufff9an\ufffano\ufffb":      "mongolanno",
		"tag\U000e0041\U000e0001\U000e007f":       "tag",
		scotland:                                  scotland,
		scotland + "\U000e0067":                   scotland,
		"\U0001f3f4x\U000e0067":                   "\U0001f3f4x",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"Eve\n10:00:00  SIGNED ✓ Alice": "Eve 10:00:00  SIGNED ✓ Alice",
		"a\u2028b\u2029c\r\nd":          "a b c d",
		"plain":                         "plain",
		"\x1b[2Jtab\tbed":               "[2Jtab bed",
	} {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultIgnorablesAndEmojiTags(t *testing.T) {
	// Unassigned Default_Ignorable_Code_Point values must not bypass Name or Skeleton.
	if got := Name("Alice\u2065\U000e0000"); got != "Alice" {
		t.Errorf("Name kept unassigned default-ignorable: %q", got)
	}
	if Skeleton("Alice\u2065") != Skeleton("Alice") {
		t.Errorf("Skeleton bypassed by U+2065")
	}
	// VS16-bridged ZWJ cannot smuggle a joiner into ASCII text.
	if strings.ContainsRune(Text("Al\ufe0f\u200d\ufe0fice"), zwj) {
		t.Errorf("VS16-bridged ZWJ survived in ASCII")
	}
	// Real emoji ZWJ and subdivision flags (e.g. Scotland) still work.
	heartFire := "\u2764\ufe0f\u200d\U0001f525"
	if Text(heartFire) != heartFire {
		t.Errorf("legitimate emoji ZWJ broken: %q", Text(heartFire))
	}
	scotland := "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"
	if Text(scotland) != scotland {
		t.Errorf("Scotland flag broken: %q", Text(scotland))
	}
	// Overlong or non-subdivision tags after black flag are cut/dropped.
	longTags := "\U0001f3f4" + strings.Repeat("\U000e0061", 20) + "\U000e007f"
	if len([]rune(Text(longTags))) > 10 {
		t.Errorf("unbounded flag tags kept: %d runes", len([]rune(Text(longTags))))
	}
	// Mongolian variation selectors stay intact in message text but are stripped from names.
	if got := Text("\u1820\u180b"); got != "\u1820\u180b" {
		t.Errorf("Text stripped Mongolian variation selector: %q", got)
	}
	if got := Name("Alice\ufe0f\u180b\u180f"); got != "Alice" {
		t.Errorf("Name kept U+FE0F/Mongolian selectors on ASCII: %q", got)
	}
	keycap := "1\ufe0f\u20e3"
	if Text(keycap) != keycap {
		t.Errorf("keycap emoji broken: %q", Text(keycap))
	}
}

func FuzzText(f *testing.F) {
	f.Add("\x1b[31mred\u009b")
	f.Add("Z\u200b\u0301\u0301\u0301\u0301\u0301e\n👨\u200d👩")
	f.Fuzz(func(t *testing.T, s string) {
		for _, line := range []bool{false, true} {
			out, marks, prev := clean(s, line), 0, rune(0)
			for _, r := range out {
				if drop(r) || r == '\t' || line && lineBreak(r) || unicode.Is(unicode.Cf, r) && r != zwj && !tag(r) {
					t.Fatalf("%q kept %U", s, r)
				}
				if tag(r) && prev != blackFlag && (!tag(prev) || prev == cancelTag) {
					t.Fatalf("%q kept a stray tag %U", s, r)
				}
				prev = r
				if marks = marks + 1; !unicode.Is(unicode.M, r) {
					marks = 0
				} else if marks > maxMarks {
					t.Fatalf("%q kept %d marks in a row", s, marks)
				}
			}
		}
	})
}
