// Package release parses torrent release names and scores them against the
// quality profile.
package release

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/HJSielcken/seer/internal/config"
)

// Release is a search result from any indexer.
type Release struct {
	Title    string `json:"title"`
	Indexer  string `json:"indexer"`
	InfoHash string `json:"infoHash"`
	Magnet   string `json:"magnet"`
	// TorrentURL is used when no magnet is known (e.g. some Torznab feeds).
	TorrentURL string `json:"torrentUrl,omitempty"`
	// PageURL is where the magnet and info hash are when the list of the
	// indexer doesn't have them (indexer.Resolver).
	PageURL string `json:"pageUrl,omitempty"`
	// InfoURL is the page of the release on the site, for people to open.
	InfoURL string `json:"infoUrl,omitempty"`
	// Also is where else the same torrent was found.
	Also     []Place `json:"also,omitempty"`
	Size     int64   `json:"size"`
	Seeders  int     `json:"seeders"`
	Leechers int     `json:"leechers"`
	IMDBID   string  `json:"imdbId,omitempty"`
	// Quality hints supplied by the indexer (YTS) override parsing.
	Resolution string `json:"resolution,omitempty"`
	// Season and Episode supplied by the indexer (EZTV); zero if unknown.
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
}

// Place is a site that has a release.
type Place struct {
	Indexer string `json:"indexer"`
	InfoURL string `json:"infoUrl,omitempty"`
}

// Info is what we can learn from a release name.
type Info struct {
	Title      string `json:"title"` // normalised title part
	Year       int    `json:"year"`
	Resolution string `json:"resolution"`
	Source     string `json:"source"`
	Codec      string `json:"codec"`
	Seasons    []int  `json:"seasons"`  // one or more for packs
	Episodes   []int  `json:"episodes"` // empty for season packs
	Complete   bool   `json:"complete"` // "complete series" style packs
	Proper     bool   `json:"proper"`
	Cam        bool   `json:"cam"`
	Group      string `json:"-"` // who made it, lower case
	// Languages of the sound, when the name tells (ISO 639-1).
	Languages []string `json:"languages"`
	Multi     bool     `json:"multi"`  // several audio tracks
	Dubbed    bool     `json:"dubbed"` // the name says so
}

const (
	ordinals  = "first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth"
	cardinals = "one|two|three|four|five|six|seven|eight|nine|ten"
)

var (
	reResolution = regexp.MustCompile(`(?i)\b(2160p|4k|uhd|1080[pi]|720p|576p|480p)\b`)
	reYear       = regexp.MustCompile(`\b(19[2-9]\d|20[0-4]\d)\b`)
	reSxE        = regexp.MustCompile(`(?i)\bS(\d{1,2})[ ._-]?E(\d{1,3})(?:(?:[ ._-]?E|-E?)(\d{1,3}))?\b`)
	reNxN        = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{2,3})\b`)
	reSeasonRng  = regexp.MustCompile(`(?i)\bS(\d{1,2})[ ._-]?-[ ._-]?S?(\d{1,2})\b`)
	reSeason     = regexp.MustCompile(`(?i)\b(?:S|Season[ ._-]?)(\d{1,2})\b`)
	// "Season 1-5", "Seasons 1 to 5", "Season 1 & 2".
	reSeasonsRng = regexp.MustCompile(`(?i)\bSeasons?[ ._-]*(\d{1,2})((?:[ ._]*(?:-|–|&|\+|\bto\b|\bthru\b|\bthrough\b|\band\b)[ ._]*(?:S(?:eason)?[ ._]*)?\d{1,2}\b)+)`)
	reNumber     = regexp.MustCompile(`\d+`)
	// "The Complete First Season", "2nd Season", "Season One".
	reSeasonWord = regexp.MustCompile(`(?i)\b(?:the[ ._-]+)?(?:complete[ ._-]+)?(?:(` + ordinals + `|\d{1,2}(?:st|nd|rd|th))[ ._-]+season|season[ ._-]+(` + cardinals + `))\b`)
	reComplete   = regexp.MustCompile(`(?i)\b(?:the[ ._-]+)?complete\b`)
	reProper     = regexp.MustCompile(`(?i)\b(proper|repack)\b`)
	rePack       = regexp.MustCompile(`(?i)\b(collection|pack|trilogy|duology|quadrilogy|anthology|saga|box ?set)\b`)
	reCam        = regexp.MustCompile(`(?i)\b(cam|camrip|hdcam|ts|hdts|telesync|tc|telecine|hdtc|scr|screener|dvdscr)\b`)
	reGroup      = regexp.MustCompile(`-([A-Za-z0-9]{3,})(?:\[[^\]]*\])?$`)
	reNonWord    = regexp.MustCompile(`[^a-z0-9]+`)
	sources      = []struct {
		re   *regexp.Regexp
		name string
	}{
		{regexp.MustCompile(`(?i)\b(remux)\b`), "remux"},
		{regexp.MustCompile(`(?i)\b(blu[ .-]?ray|bdrip|brrip|bd)\b`), "bluray"},
		{regexp.MustCompile(`(?i)\b(web[ .-]?dl|webdl|amzn|nf|dsnp|hmax|atvp)\b`), "webdl"},
		{regexp.MustCompile(`(?i)\b(web[ .-]?rip|web)\b`), "webrip"},
		{regexp.MustCompile(`(?i)\b(hdtv|pdtv)\b`), "hdtv"},
		{regexp.MustCompile(`(?i)\b(dvd[ .-]?rip|dvd)\b`), "dvd"},
	}
	codecs = []struct {
		re   *regexp.Regexp
		name string
	}{
		{regexp.MustCompile(`(?i)\b(x265|h\.?265|hevc)\b`), "x265"},
		{regexp.MustCompile(`(?i)\b(av1)\b`), "av1"},
		{regexp.MustCompile(`(?i)\b(x264|h\.?264|avc)\b`), "x264"},
		{regexp.MustCompile(`(?i)\b(xvid|divx)\b`), "xvid"},
	}
)

// Parse extracts metadata from a release title.
func Parse(name string) Info {
	var in Info
	s := strings.NewReplacer("_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(name)

	if m := reResolution.FindStringSubmatch(s); m != nil {
		switch r := strings.ToLower(m[1]); r {
		case "4k", "uhd":
			in.Resolution = "2160p"
		case "1080i":
			in.Resolution = "1080p"
		default:
			in.Resolution = r
		}
	}
	for _, src := range sources {
		if src.re.MatchString(s) {
			in.Source = src.name
			break
		}
	}
	for _, c := range codecs {
		if c.re.MatchString(s) {
			in.Codec = c.name
			break
		}
	}
	if m := reGroup.FindStringSubmatch(strings.TrimSpace(name)); m != nil {
		in.Group = strings.ToLower(m[1])
	}
	in.Proper = reProper.MatchString(s)
	in.Cam = reCam.MatchString(s)

	// Title ends where the first episode/season/year/quality marker starts.
	cut := len(s)
	mark := func(loc []int) {
		if loc != nil && loc[0] < cut && loc[0] > 0 {
			cut = loc[0]
		}
	}

	if m := reSxE.FindStringSubmatchIndex(s); m != nil {
		mark(m)
		sn, _ := strconv.Atoi(s[m[2]:m[3]])
		e1, _ := strconv.Atoi(s[m[4]:m[5]])
		in.Seasons = []int{sn}
		in.Episodes = []int{e1}
		if m[6] >= 0 {
			if e2, _ := strconv.Atoi(s[m[6]:m[7]]); e2 > e1 && e2-e1 < 50 {
				for e := e1 + 1; e <= e2; e++ {
					in.Episodes = append(in.Episodes, e)
				}
			}
		}
	} else if m := reNxN.FindStringSubmatchIndex(s); m != nil && s[m[4]:m[5]] != "264" && s[m[4]:m[5]] != "265" {
		mark(m)
		sn, _ := strconv.Atoi(s[m[2]:m[3]])
		ep, _ := strconv.Atoi(s[m[4]:m[5]])
		in.Seasons, in.Episodes = []int{sn}, []int{ep}
	} else if m := reSeasonRng.FindStringSubmatchIndex(s); m != nil {
		mark(m)
		a, _ := strconv.Atoi(s[m[2]:m[3]])
		b, _ := strconv.Atoi(s[m[4]:m[5]])
		// "S01-S02-S03-S05" style chains: extend to the highest season named.
		for _, sm := range reSeason.FindAllStringSubmatch(s[m[0]:], -1) {
			if n, _ := strconv.Atoi(sm[1]); n > b {
				b = n
			}
		}
		for sn := a; sn <= b && b-a < 50; sn++ {
			in.Seasons = append(in.Seasons, sn)
		}
	} else if m := reSeasonsRng.FindStringSubmatchIndex(s); m != nil {
		mark(m)
		a, _ := strconv.Atoi(s[m[2]:m[3]])
		b := a
		for _, v := range reNumber.FindAllString(s[m[4]:m[5]], -1) {
			n, _ := strconv.Atoi(v)
			a, b = min(a, n), max(b, n)
		}
		for sn := a; sn <= b; sn++ {
			in.Seasons = append(in.Seasons, sn)
		}
	} else if all := reSeason.FindAllStringSubmatchIndex(s, -1); all != nil {
		mark(all[0])
		for _, m := range all {
			sn, _ := strconv.Atoi(s[m[2]:m[3]])
			in.Seasons = appendUnique(in.Seasons, sn)
		}
	} else if m := reSeasonWord.FindStringSubmatch(s); m != nil {
		mark(reSeasonWord.FindStringIndex(s))
		word := strings.ToLower(m[1] + m[2])
		sn, _ := strconv.Atoi(reNumber.FindString(word))
		if sn == 0 {
			sn = 1 + max(slices.Index(strings.Split(ordinals, "|"), word), slices.Index(strings.Split(cardinals, "|"), word))
		}
		in.Seasons = []int{sn}
	}
	in.Complete = reComplete.MatchString(s)
	if in.Complete {
		mark(reComplete.FindStringIndex(s))
	}

	// The year is the last plausible year before quality markers, so titles
	// like "2001 A Space Odyssey 1968" work.
	years := reYear.FindAllStringSubmatchIndex(s, -1)
	for i := len(years) - 1; i >= 0; i-- {
		loc := years[i]
		if loc[0] == 0 {
			continue
		}
		if loc[0] <= cut {
			in.Year, _ = strconv.Atoi(s[loc[2]:loc[3]])
			cut = loc[0]
			break
		}
	}
	mark(reResolution.FindStringIndex(s))
	in.Title = Normalize(s[:cut])
	in.Languages, in.Multi, in.Dubbed = parseLanguages(s[cut:])
	return in
}

var foldLetters = strings.NewReplacer("ß", "ss", "æ", "ae", "Æ", "AE", "œ", "oe", "Œ", "OE", "ø", "o", "Ø", "O",
	"ł", "l", "Ł", "L", "đ", "d", "Đ", "D", "ð", "d", "Ð", "D", "þ", "th", "Þ", "Th", "ı", "i", "’", "'", "‘", "'", "`", "'", "´", "'")

// Fold takes the accents off Latin letters, as release names don't have them.
// Other scripts stay as they are: й is a letter of its own.
func Fold(s string) string {
	var out strings.Builder
	latin := false
	for _, r := range norm.NFD.String(foldLetters.Replace(s)) {
		if unicode.Is(unicode.Mn, r) && latin {
			continue
		}
		latin = unicode.Is(unicode.Latin, r)
		out.WriteRune(r)
	}
	return norm.NFC.String(out.String())
}

// Normalize lowercases a title and strips punctuation for comparisons.
func Normalize(t string) string {
	t = strings.ToLower(Fold(t))
	t = strings.ReplaceAll(t, "&", " and ")
	t = strings.ReplaceAll(t, "'", "")
	t = reNonWord.ReplaceAllString(t, " ")
	return strings.TrimSpace(t)
}

func appendUnique(xs []int, v int) []int {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

// Target describes what we are looking for.
type Target struct {
	Type   string   // movie | tv
	Titles []string // title and original title
	// AltTitles are less certain: they count only with the right year in the
	// name. A series with a title of several words doesn't need it.
	AltTitles []string
	Year      int
	IMDBID    string
	Season    int // tv: season wanted
	Episode   int // tv: 0 = season pack wanted
	// Runtime in minutes of the movie, the episode or the whole season; 0
	// when it isn't known.
	Runtime int
	// Resolutions wanted for this title, best first; empty uses the profile.
	Resolutions []string
	// OriginalLanguage is the ISO 639-1 code of what it was made in, "" when
	// that isn't known.
	OriginalLanguage string
}

// Scored is a release with its evaluation.
type Scored struct {
	Release
	Info     Info     `json:"info"`
	Score    int      `json:"score"`
	PerHour  int      `json:"mbPerHour"` // 0 when the size or length isn't known
	Rejected []string `json:"rejected"`
}

func (s Scored) Accepted() bool { return len(s.Rejected) == 0 }

// Running times in minutes to go by when the real one isn't known.
const (
	MovieRuntime   = 120
	EpisodeRuntime = 45
)

// Resolutions seer can tell apart, best first.
var Resolutions = []string{"2160p", "1080p", "720p", "576p", "480p"}

var sourceScore = map[string]int{"remux": 50, "bluray": 40, "webdl": 40, "webrip": 30, "hdtv": 20, "dvd": 10}

// goodRatio is how much a resolution needs compared to 1080p. The slider in
// web/src/settings.jsx shows the same.
var goodRatio = map[string]float64{"2160p": 3, "1080p": 1, "720p": 0.5, "576p": 0.25, "480p": 0.25}

// smallPenalty is what a release loses for being smaller than is good for its
// resolution: more the further it is below, at most 200 points. x265 and AV1
// need 40% less for the same picture.
func smallPenalty(perHour float64, in Info, p config.Profile) int {
	good := float64(p.GoodHour) * goodRatio[in.Resolution]
	if in.Codec == "x265" || in.Codec == "av1" {
		good *= 0.6
	}
	if perHour >= good {
		return 0
	}
	return int(math.Round(200 * (1 - perHour/good)))
}

// Evaluate checks r against target and profile and computes a score.
func Evaluate(r Release, t Target, p config.Profile) Scored {
	in := Parse(r.Title)
	if r.Resolution != "" {
		in.Resolution = r.Resolution
	}
	if r.Season > 0 {
		in.Seasons = []int{r.Season}
		if r.Episode > 0 {
			in.Episodes = []int{r.Episode}
		}
	}
	s := Scored{Release: r, Info: in, Rejected: []string{}}
	reject := func(reason string) { s.Rejected = append(s.Rejected, reason) }

	// Identity: the title must always match (indexers' IMDb ids are not
	// always right); a differing IMDb id rejects.
	if t.IMDBID != "" && r.IMDBID != "" && !strings.EqualFold(t.IMDBID, r.IMDBID) {
		reject("different IMDb id")
	}
	if !titleMatches(in.Title, t.Titles) && !altMatches(in, t) {
		reject("title does not match")
	}
	if t.Type == "movie" && t.Year > 0 {
		sameID := t.IMDBID != "" && strings.EqualFold(t.IMDBID, r.IMDBID)
		if in.Year > 0 && abs(in.Year-t.Year) > 1 {
			reject("wrong year")
		} else if in.Year == 0 && !sameID {
			reject("no year in name") // there may be several with this title
		}
	}
	if t.Type == "movie" && rePack.MatchString(r.Title) {
		reject("movie collection")
	}

	// Episode coverage.
	if t.Type == "tv" {
		switch {
		case len(in.Seasons) == 0 && !in.Complete:
			reject("no season or episode in name")
		case len(in.Seasons) > 0 && !contains(in.Seasons, t.Season):
			reject("wrong season")
		case t.Episode == 0 && (len(in.Seasons) > 1 || (in.Complete && len(in.Seasons) == 0)):
			reject("contains other seasons")
		case t.Episode == 0 && len(in.Episodes) > 0:
			reject("single episode, wanted season pack")
		case t.Episode > 0 && len(in.Episodes) > 0 && !contains(in.Episodes, t.Episode):
			reject("wrong episode")
		}
	} else if len(in.Episodes) > 0 {
		reject("looks like an episode")
	}

	if in.Cam {
		reject("cam/telesync")
	}
	if why := wrongLanguage(in, t.OriginalLanguage, p.Languages); why != "" {
		reject(why)
	}

	// Resolution preference.
	resolutions := wanted(t, p)
	idx := place(resolutions, in.Resolution)
	if idx < 0 {
		if in.Resolution == "" {
			reject("unknown resolution")
		} else {
			reject("resolution " + in.Resolution + " not allowed")
		}
	} else {
		s.Score += (len(resolutions) - idx) * 1000
	}

	// Size bounds, per hour of running time.
	if r.Size > 0 {
		minMB, maxMB := p.MovieMinHour, p.MovieMaxHour
		// A 2160p file far smaller than any real 4K encode is a fake or a
		// mislabelled re-encode.
		floor := 1250
		minutes := t.Runtime
		if t.Type == "tv" {
			minMB, maxMB, floor = p.EpisodeMinHour, p.EpisodeMaxHour, 650
			if minutes == 0 {
				minutes = EpisodeRuntime
				if t.Episode == 0 {
					maxMB = 0 // a season of unknown length: only a sanity minimum
				}
			}
			if t.Episode > 0 {
				minutes *= max(len(in.Episodes), 1)
			}
		} else if minutes == 0 {
			minutes = MovieRuntime
		}
		if in.Resolution == "2160p" {
			minMB = max(minMB, floor)
		}
		perHour := float64(r.Size) / (1 << 20) * 60 / float64(minutes)
		if minMB > 0 && perHour < float64(minMB) {
			reject(fmt.Sprintf("too small (%.1f GB per hour)", perHour/1000))
		}
		if maxMB > 0 && perHour > float64(maxMB) {
			reject(fmt.Sprintf("too big (%.1f GB per hour)", perHour/1000))
		}
		if t.Type != "tv" || t.Episode > 0 || t.Runtime > 0 {
			s.PerHour = int(perHour)
			s.Score -= smallPenalty(perHour, in, p)
		}
	}

	if r.Seeders < p.MinSeeders {
		reject("not enough seeders")
	}

	lower := " " + Normalize(r.Title) + " "
	for _, w := range p.BlockedWords {
		if w = Normalize(w); w != "" && strings.Contains(lower, " "+w+" ") {
			reject("blocked word: " + w)
		}
	}
	for _, w := range p.PreferredWords {
		if w = Normalize(w); w != "" && strings.Contains(lower, " "+w+" ") {
			s.Score += 150
		}
	}

	s.Score += sourceScore[in.Source]
	if p.PreferX265 && (in.Codec == "x265" || in.Codec == "av1") {
		s.Score += 60
	}
	if in.Proper {
		s.Score += 20
	}
	// Seeders matter, but with diminishing returns: log2 scaled, max ~150.
	s.Score += int(math.Min(150, 15*math.Log2(float64(r.Seeders)+1)))
	return s
}

// TitleKey is what a title is compared by, so releases can be looked up by it.
func TitleKey(title string) string { return stripArticles(Normalize(title)) }

func titleMatches(got string, want []string) bool {
	if got == "" {
		return false
	}
	g := stripArticles(got)
	for _, w := range want {
		w = Normalize(w)
		if w == "" {
			continue
		}
		if got == w || g == stripArticles(w) {
			return true
		}
	}
	return false
}

func altMatches(in Info, t Target) bool {
	if !titleMatches(in.Title, t.AltTitles) {
		return false
	}
	if t.Type == "tv" && strings.Contains(stripArticles(in.Title), " ") {
		return true
	}
	return t.Year > 0 && in.Year > 0 && abs(in.Year-t.Year) <= 1
}

func stripArticles(s string) string {
	for _, a := range []string{"the ", "a ", "an "} {
		s = strings.TrimPrefix(s, a)
	}
	return strings.ReplaceAll(s, " and ", " ")
}

func contains(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
