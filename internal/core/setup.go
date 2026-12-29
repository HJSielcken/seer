package core

import (
	"context"
	"errors"
	"time"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

// SetUpJellyfin prepares the Jellyfin that starts together with seer
// (docker-compose.yml): it makes the account, the libraries and the API key. It
// does nothing once seer has a key, and never changes a Jellyfin that has other
// accounts than the one from the environment.
func (s *Service) SetUpJellyfin(ctx context.Context, username, password string) {
	started := time.Now()
	for {
		st := s.Settings()
		if password == "" || st.Jellyfin.URL == "" || st.Jellyfin.APIKey != "" {
			return
		}
		key, err := jellyfin.SetUp(ctx, st.Jellyfin.URL, jellyfin.NewServer{
			Username: username, Password: password, Language: st.TMDB.Language, Country: st.TMDB.Region,
			Libraries: []jellyfin.Library{
				{Name: "Movies", Type: "movies", Locations: []string{st.Paths.JellyfinMap.Apply(st.Paths.MoviesLibrary)}},
				{Name: "Series", Type: "tvshows", Locations: []string{st.Paths.JellyfinMap.Apply(st.Paths.TVLibrary)}},
			}})
		switch {
		case err == nil:
			st = s.Settings() // somebody may have changed something meanwhile
			st.Jellyfin.APIKey = key
			if err := s.SaveSettings(ctx, st); err != nil {
				s.Log.Error("save the API key of Jellyfin", "err", err)
				return
			}
			s.Log.Info("Jellyfin is ready", "user", username)
			if _, err := s.SyncJellyfin(ctx); err != nil {
				s.Log.Warn("jellyfin sync", "err", err)
			}
			return
		case errors.Is(err, jellyfin.ErrBadLogin):
			s.Log.Warn("Jellyfin was set up before with another account: make an API key there and enter it in Settings")
			return
		case !errors.Is(err, jellyfin.ErrStarting) || time.Since(started) > 10*time.Minute:
			s.Log.Error("couldn't set up Jellyfin. Restart seer to try again, or enter an API key in Settings", "err", err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
