package play

import (
	"context"
	"errors"
	"strconv"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
)

// ErrNoFavorites means there is no Jellyfin account to keep favorites in.
var ErrNoFavorites = errors.New("sign in with your Jellyfin account to keep favorites")

// Favorites are the movies and series somebody marked as a favorite. Jellyfin
// keeps them, so its own apps show the same ones.
type Favorites struct {
	Own      bool    `json:"own"` // false without a Jellyfin account to keep them in
	MediaIDs []int64 `json:"mediaIds"`
}

type tmdbKey struct{ kind, id string }

// Favorites lists those of a user that are in the library.
func (p *Player) Favorites(ctx context.Context, u store.User) (Favorites, error) {
	out := Favorites{MediaIDs: []int64{}}
	if !p.Jellyfin().Configured() || u.ID == "local" {
		return out, nil
	}
	items, err := p.Jellyfin().Favorites(ctx, u.ID)
	if err != nil {
		return out, err
	}
	all, err := p.Store.ListMedia(ctx)
	if err != nil {
		return out, err
	}
	liked, byTMDB := map[string]bool{}, map[tmdbKey]bool{}
	for _, it := range items {
		liked[it.ID] = true
		kind := "tv"
		if it.Type == "Movie" {
			kind = "movie"
		}
		if id := it.Provider("Tmdb"); id != "" {
			byTMDB[tmdbKey{kind, id}] = true
		}
	}
	out.Own = true
	for _, m := range all {
		// A title that seer has no Jellyfin id of yet is known by its TMDB id.
		if m.JellyfinID != "" && liked[m.JellyfinID] || byTMDB[tmdbKey{m.Type, strconv.FormatInt(m.TMDBID, 10)}] {
			out.MediaIDs = append(out.MediaIDs, m.ID)
		}
	}
	return out, nil
}

// SetFavorite marks a title as a favorite in Jellyfin, or takes that back.
func (p *Player) SetFavorite(ctx context.Context, u store.User, mediaID int64, on bool) error {
	m, err := p.Store.Media(ctx, mediaID)
	if err != nil {
		return err
	}
	if !p.Jellyfin().Configured() || u.ID == "local" {
		return ErrNoFavorites
	}
	if p.Resolve(ctx, &m); m.JellyfinID == "" {
		return ErrNoFile
	}
	err = p.Jellyfin().SetFavorite(ctx, u.ID, m.JellyfinID, on)
	if jellyfin.IsNotFound(err) {
		return jellyfin.ErrNotVisible
	}
	return err
}
