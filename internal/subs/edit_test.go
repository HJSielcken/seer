package subs

import "testing"

func TestReplaceWord(t *testing.T) {
	for _, c := range []struct {
		text, find, to string
		part           bool
		want           string
	}{
		{"mcnulty, it's mcnulty's.", "mcnulty", "McNulty", false, "McNulty, it's McNulty's."},
		{"bunk in a bunker", "bunk", "Bunk", false, "Bunk in a bunker"},
		{"bunk in a bunker", "bunk", "Bunk", true, "Bunk in a Bunker"},
		{"<i>i know, i'm in</i>", "i", "I", false, "<i>I know, I'm in</i>"},
		{"<i>in</i>", "i", "I", true, "<i>In</i>"},
		{"MCNULTY", "mcnulty", "McNulty", false, "MCNULTY"},
		{"omar\nomar", "omar", "Omar", false, "Omar\nOmar"},
		{"renée née", "née", "Née", false, "renée Née"},
		{"a", "", "b", false, "a"},
	} {
		if got := ReplaceWord(c.text, c.find, c.to, c.part); got != c.want {
			t.Errorf("%q: %q, want %q", c.text, got, c.want)
		}
	}
}

func TestCueText(t *testing.T) {
	if got, err := CueText(" One\r\n\r\n two "); got != "One\ntwo" || err != nil {
		t.Errorf("%q %v", got, err)
	}
	if _, err := CueText("a\n00:00:01,000 --> 00:00:02,000"); err == nil {
		t.Error("a timing line passes")
	}
}
