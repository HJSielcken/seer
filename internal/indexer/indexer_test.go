package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for prefix, body := range routes {
			if strings.HasPrefix(r.URL.Path, prefix) {
				w.Write([]byte(body))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestYTS(t *testing.T) {
	srv := serve(t, map[string]string{"/api/v2/list_movies.json": `{"status":"ok","data":{"movie_count":1,"movies":[
		{"imdb_code":"tt0133093","title":"The Matrix","year":1999,"torrents":[
		 {"hash":"ABCDEF0123456789ABCDEF0123456789ABCDEF01","quality":"1080p","type":"bluray","video_codec":"x264","seeds":120,"peers":5,"size_bytes":2147483648},
		 {"hash":"BBCDEF0123456789ABCDEF0123456789ABCDEF01","quality":"3D","type":"bluray","seeds":1,"peers":0,"size_bytes":1}]}]}}`})
	rs, err := (&YTS{BaseURL: srv.URL}).Search(context.Background(), Query{Type: "movie", IMDBID: "tt0133093"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Resolution != "1080p" || rs[0].Seeders != 120 || !strings.HasPrefix(rs[0].Magnet, "magnet:?xt=urn:btih:abcdef") {
		t.Fatalf("unexpected: %+v", rs)
	}
}

func TestEZTV(t *testing.T) {
	srv := serve(t, map[string]string{"/api/get-torrents": `{"torrents_count":2,"limit":100,"page":1,"torrents":[
		{"hash":"aa","title":"Breaking Bad S05E14 720p HDTV x264 EZTV","imdb_id":"0903747","season":"5","episode":"14","seeds":40,"peers":2,"size_bytes":"1000000000","magnet_url":"magnet:?xt=urn:btih:aa"},
		{"hash":"bb","title":"Breaking Bad S04E01 720p HDTV x264 EZTV","imdb_id":"0903747","season":"4","episode":"1","seeds":40,"peers":2,"size_bytes":"1000000000"}]}`})
	rs, err := (&EZTV{BaseURL: srv.URL}).Search(context.Background(), Query{Type: "tv", IMDBID: "tt0903747", Season: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Episode != 14 || rs[0].Size != 1e9 || rs[0].Title != "Breaking Bad S05E14 720p HDTV x264" {
		t.Fatalf("unexpected: %+v", rs)
	}
}

func TestApibay(t *testing.T) {
	srv := serve(t, map[string]string{"/q.php": `[
		{"id":"1","name":"The.Matrix.1999.1080p.BluRay.x264","info_hash":"CCCC","leechers":"3","seeders":"99","size":"8000000000","category":"207","imdb":"tt0133093"},
		{"id":"2","name":"Matrix tv thing","info_hash":"DDDD","leechers":"3","seeders":"99","size":"1","category":"208","imdb":""}]`})
	rs, err := (&Apibay{BaseURL: srv.URL}).Search(context.Background(), Query{Type: "movie", Title: "The Matrix", Year: 1999})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Seeders != 99 || rs[0].InfoHash != "cccc" {
		t.Fatalf("unexpected: %+v", rs)
	}
	empty := serve(t, map[string]string{"/q.php": `[{"id":"0","name":"No results returned","info_hash":"0000000000000000000000000000000000000000","leechers":"0","seeders":"0","size":"0"}]`})
	rs, _ = (&Apibay{BaseURL: empty.URL}).Search(context.Background(), Query{Type: "movie", Title: "x"})
	if len(rs) != 0 {
		t.Fatalf("expected no results, got %+v", rs)
	}
}

func TestTorznab(t *testing.T) {
	srv := serve(t, map[string]string{"/api": `<?xml version="1.0"?>
<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
<item><title>Dune.Part.Two.2024.1080p.WEB-DL</title><link>http://x/dl/1</link><size>5000000000</size>
<enclosure url="magnet:?xt=urn:btih:EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE&amp;dn=dune" length="5000000000" type="application/x-bittorrent"/>
<torznab:attr name="seeders" value="50"/><torznab:attr name="peers" value="60"/></item>
</channel></rss>`})
	rs, err := (&Torznab{IndexerName: "Jackett", URL: srv.URL, APIKey: "k"}).Search(context.Background(), Query{Type: "movie", IMDBID: "tt15239678"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].InfoHash != strings.Repeat("e", 40) || rs[0].Seeders != 50 || rs[0].Leechers != 10 {
		t.Fatalf("unexpected: %+v", rs)
	}
}

func TestLatest(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String())
		switch r.URL.Path {
		case "/api/v2/list_movies.json":
			w.Write([]byte(`{"status":"ok","data":{"movies":[{"imdb_code":"tt1","title":"New","year":2026,"torrents":[{"hash":"AA","quality":"1080p","type":"web"}]}]}}`))
		case "/api/get-torrents":
			w.Write([]byte(`{"torrents_count":9000,"limit":100,"page":1,"torrents":[
				{"hash":"bb","title":"Show S01E02 1080p WEB h264 EZTV","imdb_id":"903747","season":"1","episode":"2","seeds":4,"size_bytes":"5"},
				{"hash":"cc","title":"Other S01E02 1080p WEB h264 EZTV","imdb_id":"0","season":"1","episode":"2","seeds":4,"size_bytes":"5"}]}`))
		case "/q.php":
			switch r.URL.Query().Get("q") {
			case "category:200":
				w.Write([]byte(`[{"id":"1","name":"New.2026.1080p","info_hash":"DD","leechers":"3","seeders":"9","size":"800","category":"207","imdb":""}]`))
			case "category:200:1":
				w.Write([]byte(`[{"id":"2","name":"Show.S01E02.1080p","info_hash":"EE","leechers":"3","seeders":"0","size":"800","category":"208","imdb":""}]`))
			}
		case "/api":
			w.Write([]byte(`<rss><channel><item><title>New.2026.1080p</title><link>magnet:?xt=urn:btih:` + strings.Repeat("f", 40) + `</link></item></channel></rss>`))
		}
	}))
	defer srv.Close()
	for _, c := range []struct {
		feed     Feed
		want     int
		requests int
	}{{&YTS{BaseURL: srv.URL}, 1, 1}, {&EZTV{BaseURL: srv.URL}, 2, 1}, {&Apibay{BaseURL: srv.URL}, 2, 2}, {&Torznab{URL: srv.URL}, 1, 1}} {
		asked = nil
		rs, err := c.feed.Latest(context.Background())
		if err != nil || len(rs) != c.want || len(asked) != c.requests {
			t.Errorf("%T: %+v %v, asked %v", c.feed, rs, err, asked)
		}
		if _, ok := c.feed.(*EZTV); ok && (rs[0].IMDBID != "tt0903747" || rs[1].IMDBID != "") {
			t.Errorf("ids %q %q", rs[0].IMDBID, rs[1].IMDBID)
		}
		if _, ok := c.feed.(*Apibay); ok && rs[0].Seeders != 9 {
			t.Errorf("%+v", rs[0])
		}
	}
}

func TestApibayLatest(t *testing.T) {
	const (
		a    = `{"id":"1","name":"A.2026.1080p","info_hash":"AA","leechers":"0","seeders":"0","size":"1","category":"207","imdb":""}`
		b    = `{"id":"2","name":"B.S01E01.1080p","info_hash":"BB","leechers":"0","seeders":"0","size":"1","category":"208","imdb":""}`
		c    = `{"id":"3","name":"C.2026.2160p","info_hash":"CC","leechers":"0","seeders":"0","size":"1","category":"211","imdb":""}`
		none = `[{"id":"0","name":"No results returned","info_hash":"0000000000000000000000000000000000000000","leechers":"0","seeders":"0","size":"0","category":"0","imdb":""}]`
	)
	for _, tc := range []struct {
		name          string
		first, second string // empty for an error
		want          string
		fails         bool
	}{
		{"both pages", "[" + a + "]", "[" + b + "," + c + "]", "aa bb cc", false},
		{"first page fails", "", "[" + b + "]", "", true},
		{"second page fails", "[" + a + "," + b + "]", "", "aa bb", false},
		{"on both pages", "[" + a + "," + b + "]", "[" + b + "," + c + "]", "aa bb cc", false},
		{"nothing on the second page", "[" + a + "]", none, "aa", false},
		{"nothing at all", none, none, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := map[string]string{"category:200": tc.first, "category:200:1": tc.second}[r.URL.Query().Get("q")]
				if body == "" {
					http.NotFound(w, r)
					return
				}
				w.Write([]byte(body))
			}))
			defer srv.Close()
			rs, err := (&Apibay{BaseURL: srv.URL}).Latest(context.Background())
			var got []string
			for _, r := range rs {
				got = append(got, r.InfoHash)
			}
			if (err != nil) != tc.fails || strings.Join(got, " ") != tc.want {
				t.Errorf("got %q %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestSearchText(t *testing.T) {
	for _, c := range []struct {
		q    Query
		want string
	}{
		{Query{Type: "tv", Title: "Law & Order: Special Victims Unit", Season: 16}, "Law Order Special Victims Unit S16"},
		{Query{Text: "Law & order: special victims unit season 16"}, "Law order special victims unit season 16"},
		{Query{Type: "tv", Title: "Grey’s Anatomy", Season: 1, Episode: 2}, "Greys Anatomy S01E02"},
		{Query{Type: "movie", Title: "Amélie – Le Fabuleux", Year: 2001}, "Amelie Le Fabuleux 2001"},
		{Query{Type: "movie", Title: "Spider-Man: No Way Home", Year: 2021}, "Spider-Man No Way Home 2021"},
		{Query{Text: "Свой Сезон: 1"}, "Свой Сезон 1"},
		{Query{Type: "tv", Title: "And"}, "And"},
	} {
		if got := SearchText(c.q); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestInfoURL(t *testing.T) {
	ctx, q := context.Background(), Query{Type: "tv", Title: "X", IMDBID: "tt0903747"}
	first := func(ix Indexer, q Query) string {
		t.Helper()
		rs, err := ix.Search(ctx, q)
		if err != nil || len(rs) == 0 {
			t.Fatalf("%s: %v %+v", ix.Name(), err, rs)
		}
		return rs[0].InfoURL
	}
	eztv := func(more string) string {
		srv := serve(t, map[string]string{"/api/get-torrents": `{"torrents":[{` + more + `"hash":"aa","title":"X Y S01E02 720p EZTV"}]}`})
		return strings.TrimPrefix(first(&EZTV{BaseURL: srv.URL}, q), srv.URL)
	}
	lime := serve(t, map[string]string{"/search": limePage})
	leetx := serve(t, map[string]string{"/sort": leetxPage})
	tpb := serve(t, map[string]string{"/q.php": `[{"id":"77","name":"X","info_hash":"CC","category":"208"}]`})
	yts := func(u string) string {
		srv := serve(t, map[string]string{"/api": `{"status":"ok","data":{"movies":[{"url":"` + u + `","torrents":[{"hash":"AA"}]}]}}`})
		return first(&YTS{BaseURL: srv.URL}, Query{Type: "movie", Title: "X"})
	}
	torznab := func(item string) string {
		srv := serve(t, map[string]string{"/api": `<rss><channel><item><title>X</title><link>http://x/1</link>` + item + `</item></channel></rss>`})
		return first(&Torznab{URL: srv.URL, APIKey: "s3cret"}, q)
	}
	own := serve(t, nil)
	for _, c := range [][2]string{
		{eztv(`"id":5,`), "/ep/5/x-y-s01e02-720p-eztv/"},
		{eztv(`"id":5,"episode_url":"https://old.example/ep/5/x/",`), "/ep/5/x/"},
		{eztv(``), ""},
		{strings.TrimPrefix(first(&LimeTorrents{BaseURL: lime.URL + "/"}, q), lime.URL), "/The-Matrix-1999-MULTi-VFF-1080p-10bit-BluRay-x265-DDP-5-1-torrent-20244762.html"},
		{strings.TrimPrefix(first(&Leetx{BaseURL: leetx.URL}, q), leetx.URL), "/torrent/5000001/The-Matrix-1999-1080p-BluRay-x264-GRP/"},
		{first(&Apibay{BaseURL: tpb.URL}, q), "https://thepiratebay.org/description.php?id=77"},
		{yts("https://yts.example/movies/x"), "https://yts.example/movies/x"},
		{yts("javascript:alert(1)"), ""},
		{torznab(`<guid>https://site.example/t/1</guid>`), "https://site.example/t/1"},
		{torznab(`<guid>1</guid><comments>https://site.example/t/2?a=1&amp;b=2</comments>`), "https://site.example/t/2?a=1&b=2"},
		{torznab(`<guid>https://site.example/dl?x=s3cret</guid>`), ""},
		{torznab(`<guid>https://site.example/dl?passkey=1</guid>`), ""},
		{(&Torznab{URL: own.URL + "/api"}).infoURL(own.URL + "/dl/1"), ""},
	} {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}
}
