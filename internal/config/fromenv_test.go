package config

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestFromEnv(t *testing.T) {
	t.Setenv("SEER_TMDB_API_KEY", "key")
	t.Setenv("SEER_MIN_SEEDERS", "7")
	t.Setenv("SEER_WAIT_FOR_DIGITAL", "false")
	t.Setenv("SEER_JELLYFIN_URL", "")             // not filled in
	t.Setenv("SEER_TMDB_REGION", " ")             // neither
	t.Setenv("SEER_MOVIE_RESOLUTIONS", "720p")    // a list
	t.Setenv("SEER_SETUP_PASSWORD", "first time") // only for the first start
	want := map[string]string{"tmdb.apiKey": "SEER_TMDB_API_KEY", "profile.minSeeders": "SEER_MIN_SEEDERS", "profile.waitForDigital": "SEER_WAIT_FOR_DIGITAL"}
	if got, lists := FromEnv(); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(lists, map[string]EnvList{"profile.resolutions": {"SEER_MOVIE_RESOLUTIONS", []string{"720p"}}}) {
		t.Errorf("got %v and %v", got, lists)
	}

	s := Default()
	if s.TMDB.APIKey != "key" || s.TMDB.Region != "NL" || s.Profile.MinSeeders != 7 || s.Profile.WaitForDigital || s.QBittorrent.Password != "first time" || !slices.Equal(s.Profile.Resolutions, []string{"720p"}) {
		t.Errorf("first start: %+v", s)
	}
	s.TMDB.APIKey, s.QBittorrent.Password, s.Jellyfin.URL, s.Profile.Resolutions = "other", "new", "http://jellyfin", []string{"1080p", "576p", "1080p"}
	if got := s.ApplyEnv(); !slices.Equal(got, []string{"SEER_TMDB_API_KEY"}) {
		t.Errorf("changed %v", got)
	}
	if s.TMDB.APIKey != "key" || s.QBittorrent.Password != "new" || s.Jellyfin.URL != "http://jellyfin" || !slices.Equal(s.Profile.Resolutions, []string{"1080p", "576p", "720p"}) {
		t.Errorf("later: %+v", s)
	}

	t.Setenv("SEER_MIN_SEEDERS", "many")
	t.Setenv("SEER_WAIT_FOR_DIGITAL", "perhaps")
	if got, _ := FromEnv(); len(got) != 1 {
		t.Errorf("what makes no sense decides nothing: %v", got)
	}
}

// Every path is that of the field it stands for, as the apps find it by its path.
func TestFromEnvPaths(t *testing.T) {
	for _, f := range fromEnv {
		var s Settings
		var want any
		switch at := f.at(&s).(type) {
		case *string:
			*at, want = "x", "x"
		case *int:
			*at, want = 3, 3.0
		case *bool:
			*at, want = true, true
		case *[]string:
			*at, want = []string{"x"}, "x"
		default:
			t.Fatalf("%s is a %T", f.name, at)
		}
		b, _ := json.Marshal(s)
		var v any
		_ = json.Unmarshal(b, &v)
		for _, key := range strings.Split(f.path, ".") {
			m, _ := v.(map[string]any)
			v = m[key]
		}
		if list, ok := v.([]any); ok {
			v = list[0]
		}
		if v != want {
			t.Errorf("%s isn't at %s", f.name, f.path)
		}
	}
}
