package subs

import "testing"

func TestLanguages(t *testing.T) {
	for _, l := range []string{"en", "nl", "pt-br", "zh-cn", "el"} {
		if !ValidLanguage(l) {
			t.Errorf("%q is a language", l)
		}
	}
	for _, l := range []string{"", "e", "EN", "eng", "qq", "../x", "en/", "pt-"} {
		if ValidLanguage(l) {
			t.Errorf("%q is no language", l)
		}
	}
	for _, c := range [][2]string{{"ger", "de"}, {"deu", "de"}, {"dut", "nl"}, {"nob", "no"}, {"nor", "no"}, {"gre", "el"}, {"ell", "el"},
		{"tur", "tr"}, {"pt-BR", "pt-br"}, {"pt-BR", "pt"}} {
		if !SameLanguage(c[0], c[1]) {
			t.Errorf("%s is %s", c[0], c[1])
		}
	}
	if SameLanguage("swe", "tr") || SameLanguage("por", "pt-br") || SameLanguage("und", "en") {
		t.Error("different languages")
	}
}
