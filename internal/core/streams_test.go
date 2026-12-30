package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
)

func TestPickFile(t *testing.T) {
	files := []stream.File{{Path: "Pack/Season 1/Show.S01E01.mkv", Size: 9 << 30}, {Path: "Pack/Season 1/Show.S01E02.mkv", Size: 1 << 30}, {Path: "Pack/Season 1/Sample/Show.S01E02.sample.mkv", Size: 20 << 20},
		{Path: "Pack/Season 2/02 - E02 - Name.mkv", Size: 1 << 30}, {Path: "Pack/Season 1/Show.S01E02.srt", Size: 1000}, {Path: "Pack/Season 1/Show.S01E03E04.mkv", Size: 2 << 30}}
	show := func(s, e int) stream.Title { return stream.Title{Type: "tv", Season: s, Episode: e} }
	pack := release.Release{Title: "Show S01-S02 1080p"}
	for _, c := range []struct{ season, episode, want int }{{1, 1, 0}, {1, 2, 1}, {1, 4, 5}} {
		if i, err := pickFile(files, pack, show(c.season, c.episode)); err != nil || i != c.want {
			t.Errorf("S%dE%d: %d %v", c.season, c.episode, i, err)
		}
	}
	if _, err := pickFile(files, pack, show(1, 9)); !errors.Is(err, stream.ErrNoPart) {
		t.Error(err)
	}
	one := []stream.File{{Path: "abc123.mkv", Size: 1 << 30}, {Path: "info.nfo", Size: 10}}
	if i, err := pickFile(one, release.Release{Title: "Show S03E07 720p"}, show(3, 7)); err != nil || i != 0 {
		t.Error("the name of the torrent says it", i, err)
	}
	if _, err := pickFile(one, pack, show(1, 1)); err == nil {
		t.Error("nothing says which episode that is")
	}
	if i, err := pickFile([]stream.File{{Path: "extra.mkv", Size: 5}, {Path: "Movie.mp4", Size: 900 << 20}}, release.Release{}, stream.Title{Type: "movie"}); err != nil || i != 1 {
		t.Error(i, err)
	}
	if _, err := pickFile([]stream.File{{Path: "Movie.exe", Size: 900 << 20}}, release.Release{}, stream.Title{Type: "movie"}); !errors.Is(err, stream.ErrNoVideo) {
		t.Error(err)
	}
}

type streamSite struct{}

func (streamSite) Name() string         { return "Site" }
func (streamSite) Supports(string) bool { return true }
func (streamSite) Search(_ context.Context, q indexer.Query) ([]release.Release, error) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if q.Episode == 0 {
		return []release.Release{
			{Title: "A Show S01 1080p WEB-DL x265", Indexer: "Site", InfoHash: hash + "1", Magnet: "magnet:?xt=urn:btih:" + hash + "1", Size: 20 << 30, Seeders: 80},
			{Title: "A Show S02 1080p WEB-DL x265", Indexer: "Site", InfoHash: hash + "2", Size: 20 << 30, Seeders: 80},
		}, nil
	}
	return []release.Release{
		{Title: "A Show S01E02 720p HDTV x264", Indexer: "Site", InfoHash: hash + "3", Magnet: "magnet:?xt=urn:btih:" + hash + "3", Size: 1 << 30, Seeders: 20},
		{Title: "A Show S01E02 2160p WEB-DL x265", Indexer: "Site", InfoHash: hash + "4", Size: 9 << 30, Seeders: 2},
		{Title: "A Show S01E02 1080p WEB-DL x264", Indexer: "Site", InfoHash: hash + "5", Size: 2 << 30, Seeders: 0},
	}, nil
}

func TestSearchStreams(t *testing.T) {
	ctx := t.Context()
	s, _ := newService(t, nil)
	st := s.Store
	s.NewIndexers = func(config.Settings) []indexer.Indexer { return []indexer.Indexer{streamSite{}} }
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	m := store.Media{Type: "tv", TMDBID: 5, Title: "A Show", Year: 2020, OriginalLanguage: "en"}
	if err := st.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for e := 1; e <= 10; e++ {
		if err := st.UpsertEpisode(ctx, &store.Episode{MediaID: m.ID, Season: 1, Episode: e, Title: "Part", Runtime: 50}); err != nil {
			t.Fatal(err)
		}
	}
	var got StreamState
	if err := s.SearchStreams(ctx, m, 1, 2, func(x StreamState) { got = x }); err != nil {
		t.Fatal(err)
	}
	if len(got.Releases) != 3 || len(got.Waiting) != 0 || got.Sites != 1 {
		t.Fatalf("%+v", got)
	}
	pack, small, big := got.Releases[0], got.Releases[1], got.Releases[2]
	if !pack.Pack || pack.FileSize != 2<<30 || pack.Size != 20<<30 || pack.Few {
		t.Errorf("a season counts by the size of the episode: %+v", pack)
	}
	if small.Info.Resolution != "720p" || !big.Few {
		t.Errorf("few seeders come last: %+v %+v", small, big)
	}
	src, err := s.StreamSource(ctx, pack.ID)
	if err != nil || src.Magnet == "" || src.Title.Line != "S01E02 Part" || src.Title.MediaID != m.ID {
		t.Errorf("%+v %v", src, err)
	}
	if src, err := s.StreamSource(ctx, big.ID); err != nil || src.Magnet == "" {
		t.Error("the hash is enough", err)
	}
	if _, err := s.StreamSource(ctx, "made up"); err == nil {
		t.Error("seer opens only what it found")
	}
	if err := s.SearchStreams(ctx, m, 1, 0, func(StreamState) {}); err == nil {
		t.Error("a season can't be streamed")
	}
}

func TestTorrentFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/magnet":
			http.Redirect(w, r, "magnet:?xt=urn:btih:abc", http.StatusFound)
		case "/file":
			_, _ = w.Write([]byte("d4:infod4:name1:aee"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if _, m, err := torrentFile(t.Context(), srv.URL+"/magnet"); err != nil || m != "magnet:?xt=urn:btih:abc" {
		t.Error(m, err)
	}
	if b, _, err := torrentFile(t.Context(), srv.URL+"/file"); err != nil || len(b) == 0 {
		t.Error(err)
	}
	if _, _, err := torrentFile(t.Context(), srv.URL+"/no?apikey=x"); err == nil {
		t.Error("there is no file")
	}
}

func TestNextStream(t *testing.T) {
	ctx := t.Context()
	s, _ := newService(t, nil)
	m := store.Media{Type: "tv", TMDBID: 5, Title: "A Show"}
	if err := s.Store.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.Episode{{Season: 1, Episode: 1, AirDate: "2020-01-01"}, {Season: 1, Episode: 2, Title: "Second", AirDate: "2020-01-08"}, {Season: 2, Episode: 1, AirDate: "2021-01-01"}} {
		e.MediaID = m.ID
		if err := s.Store.UpsertEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	pack, one := []byte(`{"title":"A Show S01 1080p WEB","infoHash":"aa","indexer":"Site"}`), []byte(`{"title":"A Show S01E01 1080p WEB","infoHash":"bb","indexer":"Site"}`)
	at := func(season, episode int) stream.Title {
		return stream.Title{Type: "tv", TMDBID: 5, Season: season, Episode: episode}
	}
	next, airs, id, err := s.NextStream(ctx, at(1, 1), pack)
	if err != nil || next.Line != "S01E02 Second" || next.MediaID != m.ID || airs != "2020-01-08" || id == "" {
		t.Fatal(next, airs, id, err)
	}
	if err := s.StreamAgain(ctx, id, next, pack); err != nil {
		t.Fatal(err)
	}
	if src, err := s.StreamSource(ctx, id); err != nil || src.Magnet == "" || src.Title.Episode != 2 || src.ID != id || len(src.Kept) == 0 {
		t.Errorf("%+v %v", src, err)
	}
	if next, _, id, err := s.NextStream(ctx, at(1, 1), one); err != nil || next.Episode != 2 || id != "" {
		t.Error("that torrent has only the first", next, id, err)
	}
	if next, _, id, err := s.NextStream(ctx, at(1, 2), pack); err != nil || next.Season != 2 || next.Episode != 1 || id != "" {
		t.Error("the next season isn't in the pack", next, id, err)
	}
	if next, _, _, err := s.NextStream(ctx, at(2, 1), pack); err != nil || next.TMDBID != 0 {
		t.Error("that was the last", next, err)
	}
	if next, _, _, err := s.NextStream(ctx, stream.Title{Type: "movie", TMDBID: 5}, one); err != nil || next.TMDBID != 0 {
		t.Error(next, err)
	}
}
