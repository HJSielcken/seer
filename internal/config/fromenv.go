package config

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

type envSetting struct {
	name, path string
	at         func(*Settings) any // *string, *int, *bool or *[]string
}

// fromEnv are the settings that an environment variable decides while it is filled
// in, by their path in the JSON. A list has what the variable says and what was added
// in seer. SEER_SETUP_* isn't here: it is the account for a new Jellyfin and qBittorrent.
var fromEnv = []envSetting{
	{"SEER_TMDB_API_KEY", "tmdb.apiKey", func(s *Settings) any { return &s.TMDB.APIKey }},
	{"SEER_TMDB_LANGUAGE", "tmdb.language", func(s *Settings) any { return &s.TMDB.Language }},
	{"SEER_TMDB_REGION", "tmdb.region", func(s *Settings) any { return &s.TMDB.Region }},
	{"SEER_QBIT_URL", "qbittorrent.url", func(s *Settings) any { return &s.QBittorrent.URL }},
	{"SEER_QBIT_USERNAME", "qbittorrent.username", func(s *Settings) any { return &s.QBittorrent.Username }},
	{"SEER_QBIT_PASSWORD", "qbittorrent.password", func(s *Settings) any { return &s.QBittorrent.Password }},
	{"SEER_QBIT_MOVIE_CATEGORY", "qbittorrent.movieCategory", func(s *Settings) any { return &s.QBittorrent.MovieCategory }},
	{"SEER_QBIT_TV_CATEGORY", "qbittorrent.tvCategory", func(s *Settings) any { return &s.QBittorrent.TVCategory }},
	{"SEER_JELLYFIN_URL", "jellyfin.url", func(s *Settings) any { return &s.Jellyfin.URL }},
	{"SEER_JELLYFIN_API_KEY", "jellyfin.apiKey", func(s *Settings) any { return &s.Jellyfin.APIKey }},
	{"SEER_JELLYFIN_PUBLIC_URL", "jellyfin.publicUrl", func(s *Settings) any { return &s.Jellyfin.PublicURL }},
	{"SEER_YTS_URL", "indexers.yts.baseUrl", func(s *Settings) any { return &s.Indexers.YTS.BaseURL }},
	{"SEER_EZTV_URL", "indexers.eztv.baseUrl", func(s *Settings) any { return &s.Indexers.EZTV.BaseURL }},
	{"SEER_APIBAY_URL", "indexers.tpb.baseUrl", func(s *Settings) any { return &s.Indexers.TPB.BaseURL }},
	{"SEER_LIMETORRENTS_URL", "indexers.limetorrents.baseUrl", func(s *Settings) any { return &s.Indexers.Lime.BaseURL }},
	{"SEER_1337X_URL", "indexers.1337x.baseUrl", func(s *Settings) any { return &s.Indexers.Leetx.BaseURL }},
	{"SEER_RUTRACKER_URL", "indexers.rutracker.baseUrl", func(s *Settings) any { return &s.Indexers.RuTracker.BaseURL }},
	{"SEER_RUTRACKER_USERNAME", "indexers.rutracker.username", func(s *Settings) any { return &s.Indexers.RuTracker.Username }},
	{"SEER_RUTRACKER_PASSWORD", "indexers.rutracker.password", func(s *Settings) any { return &s.Indexers.RuTracker.Password }},
	{"SEER_FLARESOLVERR_URL", "indexers.flareSolverrUrl", func(s *Settings) any { return &s.Indexers.FlareSolverrURL }},
	{"SEER_MIN_SEEDERS", "profile.minSeeders", func(s *Settings) any { return &s.Profile.MinSeeders }},
	{"SEER_WAIT_FOR_DIGITAL", "profile.waitForDigital", func(s *Settings) any { return &s.Profile.WaitForDigital }},
	{"SEER_MOVIES_SAVE_PATH", "paths.moviesSavePath", func(s *Settings) any { return &s.Paths.MoviesSavePath }},
	{"SEER_TV_SAVE_PATH", "paths.tvSavePath", func(s *Settings) any { return &s.Paths.TVSavePath }},
	{"SEER_MOVIES_LIBRARY", "paths.moviesLibrary", func(s *Settings) any { return &s.Paths.MoviesLibrary }},
	{"SEER_TV_LIBRARY", "paths.tvLibrary", func(s *Settings) any { return &s.Paths.TVLibrary }},
	{"SEER_JELLYFIN_MAP_FROM", "paths.jellyfinMap.from", func(s *Settings) any { return &s.Paths.JellyfinMap.From }},
	{"SEER_JELLYFIN_MAP_TO", "paths.jellyfinMap.to", func(s *Settings) any { return &s.Paths.JellyfinMap.To }},
	{"SEER_PUBLIC_URL", "notify.seerUrl", func(s *Settings) any { return &s.Notify.SeerURL }},
	{"SEER_OPENSUBTITLES_API_KEY", "subtitles.openSubtitlesApiKey", func(s *Settings) any { return &s.Subtitles.OpenSubtitlesAPIKey }},
	{"SEER_OPENSUBTITLES_USERNAME", "subtitles.openSubtitlesUsername", func(s *Settings) any { return &s.Subtitles.OpenSubtitlesUsername }},
	{"SEER_OPENSUBTITLES_PASSWORD", "subtitles.openSubtitlesPassword", func(s *Settings) any { return &s.Subtitles.OpenSubtitlesPassword }},
	{"SEER_MOVIE_RESOLUTIONS", "profile.resolutions", func(s *Settings) any { return &s.Profile.Resolutions }},
	{"SEER_TV_RESOLUTIONS", "profile.tvResolutions", func(s *Settings) any { return &s.Profile.TVResolutions }},
	{"SEER_SUBTITLE_LANGUAGES", "subtitles.languages", func(s *Settings) any { return &s.Subtitles.Languages }},
	{"SEER_CHROMECASTS", "play.chromecasts", func(s *Settings) any { return &s.Play.Chromecasts }},
	{"SEER_CAST_APP", "play.castApp", func(s *Settings) any { return &s.Play.CastApp }},
}

// value is what the variable says. One that is empty, or no number or yes or no
// where it has to be, decides nothing.
func (f envSetting) value() (any, bool) {
	text := os.Getenv(f.name)
	if strings.TrimSpace(text) == "" {
		return nil, false
	}
	switch f.at(&Settings{}).(type) {
	case *int:
		n, err := strconv.Atoi(strings.TrimSpace(text))
		return n, err == nil && n >= 0
	case *bool:
		on, err := strconv.ParseBool(strings.TrimSpace(text))
		return on, err == nil
	case *[]string:
		list := splitList(text)
		return list, len(list) > 0
	}
	return text, true
}

// ApplyEnv puts the settings from the environment over s, and says which variables
// replaced something. Lists keep their order, and get what they miss at the end.
func (s *Settings) ApplyEnv() []string {
	var changed []string
	for _, f := range fromEnv {
		v, ok := f.value()
		if !ok {
			continue
		}
		was := true
		switch at := f.at(s).(type) {
		case *string:
			was, *at = *at == v, v.(string)
		case *int:
			was, *at = *at == v, v.(int)
		case *bool:
			was, *at = *at == v, v.(bool)
		case *[]string:
			*at = merge(*at, v.([]string))
		}
		if !was {
			changed = append(changed, f.name)
		}
	}
	return changed
}

// merge has everything of both lists once, in a list of its own.
func merge(lists ...[]string) []string {
	var out []string
	for _, v := range slices.Concat(lists...) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// EnvList is what a variable puts in a list.
type EnvList struct {
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

// FromEnv are the settings that can't be changed in seer, by their path, each with
// the variable it comes from. Of the lists only the items from there can't go.
func FromEnv() (fixed map[string]string, lists map[string]EnvList) {
	fixed, lists = map[string]string{}, map[string]EnvList{}
	for _, f := range fromEnv {
		switch v, ok := f.value(); {
		case !ok:
		case f.isList():
			lists[f.path] = EnvList{f.name, v.([]string)}
		default:
			fixed[f.path] = f.name
		}
	}
	return fixed, lists
}

func (f envSetting) isList() bool {
	_, list := f.at(&Settings{}).(*[]string)
	return list
}
