package api

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/HJSielcken/seer/internal/tmdb"
)

type creditView struct {
	Hit
	Character string `json:"character"`
}

type workView struct {
	Role   string       `json:"role"` // tmdb.Acting or tmdb.Directing
	Titles []creditView `json:"titles"`
}

type personView struct {
	tmdb.Person
	Age   int               `json:"age"` // 0 when unknown
	Links map[string]string `json:"links"`
	Work  []workView        `json:"work"` // what they are known for first; without titles it is left out
}

// tmdbPerson is somebody with the movies and series they act in and direct,
// without those the user hid.
func (s *Server) tmdbPerson(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	p, err := s.Svc.TMDB().Person(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	out := personView{Person: p, Age: p.Age(s.Svc.Now()), Links: map[string]string{"tmdb": fmt.Sprintf("https://www.themoviedb.org/person/%d", id)}, Work: []workView{}}
	if p.IMDBID != "" {
		out.Links["imdb"] = "https://www.imdb.com/name/" + p.IMDBID + "/"
	}
	hidden := s.hidden(r)
	for _, x := range []struct {
		role string
		list []tmdb.Credit
	}{{tmdb.Acting, p.Acting}, {tmdb.Directing, p.Directing}} {
		list := without(x.list, func(c tmdb.Credit) bool { return hidden.title(c.Type, c.TMDBID) })
		if len(list) == 0 {
			continue
		}
		plain := make([]tmdb.Result, len(list))
		for i, c := range list {
			plain[i] = c.Result
		}
		work := workView{Role: x.role, Titles: make([]creditView, len(list))}
		for i, h := range s.hits(r.Context(), plain) {
			work.Titles[i] = creditView{h, list[i].Character}
		}
		out.Work = append(out.Work, work)
	}
	if p.KnownFor == "Directing" {
		slices.Reverse(out.Work)
	}
	writeJSON(w, out)
}
