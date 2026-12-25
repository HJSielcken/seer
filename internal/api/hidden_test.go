package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestHiddenTitles(t *testing.T) {
	srv := newTestServer(t)
	svc := svcOf(t, srv)
	admin, kid, _ := signIn(t, srv.URL, svc.Store) // Dune, tmdb 1
	ctx := context.Background()
	show := store.Media{Type: "tv", TMDBID: 1, Title: "Alone", Monitored: true}
	if err := svc.Store.UpsertMedia(ctx, &show); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertEpisode(ctx, &store.Episode{MediaID: show.ID, Season: 1, Episode: 1, AirDate: "2026-05-01"}); err != nil {
		t.Fatal(err)
	}
	cfg := svc.Settings()
	cfg.TMDB.APIKey = "k"
	if err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	const three = `"results":[{"id":1,"media_type":"movie","title":"Dune"},{"id":1,"media_type":"tv","name":"Alone"},{"id":5,"media_type":"movie","title":"Heat"}]`
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/5":
			io.WriteString(w, `{"id":5,"title":"Heat","release_date":"1995-12-15","poster_path":"/h.jpg","belongs_to_collection":{"id":9,"name":"Set"},"similar":{`+three+`}}`)
		case "/collection/9":
			io.WriteString(w, `{"id":9,"name":"Set","parts":[{"id":1,"title":"Dune"},{"id":5,"title":"Heat"},{"id":6,"title":"Ronin"}]}`)
		case "/search/multi", "/trending/all/week":
			io.WriteString(w, `{`+three+`,"total_pages":1}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)
	svc.TMDB().BaseURL = fake.URL

	type title struct {
		Type, Title string
		TMDBID      int64
		Year        int
	}
	names := func(l []title) string {
		out := []string{}
		for _, x := range l {
			out = append(out, x.Type+" "+x.Title)
		}
		return strings.Join(out, ", ")
	}
	// seen is what somebody finds on each page.
	seen := func(c *http.Client, query string) map[string]string {
		t.Helper()
		var library []title
		var search struct{ Results []title }
		var week struct{ Entries []title }
		var movie struct {
			Movie struct{ Rich struct{ Similar []title } }
		}
		var set struct{ Parts []title }
		get(t, c, srv.URL+"/api/library?"+query, &library)
		get(t, c, srv.URL+"/api/discover/search?q=x&"+query, &search)
		get(t, c, srv.URL+"/api/calendar?from=2026-05-01&to=2026-05-02&"+query, &week)
		get(t, c, srv.URL+"/api/tmdb/movie/5?"+query, &movie)
		get(t, c, srv.URL+"/api/collections/of/5?"+query, &set)
		return map[string]string{"library": names(library), "search": names(search.Results), "calendar": names(week.Entries),
			"similar": names(movie.Movie.Rich.Similar), "collection": names(set.Parts)}
	}
	check := func(who string, got, want map[string]string) {
		t.Helper()
		for page, w := range want {
			if got[page] != w {
				t.Errorf("%s, %s: %q, want %q", who, page, got[page], w)
			}
		}
	}

	before := seen(kid, "")
	if !strings.Contains(before["library"], "tv Alone") || !strings.Contains(before["library"], "movie Dune") || before["calendar"] == "" {
		t.Fatalf("before: %v", before)
	}
	// Hiding takes no permission. It works for what isn't in the library too,
	// and twice is once.
	for _, path := range []string{"movie/1", "tv/1", "movie/5", "movie/5"} {
		if code := do(t, kid, "PUT", srv.URL+"/api/hidden/"+path, `{}`); code != http.StatusNoContent {
			t.Fatalf("hide %s = %d", path, code)
		}
	}
	check("kid", seen(kid, ""), map[string]string{"library": "", "search": "", "calendar": "", "similar": "", "collection": "movie Heat, movie Ronin"})
	check("admin", seen(admin, ""), before)
	check("kid moving files", seen(kid, "hidden=1"), before)

	var list []title
	if get(t, kid, srv.URL+"/api/hidden", &list); names(list) != "movie Heat, tv Alone, movie Dune" || list[0].Year != 1995 {
		t.Errorf("hidden: %+v", list)
	}
	if get(t, admin, srv.URL+"/api/hidden", &list); len(list) != 0 {
		t.Errorf("hidden by admin: %+v", list)
	}

	// The movie with the same id stays hidden.
	if code := do(t, kid, "DELETE", srv.URL+"/api/hidden/tv/1", ""); code != http.StatusNoContent {
		t.Fatalf("show again = %d", code)
	}
	check("kid", seen(kid, ""), map[string]string{"library": "tv Alone", "search": "tv Alone"})

	for path, want := range map[string]int{"person/1": 400, "movie/x": 400, "movie/0": 400} {
		if code := do(t, kid, "PUT", srv.URL+"/api/hidden/"+path, `{}`); code != want {
			t.Errorf("hide %s = %d, want %d", path, code, want)
		}
	}
	if code := do(t, client(), "GET", srv.URL+"/api/hidden", ""); code != http.StatusUnauthorized {
		t.Errorf("signed out = %d", code)
	}

	if err := svc.Store.DeleteUser(ctx, "u2"); err != nil {
		t.Fatal(err)
	}
	if left, _ := svc.Store.HiddenTitles(ctx, "u2"); len(left) != 0 {
		t.Errorf("left of a removed user: %v", left)
	}
}
