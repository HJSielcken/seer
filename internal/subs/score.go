package subs

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Subtitles are scored the way Bazarr does it: every property a subtitle
// shares with the video adds points, and the score is the percentage of the
// points possible. The weights are Bazarr's.
var (
	episodeWeights = map[string]int{"hash": 359, "series": 160, "year": 90, "season": 30, "episode": 30,
		"source": 25, "group": 20, "audio": 1, "resolution": 1, "codec": 1, "service": 1, "hearing": 1}
	movieWeights = map[string]int{"hash": 179, "title": 60, "year": 40, "source": 30, "edition": 30,
		"group": 15, "audio": 1, "resolution": 1, "codec": 1, "service": 1, "hearing": 1}
)

const (
	maxEpisodeScore = 360
	maxMovieScore   = 180

	// Lowest percentages that are downloaded without asking. Bazarr has 70 for
	// movies, but a subtitle for any other source already gets 72.
	MinEpisodeScore = 90
	MinMovieScore   = 80
)

// Video is the file that subtitles are compared with.
type Video struct {
	Names      []string // release name and file name
	Resolution string   // when known from elsewhere, e.g. "1080p"
	Episode    bool     // an episode rather than a movie
	Special    bool     // an episode of season 0
}

type trait struct {
	kind, value string
	re          *regexp.Regexp
}

func tr(kind, value, re string) trait {
	return trait{kind, value, regexp.MustCompile(`(?i)\b(?:` + re + `)`)}
}

// Sources that share a master share their timing, so a WEB-DL and a WEBRip
// are the same source here, like a remux and a BDRip.
var traits = []trait{
	tr("source", "web", `web(?:dl|rip|hd)?\b|amzn\b|nf\b|dsnp\b|hmax\b|atvp\b`),
	tr("source", "bluray", `remux\b|blu[ .-]?ray|bdrip\b|brrip\b|bdremux\b|bd\b|hd[ .-]?dvd\b`),
	tr("source", "dvd", `dvd[ .-]?rip\b|dvd[59r]?\b|vhs(?:rip)?\b`),
	tr("source", "tv", `[as]?hdtv(?:rip)?\b|sdtv\b|tvrip\b`),
	tr("source", "air", `pdtv\b|dsr(?:ip)?\b|satrip\b|dvb(?:rip)?\b|ppv\b`),
	tr("source", "cam", `(?:hd)?cam(?:rip)?\b|telesync\b|hdts\b|telecine\b|hdtc\b`),
	tr("resolution", "2160p", `2160p\b|4k\b|uhd\b`),
	tr("resolution", "1080p", `1080[pi]\b`),
	tr("resolution", "720p", `720p\b`),
	tr("resolution", "576p", `576[pi]\b`),
	tr("resolution", "480p", `480[pi]\b`),
	tr("codec", "h265", `[xh][ .]?265\b|hevc\b`),
	tr("codec", "h264", `[xh][ .]?264\b|avc\b`),
	tr("codec", "av1", `av1\b`),
	tr("codec", "xvid", `xvid\b|divx\b`),
	tr("audio", "eac3", `ddp(?:\d|a|\b)|dd\+|e-?ac-?3\b`),
	tr("audio", "ac3", `ac-?3\b|dd[257][ .]?[01]\b`),
	tr("audio", "truehd", `truehd`),
	tr("audio", "dts", `dts(?:-?hd|-?x)?\b`),
	tr("audio", "aac", `aac`),
	tr("audio", "flac", `flac`),
	tr("audio", "opus", `opus\b`),
	tr("audio", "mp3", `mp3\b`),
	tr("service", "amazon", `amzn\b`),
	tr("service", "netflix", `nf\b|netflix\b`),
	tr("service", "disney", `dsnp\b`),
	tr("service", "hbo", `hmax\b`),
	tr("service", "apple", `atvp\b`),
	tr("service", "hulu", `hulu\b`),
	tr("service", "peacock", `pcok\b`),
	tr("service", "paramount", `pmtp\b`),
	tr("edition", "extended", `extended\b`),
	tr("edition", "director", `director'?s[ .]?cut\b|dc\b`),
	tr("edition", "theatrical", `theatrical\b`),
	tr("edition", "unrated", `unrated\b`),
	tr("edition", "uncut", `uncut\b`),
	tr("edition", "final", `final[ .]cut\b`),
	tr("edition", "ultimate", `ultimate[ .](?:cut|edition)\b`),
	tr("edition", "special", `special[ .]edition\b`),
	tr("edition", "remastered", `remastered\b`),
	tr("edition", "imax", `imax\b`),
	tr("edition", "criterion", `criterion\b`),
}

var (
	reVideoExt  = regexp.MustCompile(`(?i)\.(?:mkv|mp4|m4v|avi|mov|webm|srt|sub|ass)$`)
	reTitleEnd  = regexp.MustCompile(`(?i)\b(?:s\d{1,2}[ ._-]?e\d{1,3}|\d{1,2}x\d{2,3}|(?:19[2-9]|20[0-4])\d)\b`)
	reGroup     = regexp.MustCompile(`[^\s-]-([A-Za-z0-9]+)(?:\.(?i:mx|am|ag|lt|bz))?(?:[ ._]?\[[^\]]+\])?$`)
	reGroupTag  = regexp.MustCompile(`\[([A-Za-z0-9]+)(?:\.[A-Za-z]{2,3})?\]$`)
	reNotAGroup = regexp.MustCompile(`(?i)^(?:dl|rip|ray|hd|ma|x|\d+|\d+(?:p|bit))$`)
	sameGroups  = [][]string{{"lol", "dimension"}, {"asap", "immerse", "fleet"}, {"avs", "sva"}, {"yts", "yify"}}
)

// describe reads the properties from release names. Several names, or a name
// listing several releases, add up.
func describe(names ...string) map[string][]string {
	out := map[string][]string{}
	add := func(kind, value string) {
		if !slices.Contains(out[kind], value) {
			out[kind] = append(out[kind], value)
		}
	}
	for _, name := range names {
		for _, n := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(",/|\r\n", r) }) {
			n = reVideoExt.ReplaceAllString(strings.TrimSpace(n), "")
			found := readTraits(afterTitle(n))
			if len(found) == 0 {
				found = readTraits(n)
			}
			for _, t := range found {
				add(t.kind, t.value)
			}
			// Without any quality in the name, the last word is no group.
			if len(found) > 0 {
				if g := releaseGroup(n); g != "" {
					add("group", g)
				}
			}
		}
	}
	return out
}

func readTraits(s string) []trait {
	s = strings.ReplaceAll(s, "_", " ")
	var out []trait
	for _, t := range traits {
		if t.re.MatchString(s) {
			out = append(out, t)
		}
	}
	return out
}

// afterTitle drops the title, so that "Uncut Gems" is not an uncut edition.
func afterTitle(s string) string {
	all := reTitleEnd.FindAllStringIndex(strings.ReplaceAll(s, "_", " "), -1)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i][0] > 0 {
			return s[all[i][1]:]
		}
	}
	return s
}

func releaseGroup(s string) string {
	m := reGroup.FindStringSubmatch(s)
	if m == nil || reNotAGroup.MatchString(m[1]) {
		m = reGroupTag.FindStringSubmatch(s)
	}
	if m == nil || reNotAGroup.MatchString(m[1]) || len(readTraits(m[1])) > 0 {
		return ""
	}
	return canonicalGroup(strings.ToLower(m[1]))
}

// canonicalGroup gives groups that release the same files one name.
func canonicalGroup(g string) string {
	for _, same := range sameGroups {
		if slices.Contains(same, g) {
			return same[0]
		}
	}
	return g
}

// Rank scores the candidates for a video and puts the best match first. They
// are expected to be for the right movie or episode, since the search is by id.
// Equal scores go by rating and then downloads; forced ones, machine
// translations and subtitles that may be for something else go last.
func Rank(cands []Subtitle, v Video) []Subtitle {
	video := describe(v.Names...)
	if v.Resolution != "" {
		video["resolution"] = []string{strings.ToLower(v.Resolution)}
	}
	type scored struct {
		sub              Subtitle
		points, noHashed int
	}
	list := make([]scored, 0, len(cands))
	for _, c := range cands {
		points, noHash, hashed := score(c, video, v)
		top := maxMovieScore
		if v.Episode {
			top = maxEpisodeScore
		}
		c.HashMatch = hashed
		c.Score = math.Floor(float64(points)*1000/float64(top)) / 10
		list = append(list, scored{c, points, noHash})
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		switch {
		case a.sub.Uncertain != b.sub.Uncertain:
			return b.sub.Uncertain
		case a.sub.MachineMade != b.sub.MachineMade:
			return b.sub.MachineMade
		case a.sub.Forced != b.sub.Forced:
			return b.sub.Forced
		case a.points != b.points:
			return a.points > b.points
		case a.noHashed != b.noHashed:
			return a.noHashed > b.noHashed
		case a.sub.Rating != b.sub.Rating:
			return a.sub.Rating > b.sub.Rating
		case a.sub.Votes != b.sub.Votes:
			return a.sub.Votes > b.sub.Votes
		}
		return a.sub.Downloads > b.sub.Downloads
	})
	out := make([]Subtitle, len(list))
	for i, s := range list {
		out[i] = s.sub
	}
	return out
}

// score returns the points with and without the hash, and whether the hash
// match counted.
func score(c Subtitle, video map[string][]string, v Video) (points, noHash int, hashed bool) {
	weights, matched := movieWeights, map[string]bool{"title": true, "year": true}
	if v.Episode {
		weights, matched = episodeWeights, map[string]bool{"series": true, "year": true, "season": true, "episode": true}
	}
	sub := describe(c.Release)
	for _, kind := range []string{"source", "group", "resolution", "codec", "audio", "edition", "service"} {
		matched[kind] = slices.ContainsFunc(video[kind], func(x string) bool { return slices.Contains(sub[kind], x) })
	}
	// SubVault often names no more than the group, e.g. "LOL" or "WEB.NTb".
	if !matched["group"] && c.Provider == NameSubVault {
		matched["group"] = slices.ContainsFunc(video["group"], func(g string) bool { return namesGroup(c.Release, g) })
	}
	// Naming no edition or streaming service on either side is a match too.
	for _, kind := range []string{"edition", "service"} {
		if len(video[kind]) == 0 && len(sub[kind]) == 0 {
			matched[kind] = true
		}
	}
	matched["hearing"] = !c.HearingImpair

	for kind, ok := range matched {
		if ok {
			noHash += weights[kind]
		}
	}
	// Hashes on OpenSubtitles are sometimes wrong, so one only counts when the
	// release agrees with it. Specials are often numbered differently.
	valid := matched["source"] && (v.Episode || matched["codec"])
	if !c.HashMatch || !valid && !v.Special {
		return noHash, noHash, false
	}
	points = weights["hash"]
	if matched["hearing"] {
		points += weights["hearing"]
	}
	return points, noHash, true
}

// namesGroup reports whether a word of s is the given release group.
func namesGroup(s, group string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if canonicalGroup(w) == group {
			return true
		}
	}
	return false
}

// Pick returns the candidates that are good enough to download without asking,
// best first.
func Pick(cands []Subtitle, v Video) []Subtitle {
	least := float64(MinMovieScore)
	if v.Episode {
		least = MinEpisodeScore
	}
	var out []Subtitle
	for _, c := range Rank(cands, v) {
		if !c.MachineMade && !c.Uncertain && !c.Forced && c.Score >= least {
			out = append(out, c)
		}
	}
	return out
}
