package indexer

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/HJSielcken/seer/internal/release"
)

const challengePage = `<html><head><title>Just a moment...</title></head></html>`

// guarded lets a request through with the cookie and browser of the solver.
func guarded(page func(r *http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("cf_clearance"); err != nil || c.Value != "ok" || r.UserAgent() != "Solver" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(challengePage))
			return
		}
		w.Write([]byte(page(r)))
	}
}

// flareSolverr answers with what page gives, and counts its calls.
func flareSolverr(t *testing.T, calls *int, page func(url string) string) *Solver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cmd, URL, PostData string
			MaxTimeout         int
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.URL.Path != "/v1" || (in.Cmd == "request.post") != (in.PostData != "") || in.MaxTimeout <= 0 {
			t.Errorf("asked %s %+v", r.URL.Path, in)
		}
		*calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "solution": map[string]any{
			"status": 200, "response": page(in.URL), "userAgent": "Solver",
			"cookies": []map[string]any{{"name": "cf_clearance", "value": "ok", "path": "/"}}}})
	}))
	t.Cleanup(srv.Close)
	return &Solver{URL: srv.URL + "/v1/"}
}

func TestSolverPassesCheckOnce(t *testing.T) {
	srv := httptest.NewServer(guarded(func(r *http.Request) string { return "direct " + r.URL.Path }))
	defer srv.Close()
	calls := 0
	s := &Site{Solver: flareSolverr(t, &calls, func(u string) string { return "solved" })}
	for _, want := range []string{"solved", "direct /b", "direct /b"} {
		if page, err := s.Get(context.Background(), srv.URL+"/b"); err != nil || page != want {
			t.Fatalf("got %q %v, want %q", page, err, want)
		}
	}
	if calls != 1 {
		t.Errorf("solver was asked %d times", calls)
	}
}

func TestSolverTrouble(t *testing.T) {
	site := httptest.NewServer(guarded(nil))
	defer site.Close()
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"status":"error","message":"Error solving the challenge. Timeout after 53 seconds."}`))
	}))
	defer solver.Close()
	_, err := (&Site{Solver: &Solver{URL: solver.URL}}).Get(context.Background(), site.URL)
	if err == nil || !strings.Contains(err.Error(), "Error solving the challenge") {
		t.Errorf("err = %v", err)
	}
	if _, err = (&Site{}).Get(context.Background(), site.URL); err != errChallenge {
		t.Errorf("without a solver: %v", err)
	}
}

// What seer says depends on whether FlareSolverr was there at all.
func TestSolverTooSlowOrGone(t *testing.T) {
	var gaveIt, allowed time.Duration
	done := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			MaxTimeout int64 `json:"maxTimeout"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		gaveIt = time.Duration(in.MaxTimeout) * time.Millisecond
		<-done
	}))
	defer slow.Close()
	defer close(done)
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte("<html>"))
	}))
	defer garbage.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	// Its packets go nowhere: the time limit passes before there is a connection.
	silent := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}}
	for _, c := range []struct {
		name, want string
		solver     *Solver
		limit      time.Duration
	}{
		{"slow", "was still busy", &Solver{URL: slow.URL}, 1500 * time.Millisecond},
		{"silent", "can't be reached", &Solver{URL: "http://flaresolverr:8191", HTTP: silent}, 50 * time.Millisecond},
		{"gone", "can't be reached", &Solver{URL: gone.URL}, 5 * time.Second},
		{"garbage", "no usable answer", &Solver{URL: garbage.URL}, 5 * time.Second},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), c.limit)
		_, err := c.solver.open(ctx, "http://site/", "", nil)
		cancel()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.name == "slow" {
			allowed = c.limit
		}
	}
	if gaveIt <= 0 || gaveIt > allowed*3/4 {
		t.Errorf("FlareSolverr got %s of %s", gaveIt, allowed)
	}
}

const leetxPage = `<table class="table-list table table-responsive table-striped"><thead><tr><th class="coll-1 name">name</th></tr></thead><tbody>
<tr><td class="coll-1 name"><a href="/sub/42/0/" class="icon"><i class="flaticon-hd"></i></a><a href="/torrent/5000001/The-Matrix-1999-1080p-BluRay-x264-GRP/">The Matrix 1999 1080p BluRay x264-GRP</a><span class="comments"><i class="flaticon-message"></i>4</span></td><td class="coll-2 seeds">1,204</td><td class="coll-3 leeches">88</td><td class="coll-date">Sep. 14th '21</td><td class="coll-4 size mob-uploader">2.1 GB<span class="seeds">1204</span></td><td class="coll-5 uploader"><a href="/user/x/">x</a></td></tr>
<tr><td class="coll-1 name"><a href="/sub/76/0/" class="icon"><i></i></a><a href="/torrent/5000002/The-Matrix-1999-2160p-UHD-BluRay-x265-10bit-HDR-DDP5-1-GRP2/">The Matrix 1999 2160p UHD BluRay x265 10bit...</a></td><td class="coll-2 seeds">10</td><td class="coll-3 leeches">2</td><td class="coll-date">7am Sep. 14th</td><td class="coll-4 size mob-vip">850.5 MB<span class="seeds">10</span></td><td class="coll-5 vip"><a href="/user/y/">y</a></td></tr>
</tbody></table>`

const leetxDetail = `<ul><li><a href="magnet:?xt=urn:btih:D8FEFA9028FD3E902A72A68701A3D343CE193B26&amp;dn=The+Matrix&amp;tr=udp%3A%2F%2Ft" onclick="x()">Magnet Download</a></li></ul>`

func TestLeetx(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/torrent/") {
			w.Write([]byte(leetxDetail))
			return
		}
		w.Write([]byte(leetxPage))
	}))
	defer srv.Close()
	l := &Leetx{BaseURL: srv.URL + "/"}
	rs, err := l.Search(context.Background(), Query{Type: "movie", Title: "The Matrix", Year: 1999})
	if err != nil || len(rs) != 2 {
		t.Fatalf("%v %+v", err, rs)
	}
	if a := rs[0]; a.Title != "The Matrix 1999 1080p BluRay x264-GRP" || a.Seeders != 1204 || a.Leechers != 88 || a.Size != 2254857830 || a.InfoHash != "" {
		t.Errorf("first = %+v", a)
	}
	if b := rs[1]; b.Title != "The Matrix 1999 2160p UHD BluRay x265 10bit HDR DDP5 1-GRP2" {
		t.Errorf("second = %+v", b)
	}
	r, err := l.Resolve(context.Background(), rs[0])
	if err != nil || r.InfoHash != "d8fefa9028fd3e902a72a68701a3d343ce193b26" || !strings.HasSuffix(r.Magnet, "&dn=The+Matrix&tr=udp%3A%2F%2Ft") {
		t.Errorf("resolved %+v %v", r, err)
	}
	if _, err := l.Resolve(context.Background(), release.Release{PageURL: srv.URL + ".evil.example/torrent/1/x/"}); err == nil {
		t.Error("read a page of another site")
	}
	_, _ = l.Search(context.Background(), Query{Type: "tv", Title: "True Blood", Season: 1, Episode: 2})
	if paths[0] != "/sort-category-search/The Matrix 1999/Movies/seeders/desc/1/" || paths[2] != "/sort-search/True S01E02/seeders/desc/1/" {
		t.Errorf("asked %q", paths)
	}
}

const ruLogin = `<form action="login.php" method="post"><input type="text" name="login_username"><input type="password" name="login_password"></form>`

const ruPage = `<table id="tor-tbl"><tbody>
<tr id="trs-tr-123" class="tCenter hl-tr" data-topic_id="123" role="row"><td class="row1 t-ico">√</td>
<td class="row4 med tLeft t-title-col tt"><div class="wbr t-title"><a data-topic_id="123" class="med tLink tt-text ts-text hl-tags bold tags-initialized" href="viewtopic.php?t=123">Матрица / The Matrix (Вачовски) [1999, США, BDRip 1080p] Dub + Original (Eng) + Sub (Rus, Eng)</a></div></td>
<td class="row4 small nowrap tor-size" data-ts_text="8589934592"><a class="small tr-dl dl-stub" href="dl.php?t=123">8&nbsp;GB &#8595;</a></td>
<td class="row4 nowrap" data-ts_text="17"><b class="seedmed">17</b></td><td class="row4 leechmed bold" title="Личи">3</td></tr>
</tbody></table>`

func TestRuTracker(t *testing.T) {
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := ruLogin
		c, err := r.Cookie("bb_session")
		switch {
		case r.URL.Path == "/forum/login.php":
			logins++
			if r.FormValue("login_username") == "me" && r.FormValue("login_password") == "p&ss" && r.FormValue("login") == "\xc2\xf5\xee\xe4" {
				http.SetCookie(w, &http.Cookie{Name: "bb_session", Value: "in", Path: "/forum/"})
				page = "welcome"
			}
		case r.URL.Path == "/forum/viewtopic.php":
			page = leetxDetail
		case err == nil && c.Value == "in":
			if nm := r.FormValue("nm"); nm != "The Matrix 1999" && nm != "Breaking Bad \xd1\xe5\xe7\xee\xed: 1" {
				t.Errorf("nm = %q", nm)
			}
			page = ruPage
		}
		out, _ := charmap.Windows1251.NewEncoder().String(strings.ReplaceAll(page, "√", ""))
		w.Write([]byte(out))
	}))
	defer srv.Close()
	ru := &RuTracker{BaseURL: srv.URL, Username: "me", Password: "p&ss"}
	rs, err := ru.Search(context.Background(), Query{Type: "movie", Title: "The Matrix", Year: 1999})
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v %+v", err, rs)
	}
	if a := rs[0]; a.Title != "The Matrix 1999 BDRip 1080p MULTi RUSSIAN ENGLISH rt123" || a.Size != 8<<30 || a.Seeders != 17 || a.Leechers != 3 {
		t.Errorf("%+v", a)
	}
	if r, err := ru.Resolve(context.Background(), rs[0]); err != nil || r.InfoHash == "" {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := ru.Search(context.Background(), Query{Type: "tv", Title: "Breaking Bad", Season: 1, Episode: 3}); err != nil || logins != 1 {
		t.Errorf("%v, %d logins", err, logins)
	}

	// A wrong password isn't tried over and over.
	logins = 0
	bad := &RuTracker{BaseURL: srv.URL, Username: "me", Password: "no"}
	for range 3 {
		if _, err := bad.Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "login failed") {
			t.Errorf("err = %v", err)
		}
	}
	if logins != 1 {
		t.Errorf("%d logins", logins)
	}
}

// Cloudflare can stop seer even with the cookies, so signing in has to work
// with the solver alone.
func TestRuTrackerBehindCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(challengePage))
	}))
	defer srv.Close()
	calls, in := 0, false
	ru := &RuTracker{BaseURL: srv.URL, Username: "me", Password: "x",
		Site: Site{Solver: flareSolverr(t, &calls, func(u string) string {
			if strings.HasSuffix(u, "/forum/login.php") {
				in = true
				return "welcome"
			} else if in {
				return ruPage
			}
			return ruLogin
		})}}
	rs, err := ru.Latest(context.Background())
	if err != nil || len(rs) != 1 || calls != 3 {
		t.Errorf("%v, %d releases, %d calls", err, len(rs), calls)
	}
}

// A page without a list isn't the same as nothing found.
func TestRuTrackerWithoutList(t *testing.T) {
	defer func(d time.Duration) { ruRetry = d }(ruRetry)
	ruRetry = time.Millisecond
	const other = `<title>x</title><div class="msg-main">Попробуйте <b>позже</b></div>`
	for _, c := range []struct {
		name  string
		pages []string
		found int
		err   string
	}{
		{"list the second time", []string{other, ruPage}, 1, ""},
		{"never a list", []string{other, other}, 0, "without a list of results: Попробуйте позже"},
		{"empty list", []string{`<table id="tor-tbl"></table>`}, 0, ""},
		{"signed out in between", []string{other, ruLogin}, 0, "login failed"},
	} {
		asked := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(c.pages[min(asked, len(c.pages)-1)]))
			asked++
		}))
		rs, err := (&RuTracker{BaseURL: srv.URL, Username: "me", Password: "x"}).Latest(context.Background())
		srv.Close()
		if len(rs) != c.found || asked != len(c.pages) || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %d found, %v, asked %d times", c.name, len(rs), err, asked)
		}
	}
}

// Searches that start together sign in once.
func TestRuTrackerSignsInOnce(t *testing.T) {
	var logins, busy, most atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		most.Store(max(most.Load(), busy.Add(1)))
		defer busy.Add(-1)
		time.Sleep(5 * time.Millisecond)
		if r.URL.Path == "/forum/login.php" {
			logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "bb_session", Value: "in", Path: "/forum/"})
			w.Write([]byte("welcome"))
		} else if _, err := r.Cookie("bb_session"); err == nil {
			w.Write([]byte(ruPage))
		} else {
			w.Write([]byte(ruLogin))
		}
	}))
	defer srv.Close()
	ru := &RuTracker{BaseURL: srv.URL, Username: "me", Password: "x"}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if rs, err := ru.Latest(context.Background()); err != nil || len(rs) != 1 {
				t.Errorf("%d found, %v", len(rs), err)
			}
		})
	}
	wg.Wait()
	if logins.Load() != 1 || most.Load() != 1 {
		t.Errorf("%d logins, %d requests at once", logins.Load(), most.Load())
	}
}

func TestRuTitle(t *testing.T) {
	for _, c := range []struct{ in, wanted, out string }{
		{"Во все тяжкие / Breaking Bad / Сезон: 1 / Серии: 1-7 из 7 (Винс Гиллиган) [2008, США, драма, BDRip 1080p] MVO (LostFilm) + Original",
			"Breaking Bad", "Breaking Bad S01 2008 BDRip 1080p MULTi RUSSIAN"},
		{"Одни из нас / The Last of Us / Сезон: 2 / Серии: 1-3 из 7 (Крейг Мейзин) [2025, США, WEB-DL 1080p] Dub", "", "The Last of Us S02E01-E03 2025 WEB-DL 1080p RUSSIAN"},
		{"Сериал / Show / Сезоны: 1-3 / Серии: 1-30 из 30 [2010, BDRemux 1080p] Original", "", "Show S01-S03 2010 BluRay Remux 1080p"},
		{"Бумажный дом / La Casa de Papel / Money Heist / Сезон: 1 / Серия: 4 [2017, WEB-DLRip 720p] Original + Sub (Rus)", "Money Heist", "Money Heist S01E04 2017 WEBRip 720p"},
		{"Брат 2 (Алексей Балабанов) [2000, Россия, BDRip 1080p]", "", ""},
	} {
		if got := ruTitle(c.in, c.wanted); got != c.out {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.out)
		}
	}
	in := release.Parse("Breaking Bad S01 2008 BDRip 1080p MULTi RUSSIAN rt123")
	if in.Title != "breaking bad" || len(in.Seasons) != 1 || len(in.Episodes) != 0 || in.Source != "bluray" || !in.Multi {
		t.Errorf("parsed %+v", in)
	}
}
