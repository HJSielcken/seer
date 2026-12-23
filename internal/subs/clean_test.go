package subs

import (
	"strings"
	"testing"
)

func TestStripHI(t *testing.T) {
	for in, want := range map[string]string{
		"Hello there.":                           "Hello there.",
		"[DOOR CREAKS]":                          "",
		"[door\ncreaks] Hello":                   "Hello",
		"(whispers) Come [sighs] here.":          "Come here.",
		"Well [sighs], no.":                      "Well, no.",
		"JOHN: Hi.":                              "Hi.",
		"- JOHN: Hi.\n- MARY: Hello.":            "- Hi.\n- Hello.",
		"- [sighs]\n- Hello.":                    "Hello.",
		"-[sighs] No.\n-Yes.":                    "- No.\n-Yes.",
		"MAN #2: Run!":                           "Run!",
		"2ND MAN: Run!":                          "Run!",
		"DR. O'NEIL (V.O.): Run!":                "Run!",
		"[JOHN]: Hi.":                            "Hi.",
		"John [on phone]: Hi.":                   "Hi.",
		"<i>JOHN:</i> Hi.":                       "Hi.",
		"<i>[music\nplaying]</i>":                "",
		"<i>[sighs]\nHello.</i>":                 "<i>Hello.</i>",
		"<i>[sighs] Hello.</i>":                  "<i>Hello.</i>",
		"{\\an8}[DOOR]\nHello":                   "{\\an8}Hello",
		"{\\an8}[DOOR]":                          "",
		"♪ ♪":                                    "",
		"♪ La la\nla la ♪":                       "",
		"♪ La la\n♪ la la":                       "",
		"♪ La la la\n- What?":                    "- What?",
		"♪ Hey ♪ Turn it off.":                   "Turn it off.",
		"♪ <i>La la\nla</i> ♪":                   "",
		"(sighs (deeply)) No.":                   "No.",
		"- What?\n- (gasps)":                     "What?",
		"ÉMILE: Oui.":                            "Oui.",
		"（笑） はい":                                 "はい",
		"I: Claudius":                            "I: Claudius",
		"MEET ME AT 12:30":                       "MEET ME AT 12:30",
		"Listen: go.":                            "Listen: go.",
		"He said: [laughs] no.":                  "He said: no.",
		"He's not even (an ethnic) Sherpa.":      "He's not even (an ethnic) Sherpa.",
		"He's not even (an ethnic)\nSherpa.":     "He's not even (an ethnic)\nSherpa.",
		"It is (as (some) say) over.":            "It is (as (some) say) over.",
		"[in Tibetan] He is (an ethnic) Sherpa.": "He is (an ethnic) Sherpa.",
		"JOHN: He is (an ethnic) Sherpa.":        "He is (an ethnic) Sherpa.",
		"Stop. (sighs) Come on.":                 "Stop. Come on.",
		"Well, (sighs) I know.":                  "Well, I know.",
		"I know (door slams)":                    "I know",
		"I know (laughs).":                       "I know.",
		"I know\n(door slams) nothing.":          "I know\nnothing.",
		"- I know (laughs)\n- Me too.":           "- I know\n- Me too.",
		"John (on phone): Hi.":                   "Hi.",
		"...":                                    "...",
		"I owe you $5 - or 6.":                   "I owe you $5 - or 6.",
	} {
		got, parts := StripHI(in)
		if got != want {
			t.Errorf("StripHI(%q) = %q, want %q", in, got, want)
		}
		if (parts == nil) != (in == want) {
			t.Errorf("StripHI(%q): parts = %v", in, parts)
		}
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		if parts != nil && b.String() != in {
			t.Errorf("parts of %q make %q", in, b.String())
		}
	}
}

func TestParseSRT(t *testing.T) {
	// A blank line inside a cue, none between cues, and a number as text.
	in := "\ufeff1\r\n00:00:01,000 --> 00:00:02,000\r\nOne\r\n\r\ntwo\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n1984\r\n\r\n3\r\n00:00:05,000 --> 00:00:06,000\r\n"
	got := ParseSRT([]byte(in))
	if len(got) != 3 || got[0].Text != "One\n\ntwo" || got[1].Text != "1984" || got[1].Number != "2" || got[2].Text != "" {
		t.Fatalf("cues = %+v", got)
	}
	if out := string(FormatSRT(got[1:])); out != "2\n00:00:03,000 --> 00:00:04,000\n1984\n" {
		t.Fatalf("srt = %q", out)
	}
	if s := Decode([]byte("\xff\xfeH\x00i\x00")); s != "Hi" {
		t.Fatalf("utf-16 = %q", s)
	}
}
