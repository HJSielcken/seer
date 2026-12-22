package tmdb

import (
	"context"
	"sort"
	"strconv"
)

// CollectionRef names the collection a movie belongs to.
type CollectionRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Collection is a series of films, such as the parts of a trilogy.
type Collection struct {
	ID         int64
	Name       string
	PosterPath string
	Parts      []Part // in the order they came out, unknown dates last
}

// Part is one film of a collection.
type Part struct {
	Result
	ReleaseDate string `json:"releaseDate"`
}

func (c *Client) Collection(ctx context.Context, id int64) (Collection, error) {
	var raw struct {
		ID         int64       `json:"id"`
		Name       string      `json:"name"`
		PosterPath string      `json:"poster_path"`
		Parts      []rawResult `json:"parts"`
	}
	if err := c.get(ctx, "/collection/"+strconv.FormatInt(id, 10), nil, &raw); err != nil {
		return Collection{}, err
	}
	out := Collection{ID: raw.ID, Name: raw.Name, PosterPath: raw.PosterPath}
	for _, r := range raw.Parts {
		if r.MediaType == "" || r.MediaType == "movie" {
			out.Parts = append(out.Parts, Part{Result: r.normalise("movie"), ReleaseDate: r.ReleaseDate})
		}
	}
	sort.SliceStable(out.Parts, func(i, j int) bool {
		a, b := out.Parts[i].ReleaseDate, out.Parts[j].ReleaseDate
		return a != "" && (b == "" || a < b)
	})
	return out, nil
}
