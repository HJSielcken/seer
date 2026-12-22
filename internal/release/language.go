package release

import (
	"slices"
	"strings"
)

// Values of config.Profile.Languages that aren't a language code.
const (
	LanguageOriginal = "original" // what the title was made in
	LanguageMulti    = "multi"    // several audio tracks, one of them the original
)

// languageWords are the words release names use for the language of the sound,
// by ISO 639-1 code. Two-letter codes are left out: "it" and "no" are words,
// and "NL" is mostly about subtitles.
var languageWords = map[string][]string{
	"ar": {"arabic", "ara"},
	"cs": {"czech", "cze", "ces"},
	"da": {"danish", "dan"},
	"de": {"german", "deutsch", "ger", "deu"},
	"el": {"greek", "gre", "ell"},
	"en": {"english", "eng"},
	"es": {"spanish", "castellano", "espanol", "latino", "spa", "esp"},
	"fi": {"finnish", "fin"},
	"fr": {"french", "truefrench", "vff", "vfq", "vf", "vf2", "vfi", "fre", "fra"},
	"he": {"hebrew", "heb"},
	"hi": {"hindi", "hin"},
	"hu": {"hungarian", "hun"},
	"it": {"italian", "ita"},
	"ja": {"japanese", "jpn", "jap"},
	"ko": {"korean", "kor"},
	"nl": {"dutch", "flemish", "dut", "nld"},
	"no": {"norwegian", "nor"},
	"pl": {"polish", "pol"},
	"pt": {"portuguese", "dublado", "por"},
	"ro": {"romanian", "rum", "ron"},
	"ru": {"russian", "rus"},
	"sv": {"swedish", "swe"},
	"ta": {"tamil", "tam"},
	"te": {"telugu", "tel"},
	"th": {"thai", "tha"},
	"tr": {"turkish", "tur"},
	"uk": {"ukrainian", "ukr"},
	"zh": {"chinese", "mandarin", "cantonese", "chi", "zho"},
}

// LanguageNames are the languages as people call them, by code.
var LanguageNames = map[string]string{"ar": "Arabic", "cs": "Czech", "da": "Danish", "de": "German", "el": "Greek",
	"en": "English", "es": "Spanish", "fi": "Finnish", "fr": "French", "he": "Hebrew", "hi": "Hindi", "hu": "Hungarian",
	"it": "Italian", "ja": "Japanese", "ko": "Korean", "nl": "Dutch", "no": "Norwegian", "pl": "Polish", "pt": "Portuguese",
	"ro": "Romanian", "ru": "Russian", "sv": "Swedish", "ta": "Tamil", "te": "Telugu", "th": "Thai", "tr": "Turkish",
	"uk": "Ukrainian", "zh": "Chinese"}

var languageOf = func() map[string]string {
	out := map[string]string{}
	for code, words := range languageWords {
		for _, w := range words {
			out[w] = code
		}
	}
	return out
}()

// Words that say the language next to them is about subtitles.
var subtitleWords = []string{"sub", "subs", "subbed", "subtitle", "subtitles", "subtitled", "softsub", "softsubs",
	"hardsub", "hardsubs", "hardcoded", "vost", "vostfr"}

// Words that can stand between the title and the quality next to a language.
var tagWords = append([]string{"dl", "dual", "multi", "audio", "dubbed", "dub", "proper", "repack", "internal", "uncut", "extended",
	"unrated", "remastered", "complete", "read", "nfo", "ac3", "dts", "aac", "dd", "ddp", "ac3d", "5", "1", "51", "imax", "hdr"}, subtitleWords...)

// parseLanguages reads which languages the sound is in from what follows the
// title. An episode's own title is in there too ("The French Teacher"), so
// before the quality a language only counts among other tags.
func parseLanguages(tail string) (langs []string, multi, dubbed bool) {
	// Who made it can be called FiN or TEL.
	tail = strings.TrimSpace(tail)
	if m := reGroup.FindStringSubmatchIndex(tail); m != nil && m[3]-m[2] == 3 && languageOf[strings.ToLower(tail[m[2]:m[3]])] != "" {
		tail = tail[:m[0]]
	}
	tags := tail
	if loc := firstQuality(tail); loc >= 0 {
		before := strings.Fields(Normalize(tail[:loc]))
		i := len(before)
		for i > 0 && (languageOf[before[i-1]] != "" || slices.Contains(tagWords, before[i-1]) || reYear.MatchString(before[i-1])) {
			i--
		}
		tags = strings.Join(before[i:], " ") + " " + tail[loc:]
	}
	words := strings.Fields(Normalize(tags))
	at := func(i int) string {
		if i < 0 || i >= len(words) {
			return ""
		}
		return words[i]
	}
	afterSub := false // "Sub.ITA.ENG" lists subtitles
	for i, w := range words {
		code := languageOf[w]
		isSub := slices.Contains(subtitleWords, w)
		switch {
		case code != "":
			if !afterSub && !slices.Contains(subtitleWords, at(i+1)) && !slices.Contains(langs, code) {
				langs = append(langs, code)
			}
			if code == "pt" && w == "dublado" {
				dubbed = true
			}
		case w == "multi", w == "dual":
			multi = multi || !slices.Contains(subtitleWords, at(i+1))
		case w == "dl":
			multi = multi || languageOf[at(i-1)] == "de" // "German.DL", but not "WEB-DL"
		case w == "dubbed", w == "dub":
			dubbed = true
		}
		afterSub = isSub || afterSub && code != ""
	}
	return langs, multi, dubbed
}

// firstQuality is where the quality starts in what follows the title, or -1.
func firstQuality(s string) int {
	first := -1
	mark := func(loc []int) {
		if loc != nil && (first < 0 || loc[0] < first) {
			first = loc[0]
		}
	}
	mark(reResolution.FindStringIndex(s))
	for _, x := range sources {
		mark(x.re.FindStringIndex(s))
	}
	for _, x := range codecs {
		mark(x.re.FindStringIndex(s))
	}
	return first
}

// wrongLanguage says why the language of a release isn't one of the accepted
// ones, or "" when it is. Without any language in the name it is assumed to be
// the original.
func wrongLanguage(in Info, original string, accepted []string) string {
	if len(accepted) == 0 || len(in.Languages) == 0 || in.Multi && slices.Contains(accepted, LanguageMulti) {
		return ""
	}
	if original == "cn" { // TMDB's own code for Cantonese
		original = "zh"
	}
	for _, l := range in.Languages {
		if slices.Contains(accepted, l) || l == original && slices.Contains(accepted, LanguageOriginal) {
			return ""
		}
	}
	names := make([]string, len(in.Languages))
	for i, l := range in.Languages {
		names[i] = LanguageNames[l]
	}
	what := "dubbed in "
	if slices.Contains(in.Languages, original) || original == "" && !in.Dubbed {
		what = "in "
	}
	return what + strings.Join(names, " and ")
}
