package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPerson(t *testing.T) {
	srv := newTestServer(t)
	svc := svcOf(t, srv)
	_, kid, _ := signIn(t, srv.URL, svc.Store) // Dune, tmdb 1
	svc.Now = func() time.Time { return time.Date(2026, 2, 23, 12, 0, 0, 0, time.UTC) }
	cfg := svc.Settings()
	cfg.TMDB.APIKey = "k"
	if err := svc.SaveSettings(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/person/7":
			io.WriteString(w, `{"id":7,"name":"Mara Ellison","biography":" An actor. ","birthday":"1973-02-24","deathday":null,"place_of_birth":"Hull",
				"profile_path":null,"known_for_department":"Directing","imdb_id":"nm7","combined_credits":{"cast":[
				{"id":4,"media_type":"movie","title":"Someday","release_date":"","character":""},
				{"id":1,"media_type":"movie","title":"Dune","release_date":"2021-09-15","character":"Jessica"},
				{"id":1,"media_type":"tv","name":"Alone","first_air_date":"2024-01-02","character":"Officer Powell"},
				{"id":1,"media_type":"tv","name":"Alone","first_air_date":"2024-01-02","character":"Chief Powell"},
				{"id":1,"media_type":"tv","name":"Alone","first_air_date":"2024-01-02","character":"Chief Powell"},
				{"id":9,"media_type":"tv","name":"Late Talk","first_air_date":"2020-01-02","character":"Self","genre_ids":[35,10767]}],
				"crew":[{"id":5,"media_type":"movie","title":"Heat","release_date":"1995-12-15","job":"Director"},
				{"id":6,"media_type":"movie","title":"Ronin","release_date":"1998-12-15","job":"Producer"}]}}`)
		case "/movie/5":
			io.WriteString(w, `{"id":5,"title":"Heat","credits":{"cast":[{"id":8,"name":"Lev"}],"crew":[{"id":7,"name":"Mara Ellison","job":"Director"},{"id":2,"name":"Kim","job":"Writer"}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)
	svc.TMDB().BaseURL = fake.URL

	var p struct {
		Name, Biography, Birthday, Deathday, Birthplace string
		Age                                             int
		Links                                           map[string]string
		Work                                            []struct {
			Role   string
			Titles []struct {
				Type, Title, Character, Status string
			}
		}
	}
	work := func() string {
		t.Helper()
		p.Work = nil
		get(t, kid, srv.URL+"/api/tmdb/person/7", &p)
		var out []string
		for _, w := range p.Work {
			for _, x := range w.Titles {
				out = append(out, strings.TrimSpace(w.Role+" "+x.Type+" "+x.Title+" "+x.Character))
			}
		}
		return strings.Join(out, "; ")
	}
	const want = "directing movie Heat; acting tv Alone Officer Powell, Chief Powell; acting movie Dune Jessica; acting movie Someday"
	if got := work(); got != want {
		t.Errorf("work: %s\nwant  %s", got, want)
	}
	if p.Name != "Mara Ellison" || p.Biography != "An actor." || p.Birthplace != "Hull" || p.Deathday != "" || p.Age != 52 {
		t.Errorf("person: %+v", p)
	}
	if p.Links["imdb"] != "https://www.imdb.com/name/nm7/" || p.Links["tmdb"] != "https://www.themoviedb.org/person/7" {
		t.Errorf("links: %v", p.Links)
	}
	if dune := p.Work[1].Titles[1]; dune.Status == "" {
		t.Error("a title in the library has no status")
	}
	do(t, kid, "PUT", srv.URL+"/api/hidden/movie/1", `{}`)
	if got := work(); strings.Contains(got, "Dune") || !strings.Contains(got, "tv Alone") {
		t.Errorf("with Dune hidden: %s", got)
	}

	var heat struct {
		Movie struct {
			Rich struct {
				Cast       []struct{ ID int64 }
				Directors  []string
				DirectedBy []struct {
					ID   int64
					Name string
				}
			}
		}
	}
	get(t, kid, srv.URL+"/api/tmdb/movie/5", &heat)
	rich := heat.Movie.Rich
	if len(rich.Cast) != 1 || rich.Cast[0].ID != 8 || len(rich.Directors) != 1 || len(rich.DirectedBy) != 1 || rich.DirectedBy[0].ID != 7 {
		t.Errorf("credits of a movie: %+v", rich)
	}
}
