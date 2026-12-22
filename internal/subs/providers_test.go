package subs

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubVault(t *testing.T) {
	title, calls := "Pilot", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/shows/external/tvdb/81189":
			w.Write([]byte(`{"shows":[{"id":"abc","name":"Breaking Bad","tvDbId":81189}]}`))
		case "/subtitles/get/abc/1/1/English":
			w.Write([]byte(`{"episode":{"season":1,"number":1,"title":"` + title + `"},"matchingSubtitles":[
			 {"subtitleId":"s1","version":"LOL","completed":true,"hearingImpaired":true,"downloadCount":12},
			 {"subtitleId":"s2","version":"WEB.NTb","completed":true},
			 {"subtitleId":"s3","version":"half done","completed":false},
			 {"subtitleId":"../s4","version":"bad id","completed":true}]}`))
		case "/subtitles/get/abc/1/2/English":
			w.WriteHeader(http.StatusLocked)
		case "/subtitles/download/s2":
			w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	v := NewSubVault(true)
	v.BaseURL = srv.URL
	ps := Providers{v}
	ctx := context.Background()
	q := Query{Language: "en", TVDBID: 81189, Season: 1, Episode: 1, EpisodeTitle: "pilot!"}

	found, err := ps.Search(ctx, q)
	if err != nil || len(found) != 2 || found[0].Provider != NameSubVault || !found[0].HearingImpair || found[0].Uncertain {
		t.Fatalf("search: %v %+v", err, found)
	}
	// A bare group name is enough to tell that it fits.
	if got := Pick(found, Video{Names: []string{"Breaking.Bad.S01E01.720p.HDTV.x264-LOL"}, Episode: true}); len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("hdtv: %+v", got)
	}
	if got := Pick(found, Video{Names: []string{"Breaking.Bad.S01E01.1080p.WEB-DL.H.264-NTb"}, Episode: true}); len(got) != 1 || got[0].ID != "s2" {
		t.Fatalf("web: %+v", got)
	}
	if b, err := ps.Download(ctx, found[1]); err != nil || !strings.Contains(string(b), "Hi") {
		t.Fatalf("download: %v %q", err, b)
	}
	if _, err := ps.Download(ctx, Subtitle{Provider: NameSubVault, ID: "../../x"}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("bad id: %v", err)
	}
	// Another title, or none, may mean another episode: never without asking.
	for _, title = range []string{"N/A", "Cat's in the Bag..."} {
		found, _ = ps.Search(ctx, q)
		if len(found) != 2 || !found[0].Uncertain ||
			len(Pick(found, Video{Names: []string{"Breaking.Bad.S01E01.1080p.WEB-DL.H.264-NTb"}, Episode: true})) != 0 {
			t.Fatalf("%s: %+v", title, found)
		}
	}
	// Movies are not asked for, and a busy site is left alone.
	calls = 0
	if found, err := ps.Search(ctx, Query{Language: "en", IMDBID: "tt0133093"}); err != nil || len(found) != 0 || calls != 0 {
		t.Fatalf("movie: %v %v %d", found, err, calls)
	}
	q.Episode = 2
	for range 2 {
		if _, err := ps.Search(ctx, q); !errors.Is(err, ErrBusy) {
			t.Fatalf("busy: %v", err)
		}
	}
	if calls != 2 {
		t.Fatalf("%d calls", calls)
	}
}

const yifyPage = `<table class="table other-subs"><thead><tr><th>rating</th></tr></thead><tbody>
<tr data-id="1" class="high-rating"><td class="rating-cell"><span class="label">3</span></td>
<td class="flag-cell"><span class="flag flag-gb"></span><span class="sub-lang">English</span></td>
<td><a href="/subtitles/the-matrix-1999-english-yify-1"><span class="text-muted">subtitle</span> The.Matrix.1999.1080p.BluRay.x264.[YTS.AG]</a></td>
<td class="other-cell"><span class="hi-subtitle" title="hearing impaired"></span></td><td class="uploader-cell">sub</td></tr>
<tr data-id="2"><td class="rating-cell"><span class="label">9</span></td>
<td class="flag-cell"><span class="sub-lang">English</span></td>
<td><a href="https://yifysubtitles.ch/subtitles/the-matrix-1999-english-yify-2"><span class="text-muted">subtitle</span> The.Matrix.1999.720p.WEBRip-AAA<br>The.Matrix.1999.1080p.WEBRip-AAA</a></td>
<td class="other-cell"></td><td class="uploader-cell">sub</td></tr>
<tr data-id="3"><td>50</td><td><span class="sub-lang">Dutch</span></td><td><a href="/subtitles/the-matrix-1999-dutch-yify-3">x</a></td><td></td><td></td></tr>
</tbody></table>`

func TestYIFY(t *testing.T) {
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	for name, text := range map[string]string{"readme.txt": "no", "The.Matrix.srt": "1\n00:00:01,000 --> 00:00:02,000\nHi\n"} {
		w, _ := zw.Create(name)
		w.Write([]byte(text))
	}
	zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie-imdb/tt0133093":
			w.Write([]byte(yifyPage))
		case "/subtitle/the-matrix-1999-english-yify-2.zip":
			w.Write(zipped.Bytes())
		case "/subtitle/not-a-zip.zip":
			w.Write([]byte("<html>"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	y := NewYIFY(true)
	y.BaseURL = srv.URL
	ps := Providers{y}
	ctx := context.Background()
	found, err := ps.Search(ctx, Query{Language: "en", IMDBID: "tt0133093"})
	if err != nil || len(found) != 2 {
		t.Fatalf("search: %v %+v", err, found)
	}
	best, hi := found[0], found[1]
	if best.ID != "the-matrix-1999-english-yify-2" || best.HearingImpair || !hi.HearingImpair ||
		best.Release != "The.Matrix.1999.720p.WEBRip-AAA\nThe.Matrix.1999.1080p.WEBRip-AAA" ||
		hi.Release != "The.Matrix.1999.1080p.BluRay.x264.[YTS.AG]" {
		t.Fatalf("parsed %+v", found)
	}
	if got := Pick(found, Video{Names: []string{"The.Matrix.1999.1080p.BluRay.x264-[YTS.MX]"}}); len(got) != 1 || got[0].ID != hi.ID {
		t.Fatalf("picked %+v", got)
	}
	if b, err := ps.Download(ctx, best); err != nil || !strings.Contains(string(b), "Hi") {
		t.Fatalf("download: %v %q", err, b)
	}
	if _, err := ps.Download(ctx, Subtitle{Provider: NameYIFY, ID: "not-a-zip"}); !errors.Is(err, ErrNotSubtitle) {
		t.Fatalf("not a zip: %v", err)
	}
	if found, err := ps.Search(ctx, Query{Language: "en", IMDBID: "tt9999999"}); err != nil || len(found) != 0 {
		t.Fatalf("unknown movie: %v %v", found, err)
	}
	if found, _ := ps.Search(ctx, Query{Language: "en", IMDBID: "tt0133093", Season: 1, Episode: 1}); len(found) != 0 {
		t.Fatal("asked for an episode")
	}
}
