package subs

import (
	"regexp"
	"strings"

	"golang.org/x/text/language"
)

// iso2 maps ISO 639-1 codes to the 639-2 forms that ISO3 doesn't give: the
// older bibliographic codes, and the written forms of Norwegian.
var iso2 = map[string][]string{
	"nl": {"dut"}, "de": {"ger"}, "fr": {"fre"}, "no": {"nob", "nno"}, "zh": {"chi"}, "cs": {"cze"}, "el": {"gre"},
	"is": {"ice"}, "ro": {"rum"}, "sk": {"slo"}, "fa": {"per"}, "ms": {"may"}, "mk": {"mac"}, "sq": {"alb"},
	"hy": {"arm"}, "eu": {"baq"}, "my": {"bur"}, "ka": {"geo"}, "cy": {"wel"}, "mi": {"mao"}, "bo": {"tib"},
}

var reLanguage = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)

// ValidLanguage reports whether lang is a code subtitles can be looked for in,
// like "en" or "pt-br". Such a code is safe in a file name.
func ValidLanguage(lang string) bool {
	if !reLanguage.MatchString(lang) {
		return false
	}
	_, err := language.ParseBase(lang[:2])
	return err == nil
}

// SameLanguage reports whether a track language (639-2 or BCP 47) is the
// language lang.
func SameLanguage(track, lang string) bool {
	track, lang = strings.ToLower(track), strings.ToLower(lang)
	if track == lang || strings.HasPrefix(track, lang+"-") {
		return true
	}
	for _, c := range iso2[lang] {
		if track == c {
			return true
		}
	}
	base, err := language.ParseBase(lang)
	return err == nil && len(track) == 3 && base.ISO3() == track
}
