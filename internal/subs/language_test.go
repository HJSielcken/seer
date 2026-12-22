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

func TestNameInfo(t *testing.T) {
	for in, want := range map[string]NameInfo{
		"": {}, ".en": {Lang: "en"}, ".eng": {Lang: "en"}, ".1.en": {Lang: "en"}, ".English": {Lang: "en"}, ".2_English": {Lang: "en"},
		".en.hi": {Lang: "en", HI: true}, ".hi": {Lang: "hi"}, ".English (SDH)": {Lang: "en", HI: true}, ".pt-br": {Lang: "pt-br"},
		".en.forced": {Lang: "en", Forced: true}, ".ger": {Lang: "de"}, ".whatever": {},
	} {
		if got := ParseSuffix(in); got != want {
			t.Errorf("suffix %q: %+v", in, got)
		}
	}
	for in, want := range map[string]NameInfo{
		"2_English": {Lang: "en"}, "It.2017.1080p": {}, "It.2017.nl": {Lang: "nl"}, "Dutch": {Lang: "nl"}, "3_eng,SDH": {Lang: "en", HI: true},
	} {
		if got := ParseName(in); got != want {
			t.Errorf("name %q: %+v", in, got)
		}
	}
}
