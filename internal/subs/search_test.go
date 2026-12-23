package subs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
)

func TestOpenSubtitlesWords(t *testing.T) {
	var asked url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
		w.Write([]byte(`{"data":[
		 {"attributes":{"release":"Tenzing.2026.WEB-DL-FLUX","url":"https://www.opensubtitles.com/en/subtitles/1","files":[{"file_id":1}],"feature_details":{"imdb_id":6262770,"tmdb_id":5}}},
		 {"attributes":{"release":"Tenzing.2026.WEB-DL-NTbforced","url":"javascript:alert(1)","files":[{"file_id":2}],"feature_details":{"tmdb_id":1288069}}},
		 {"attributes":{"release":"Other.2020.WEB-DL-FLUX","foreign_parts_only":true,"files":[{"file_id":3}],"feature_details":{"imdb_id":1,"season_number":2,"episode_number":3,"parent_imdb_id":6262770}}}]}`))
	}))
	defer srv.Close()
	o := NewOpenSubtitles("key", "", "")
	o.BaseURL = srv.URL
	q := Query{Language: "en", IMDBID: "tt6262770", TMDBID: 1288069, Hash: "abc", Words: " Tenzing  FLUX "}
	uncertain := func() (out []bool) {
		t.Helper()
		found, err := Providers{o}.Search(context.Background(), q)
		if err != nil || len(found) != 3 {
			t.Fatalf("%v %+v", err, found)
		}
		for _, s := range found {
			out = append(out, s.Uncertain)
		}
		if found[0].PageURL == "" || found[1].PageURL != "" || found[0].Forced || !found[1].Forced || !found[2].Forced {
			t.Fatalf("%+v", found)
		}
		return out
	}
	if got := uncertain(); !slices.Equal(got, []bool{false, false, true}) {
		t.Errorf("movie: %v", got)
	}
	if asked.Get("query") != "tenzing flux" || asked.Has("imdb_id") || asked.Has("moviehash") || asked.Get("type") != "movie" {
		t.Errorf("asked %v", asked)
	}
	q.Season, q.Episode = 2, 3
	if got := uncertain(); !slices.Equal(got, []bool{true, true, false}) {
		t.Errorf("episode: %v", got)
	}
	if asked.Get("season_number") != "2" || asked.Get("episode_number") != "3" {
		t.Errorf("asked %v", asked)
	}
	q.Words = "tenzing s02e04"
	if uncertain(); asked.Has("season_number") {
		t.Errorf("asked %v", asked)
	}
	q.Words = ""
	if got := uncertain(); slices.Contains(got, true) || asked.Has("query") || asked.Get("moviehash") != "abc" {
		t.Errorf("by id: %v %v", got, asked)
	}
}

func TestWithWords(t *testing.T) {
	list := []Subtitle{{ID: "1", Release: "Tenzing.2026.WEB-DL.H.264-NTb\nTenzing.2026.2160p.WEB-DL-FLUX"}, {ID: "2", Release: "WEB.NTb"}}
	for words, want := range map[string]string{"": "12", "flux": "1", "TENZING web-dl": "1", "tenzing ntb": "12", "ntb flux": "", "s01e02 ntb": "", "...": "12"} {
		got := ""
		for _, s := range withWords(list, Query{Words: words, Titles: []string{"Tenzing"}}) {
			got += s.ID
		}
		if got != want {
			t.Errorf("%q: %q, want %q", words, got, want)
		}
	}
	if got := withWords(list, Query{Words: "tenzing s01e02 ntb", Titles: []string{"Tenzing"}, Season: 1, Episode: 2}); len(got) != 2 {
		t.Errorf("episode: %+v", got)
	}
}

// slowSite answers once its gate is open.
type slowSite struct {
	name string
	gate chan struct{}
}

func (p slowSite) Name() string        { return p.name }
func (p slowSite) Configured() bool    { return true }
func (p slowSite) Covers(q Query) bool { return q.Language == "en" }
func (p slowSite) Search(context.Context, Query) ([]Subtitle, error) {
	<-p.gate
	return []Subtitle{{ID: "1"}}, nil
}
func (p slowSite) Download(context.Context, Subtitle) ([]byte, error) { return nil, ErrUnknown }

func TestSearchEach(t *testing.T) {
	a, b := slowSite{"a", make(chan struct{})}, slowSite{"b", make(chan struct{})}
	close(b.gate)
	n := 0
	Providers{a, b}.SearchEach(context.Background(), Query{Language: "en"}, func(p Progress) {
		n++
		if p.Sites != 2 || len(p.Found) != n || len(p.Waiting) != 2-n || p.Waiting == nil {
			t.Errorf("step %d: %+v", n, p)
		}
		if n == 1 {
			if p.Found[0].Provider != "b" || p.Waiting[0] != "a" {
				t.Errorf("first: %+v", p)
			}
			close(a.gate)
		} else if p.Found[0].Provider != "a" {
			t.Errorf("order: %+v", p)
		}
	})
	if n != 2 {
		t.Errorf("%d steps", n)
	}
	n = 0
	Providers{a, b}.SearchEach(context.Background(), Query{}, func(Progress) { n++ })
	if n != 1 {
		t.Errorf("no sites: %d steps", n)
	}
}

// A forced one isn't picked instead of a complete one, however well it fits.
func TestForcedLast(t *testing.T) {
	v := Video{Names: []string{"Dune.2021.1080p.BluRay.x264-AAA"}}
	list := []Subtitle{{ID: "forced", Release: v.Names[0], Forced: true}, {ID: "full", Release: "Dune.2021.720p.BluRay.x264-BBB"}}
	if got := Rank(list, v); got[0].ID != "full" {
		t.Errorf("%+v", got)
	}
	if got := Pick(list, v); len(got) != 1 || got[0].ID != "full" {
		t.Errorf("%+v", got)
	}
}

func TestLines(t *testing.T) {
	lines, err := MKVLines("testdata/indexed.mkv")
	if err != nil || lines[1] != 2 {
		t.Errorf("%v %v", lines, err)
	}
	if lines, err := MKVLines("testdata/live.mkv"); err != nil || len(lines) != 0 {
		t.Errorf("without an index: %v %v", lines, err)
	}
}

func TestMP4Lines(t *testing.T) {
	tracks, err := MP4SubtitleTracks("testdata/text.mp4")
	if err != nil || len(tracks) == 0 {
		t.Fatal(err)
	}
	for _, tr := range tracks {
		cues, err := MP4Text(context.Background(), "testdata/text.mp4", tr)
		if tr.Text() && (err != nil || tr.Lines != len(cues)) {
			t.Errorf("track %d: %d lines, %d cues, %v", tr.Number(), tr.Lines, len(cues), err)
		}
	}
}
