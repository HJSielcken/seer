package core

import (
	"context"

	"github.com/HJSielcken/seer/internal/store"
)

// ImportJellyfinUsers adds every enabled Jellyfin account to seer so they
// can be given permissions before they first sign in. It returns how many
// users are known afterwards.
func (s *Service) ImportJellyfinUsers(ctx context.Context) (int, error) {
	j := s.Jellyfin()
	users, disabled, err := j.Users(ctx)
	if err != nil {
		return 0, err
	}
	def := s.Settings().Users.DefaultPermissions
	ids := make([]string, 0, len(users))
	for i, ju := range users {
		ids = append(ids, ju.ID)
		u := store.User{ID: ju.ID, Name: ju.Name, JellyfinAdmin: ju.Admin, Disabled: disabled[i], Permissions: def}
		if _, err := s.Store.UpsertUser(ctx, u, false); err != nil {
			return 0, err
		}
	}
	if len(ids) > 0 { // never mark everyone gone on an odd empty answer
		if _, err := s.Store.MarkGone(ctx, ids); err != nil {
			return 0, err
		}
	}
	all, err := s.Store.Users(ctx)
	return len(all), err
}

// recipients picks the users who want to hear about an event: requesters of
// the item for events about their own requests, and users with notifyAll who
// manage requests (or are admins) for everything. What is broken goes to
// people who manage the settings. Who has no email address or device is in
// there too.
func (s *Service) recipients(ctx context.Context, kind string, mediaID int64, t telling) []store.User {
	users, err := s.Store.Users(ctx)
	if err != nil {
		return nil
	}
	mine := map[string]bool{}
	switch {
	case t.only != "":
		mine[t.only] = true
	case mediaID != 0 && kind != EventProblem:
		mine, _ = s.Store.Requesters(ctx, mediaID)
	}
	var out []store.User
	for _, u := range users {
		if u.Disabled || u.Gone || u.ID == t.except {
			continue
		}
		wants := wantsKind(u.NotifyEvents, kind)
		// What is broken concerns whoever can fix it, and nobody else.
		if kind == EventBroken || kind == EventSolved {
			if wants && u.Can(store.PermManageSettings) {
				out = append(out, u)
			}
			continue
		}
		if !wants && !(t.asked && u.ID == t.only) {
			continue
		}
		everything := u.NotifyAll && (u.Can(store.PermManageRequests) || u.Can(store.PermManageDownloads))
		switch {
		case kind == EventRequested && u.Can(store.PermManageRequests):
			everything = true // pending requests go to whoever can approve them
		case kind == EventProblem:
			everything = u.Can(store.PermManageLibrary) // and problems to whoever can solve them
		}
		if mine[u.ID] || everything {
			out = append(out, u)
		}
	}
	return out
}
