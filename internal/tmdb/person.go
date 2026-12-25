package tmdb

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The kinds of work a person's page shows.
const (
	Acting    = "acting"
	Directing = "directing"
)

// PersonRef names somebody who worked on a title.
type PersonRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Person is somebody who acts in or directs movies and series.
type Person struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Biography   string   `json:"biography"`
	Birthday    string   `json:"birthday"` // YYYY-MM-DD or empty, as is Deathday
	Deathday    string   `json:"deathday"`
	Birthplace  string   `json:"birthplace"`
	ProfilePath string   `json:"profilePath"`
	KnownFor    string   `json:"knownFor"` // TMDB's department, such as Acting or Writing
	IMDBID      string   `json:"imdbId"`
	Acting      []Credit `json:"-"` // the newest first, unknown dates last
	Directing   []Credit `json:"-"`
}

// Credit is a title somebody worked on.
type Credit struct {
	Result
	Character string // who they play, empty when unknown or not acting
	date      string
}

// Age is how old somebody is, or was when they died. It is 0 when unknown.
func (p Person) Age(now time.Time) int {
	born, err := time.Parse(time.DateOnly, p.Birthday)
	if err != nil {
		return 0
	}
	if p.Deathday != "" {
		if now, err = time.Parse(time.DateOnly, p.Deathday); err != nil {
			return 0
		}
	}
	age := now.Year() - born.Year()
	if now.Month() < born.Month() || now.Month() == born.Month() && now.Day() < born.Day() {
		age--
	}
	return max(age, 0)
}

// Talk shows and news, where people are guests as themselves.
var guestGenres = []int{10763, 10767}

type rawCredit struct {
	rawResult
	GenreIDs  []int  `json:"genre_ids"`
	Character string `json:"character"`
	Job       string `json:"job"`
}

func (c *Client) Person(ctx context.Context, id int64) (Person, error) {
	var raw struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		Biography    string `json:"biography"`
		Birthday     string `json:"birthday"`
		Deathday     string `json:"deathday"`
		PlaceOfBirth string `json:"place_of_birth"`
		ProfilePath  string `json:"profile_path"`
		Department   string `json:"known_for_department"`
		IMDBID       string `json:"imdb_id"`
		Credits      struct {
			Cast []rawCredit `json:"cast"`
			Crew []rawCredit `json:"crew"`
		} `json:"combined_credits"`
	}
	if err := c.get(ctx, "/person/"+strconv.FormatInt(id, 10), url.Values{"append_to_response": {"combined_credits"}}, &raw); err != nil {
		return Person{}, err
	}
	return Person{
		ID: raw.ID, Name: raw.Name, Biography: strings.TrimSpace(raw.Biography), Birthday: raw.Birthday, Deathday: raw.Deathday,
		Birthplace: raw.PlaceOfBirth, ProfilePath: raw.ProfilePath, KnownFor: raw.Department, IMDBID: raw.IMDBID,
		Acting: credits(raw.Credits.Cast, func(r rawCredit) bool {
			return r.MediaType != "tv" || !slices.ContainsFunc(r.GenreIDs, func(g int) bool { return slices.Contains(guestGenres, g) })
		}),
		Directing: credits(raw.Credits.Crew, func(r rawCredit) bool { return r.Job == "Director" }),
	}, nil
}

// credits lists every title once. Somebody can play more than one part in it.
func credits(raw []rawCredit, keep func(rawCredit) bool) []Credit {
	type key struct {
		typ string
		id  int64
	}
	at := map[key]int{}
	var out []Credit
	for _, r := range raw {
		if r.MediaType != "movie" && r.MediaType != "tv" || !keep(r) {
			continue
		}
		k, character := key{r.MediaType, r.ID}, strings.TrimSpace(r.Character)
		if i, twice := at[k]; twice {
			c := &out[i]
			if c.Character == "" {
				c.Character = character
			} else if character != "" && !slices.Contains(strings.Split(c.Character, ", "), character) {
				c.Character += ", " + character
			}
			continue
		}
		at[k] = len(out)
		out = append(out, Credit{Result: r.normalise(r.MediaType), Character: character, date: r.ReleaseDate + r.FirstAirDate})
	}
	slices.SortStableFunc(out, func(a, b Credit) int { return strings.Compare(b.date, a.date) })
	return out
}
