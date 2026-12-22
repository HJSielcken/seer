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

// NameInfo is what the name of a subtitle file tells.
type NameInfo struct {
	Lang   string // like "en" or "pt-br", "" when it doesn't tell
	Forced bool
	HI     bool // named as being for the hearing-impaired
}

var reNameParts = regexp.MustCompile(`[\s._,()\[\]]+`)

// ParseSuffix reads what follows the name of the video in the name of its
// subtitle, like ".en", ".2.eng.forced", ".English.SDH" or "".
func ParseSuffix(suffix string) NameInfo { return parseName(suffix, true) }

// ParseName reads the whole name of a subtitle file without its extension,
// like "2_English" or "Movie.2021.en". A code only counts at the end, as words
// like "it" are codes too.
func ParseName(name string) NameInfo { return parseName(name, false) }

func parseName(name string, codes bool) NameInfo {
	var out NameInfo
	parts := strings.FieldsFunc(reNameParts.ReplaceAllString(name, " "), func(r rune) bool { return r == ' ' })
	last := true // nothing but marks came after this part
	hindi := false
	for i := len(parts) - 1; i >= 0; i-- {
		p := strings.ToLower(parts[i])
		switch p {
		case "forced":
			out.Forced = true
			continue
		case "sdh", "cc":
			out.HI = true
			continue
		case "hi": // also Hindi, if there is no other language
			hindi = hindi || codes || last
			continue
		}
		if out.Lang == "" {
			if codes || last {
				out.Lang = codeLanguage(p)
			}
			if out.Lang == "" {
				out.Lang = namedLanguage(p)
			}
		}
		last = false
	}
	if hindi {
		if out.Lang == "" {
			out.Lang = "hi"
		} else {
			out.HI = true
		}
	}
	return out
}

// LanguageCode turns the language of a track into a code like "en" or
// "pt-br". It is "" when it isn't known.
func LanguageCode(track string) string {
	track = strings.ToLower(track)
	if c := codeLanguage(track); c != "" {
		return c
	}
	base, _, _ := strings.Cut(track, "-") // "es-419"
	return codeLanguage(base)
}

// codeLanguage turns "en", "eng", "ger" or "pt-br" into the code seer uses.
func codeLanguage(p string) string {
	if ValidLanguage(p) {
		return p
	}
	if len(p) != 3 {
		return ""
	}
	for code, others := range iso2 {
		for _, o := range others {
			if o == p {
				return code
			}
		}
	}
	base, err := language.ParseBase(p)
	if err != nil || len(base.String()) != 2 {
		return ""
	}
	return base.String()
}

func namedLanguage(p string) string {
	for code, name := range languageNames {
		if strings.EqualFold(name, p) {
			return code
		}
	}
	return ""
}
