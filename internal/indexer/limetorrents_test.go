package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const limePage = `<table class="table2"><tr><th class="thleft">Torrent Name</th><th class="thnormal">Added</th></tr>
<tr bgcolor="#F4F4F4"><td class="tdleft"><div class="tt-name"><a href="http://itorrents.net/torrent/D8FEFA9028FD3E902A72A68701A3D343CE193B26.torrent?title=The-Matrix-1999-MULTi-VFF-1080p-10bit-BluRay-x265-DDP-5-1" rel="nofollow" class="csprite_dl14"></a><a href="/The-Matrix-1999-MULTi-VFF-1080p-10bit-BluRay-x265-DDP-5-1-torrent-20244762.html">The Matrix 1999 MULTi VFF 1080p 10bit BluRay x265 DDP 5 1</a></div><div class="tt-options"></div></td><td class="tdnormal">18 days ago - in Movies</a></td><td class="tdnormal">3.62 GB</td><td class="tdseed">17</td><td class="tdleech">3</td><td class="tdright"><div class="hb2"></div></td></tr>
<tr bgcolor="#FFFFFF"><td class="tdleft"><div class="tt-name"><a href="http://itorrents.net/torrent/4EAF895088D760CEF7FF65FD54CEB2300003E056.torrent?title=the-matrix-1999-1080p-br-rip-x-264-yify-202612" rel="nofollow" class="csprite_dl14"></a><a href="/the-matrix-1999-1080p-br-rip-x-264-yify-202612-torrent-20258840.html">the -matrix -1999 1080p -br-rip x-264 -yify 202612</a></div><div class="tt-options"></div></td><td class="tdnormal">16 days ago - in Movies</a></td><td class="tdnormal">1,862.4 MB</td><td class="tdseed">1,013</td><td class="tdleech">5</td><td class="tdright"><div class="hb1"></div></td></tr>
</table>`

func TestLimeTorrents(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if !strings.Contains(r.UserAgent(), "Mozilla") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(limePage))
	}))
	defer srv.Close()
	rs, err := (&LimeTorrents{BaseURL: srv.URL}).Search(context.Background(), Query{Type: "movie", Title: "The Matrix", Year: 1999})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/search/movies/The-Matrix-1999/seeds/1/" {
		t.Errorf("path = %s", path)
	}
	if len(rs) != 2 {
		t.Fatalf("got %d results", len(rs))
	}
	a, b := rs[0], rs[1]
	if a.InfoHash != "d8fefa9028fd3e902a72a68701a3d343ce193b26" || a.Seeders != 17 || a.Leechers != 3 || a.Title != "The Matrix 1999 MULTi VFF 1080p 10bit BluRay x265 DDP 5 1" {
		t.Errorf("first = %+v", a)
	}
	if a.Size < 3_800_000_000 || a.Size > 3_900_000_000 {
		t.Errorf("size = %d", a.Size)
	}
	if b.Title != "the matrix 1999 1080p br rip x 264 yify 202612" || b.Seeders != 1013 || b.Size < 1_900_000_000 {
		t.Errorf("second = %+v", b)
	}
	if !strings.HasPrefix(a.Magnet, "magnet:?xt=urn:btih:d8fefa") {
		t.Errorf("magnet = %s", a.Magnet)
	}
}

func TestChallengeDetected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><title>Just a moment...</title></head></html>`))
	}))
	defer srv.Close()
	if _, err := (&LimeTorrents{BaseURL: srv.URL}).Search(context.Background(), Query{Type: "tv", Title: "X"}); err == nil {
		t.Fatal("want challenge error")
	}
}
