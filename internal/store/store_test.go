package store

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
)

func addMedia(t *testing.T, s *Store, tmdb int64, title string, year int) Media {
	t.Helper()
	m := Media{Type: "movie", TMDBID: tmdb, Title: title, Year: year, AddedAt: time.Now().UTC()}
	if err := s.UpsertMedia(context.Background(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func addEvent(t *testing.T, s *Store, mediaID int64, title string) {
	t.Helper()
	if err := s.AddEvent(context.Background(), &Event{Kind: "requested", MediaID: mediaID, Title: title}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryStaysWithItsTitle(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addMedia(t, s, 1, "Dexter", 2025)
	matrix := addMedia(t, s, 603, "The Matrix", 1999)
	addEvent(t, s, matrix.ID, "The Matrix (1999)")
	if err := s.DeleteMedia(ctx, matrix.ID, "harmen"); err != nil {
		t.Fatal(err)
	}
	betty := addMedia(t, s, 4626, "Ugly Betty", 2006)
	if betty.ID == matrix.ID {
		t.Fatalf("id %d was used again", betty.ID)
	}
	if again := addMedia(t, s, 4626, "Ugly Betty", 2006); again.ID != betty.ID {
		t.Fatalf("refreshing changed the id from %d to %d", betty.ID, again.ID)
	}
	all, err := s.Events(ctx, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].MediaID != 0 || all[0].Title != "The Matrix (1999)" {
		t.Fatalf("history = %+v, want the Matrix row without a link", all)
	}
}

func TestMigrationDetachesHistoryOfReusedIDs(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "seer.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	betty := addMedia(t, s, 4626, "Ugly Betty", 2006)
	addEvent(t, s, betty.ID, "The Matrix (1999)")
	addEvent(t, s, betty.ID, "Ugly Betty (2006)")
	// Back to the schema before the fix.
	if _, err := s.db.Exec(`DROP TABLE season_quality; ALTER TABLE episodes DROP COLUMN resolutions; ALTER TABLE downloads DROP COLUMN upgradable; ALTER TABLE media DROP COLUMN upgrades; ALTER TABLE downloads DROP COLUMN arrived; DROP TABLE removed_titles; DROP TABLE hidden_titles; DROP TABLE play_state; DROP TABLE mcp_tokens; DROP TABLE mcp_connections; DROP TABLE mcp_key; ALTER TABLE media DROP COLUMN alt_titles; ALTER TABLE media DROP COLUMN alt_titles_at; ALTER TABLE files DROP COLUMN found; DROP TABLE wrong_releases; ALTER TABLE downloads DROP COLUMN file_map; DROP TABLE media_info; DROP TABLE problems; DROP TABLE push_subscriptions; DROP TABLE followed_collections; DROP TABLE kept_titles; ALTER TABLE requests DROP COLUMN reason; DROP TABLE subtitle_originals; DROP TABLE subtitle_blocklist; DROP TABLE subtitle_ids; DROP TABLE subtitle_scores; DROP TABLE outages; ALTER TABLE media DROP COLUMN runtime; ALTER TABLE episodes DROP COLUMN runtime; ALTER TABLE media DROP COLUMN original_language; ALTER TABLE media DROP COLUMN upgrade_checked_at; ALTER TABLE downloads DROP COLUMN upgrade; ALTER TABLE downloads DROP COLUMN dismissed; ALTER TABLE files DROP COLUMN subtitles_hi; DROP TABLE blocked_names; ALTER TABLE media DROP COLUMN new_episodes; ALTER TABLE media DROP COLUMN resolutions;
		DROP TRIGGER media_deleted; DROP TABLE media_ids; UPDATE schema_version SET version = 8`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Events(ctx, betty.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Ugly Betty (2006)" {
		t.Fatalf("Ugly Betty's history = %+v, want only its own row", got)
	}
}

func TestRequestsOutliveTheirTitle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "seer.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m, other := addMedia(t, s, 4626, "Ugly Betty", 2006), addMedia(t, s, 603, "The Matrix", 1999)
	add := func(media int64, status string) {
		t.Helper()
		if err := s.AddRequest(ctx, &Request{MediaID: media, Seasons: []int{1}, RequestedBy: "ann", UserID: "u1", Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{RequestApproved, RequestPending, RequestDeclined} {
		add(m.ID, status)
	}
	add(other.ID, RequestApproved)
	// Back to the table that lost requests with their title, to see that the
	// migration keeps every row.
	if _, err := s.db.Exec(`CREATE TABLE old (id INTEGER PRIMARY KEY, media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
			seasons TEXT NOT NULL DEFAULT '[]', requested_by TEXT NOT NULL DEFAULT '', created_at TIMESTAMP NOT NULL,
			status TEXT NOT NULL DEFAULT 'approved', user_id TEXT NOT NULL DEFAULT '', decided_by TEXT NOT NULL DEFAULT '');
		INSERT INTO old SELECT id, media_id, seasons, requested_by, created_at, status, user_id, decided_by FROM requests;
		DROP TABLE season_quality; ALTER TABLE episodes DROP COLUMN resolutions; ALTER TABLE downloads DROP COLUMN upgradable; ALTER TABLE media DROP COLUMN upgrades; ALTER TABLE downloads DROP COLUMN arrived; DROP TABLE removed_titles; DROP TABLE hidden_titles; DROP TABLE play_state; DROP TABLE requests; ALTER TABLE old RENAME TO requests; DROP TABLE mcp_tokens; DROP TABLE mcp_connections; DROP TABLE mcp_key; ALTER TABLE media DROP COLUMN alt_titles; ALTER TABLE media DROP COLUMN alt_titles_at; ALTER TABLE files DROP COLUMN found; DROP TABLE wrong_releases; ALTER TABLE downloads DROP COLUMN file_map; DROP TABLE media_info; DROP TABLE problems; DROP TABLE push_subscriptions; DROP TABLE followed_collections; DROP TABLE kept_titles; DROP TABLE subtitle_originals; DROP TABLE subtitle_blocklist; DROP TABLE subtitle_ids; DROP TABLE subtitle_scores; DROP TABLE outages; ALTER TABLE media DROP COLUMN runtime; ALTER TABLE episodes DROP COLUMN runtime; ALTER TABLE media DROP COLUMN original_language; ALTER TABLE media DROP COLUMN upgrade_checked_at; ALTER TABLE downloads DROP COLUMN upgrade; ALTER TABLE downloads DROP COLUMN dismissed; ALTER TABLE files DROP COLUMN subtitles_hi; ALTER TABLE media DROP COLUMN new_episodes; UPDATE schema_version SET version = 10`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.DeleteMedia(ctx, m.ID, "harmen"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Requests(ctx, "", "", 0)
	if err != nil || len(got) != 4 {
		t.Fatalf("%d requests, %v", len(got), err)
	}
	for i, want := range []string{RequestApproved, RequestDeclined, RequestWithdrawn, RequestWithdrawn} {
		r := got[i] // newest first
		if r.Status != want || len(r.Seasons) != 1 || r.UserID != "u1" {
			t.Errorf("request %d = %+v, want %s", i, r, want)
		}
		if i == 0 {
			if r.MediaID != other.ID || r.Removed != nil {
				t.Errorf("request for another title = %+v", r)
			}
			continue
		}
		if r.MediaID != 0 || r.Removed == nil || r.Removed.Title != "Ugly Betty" || r.Removed.TMDBID != 4626 || r.Removed.Year != 2006 {
			t.Errorf("request %d = %+v for %+v", i, r, r.Removed)
		}
		if by := map[string]string{RequestWithdrawn: "harmen"}[want]; r.DecidedBy != by {
			t.Errorf("request %d decided by %q, want %q", i, r.DecidedBy, by)
		}
	}
}

func TestSizeLimitsBecomePerHour(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "seer.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before := len(migrations) - 13
	if _, err := s.db.Exec(`ALTER TABLE subtitle_originals DROP COLUMN edited; DROP TABLE season_quality; ALTER TABLE episodes DROP COLUMN resolutions; ALTER TABLE downloads DROP COLUMN upgradable; ALTER TABLE media DROP COLUMN upgrades; ALTER TABLE downloads DROP COLUMN arrived; DROP TABLE removed_titles; DROP TABLE hidden_titles; DROP TABLE play_state; DROP TABLE mcp_tokens; DROP TABLE mcp_connections; DROP TABLE mcp_key; ALTER TABLE media DROP COLUMN alt_titles; ALTER TABLE media DROP COLUMN alt_titles_at; ALTER TABLE files DROP COLUMN found; DROP TABLE wrong_releases; ALTER TABLE downloads DROP COLUMN file_map; ALTER TABLE media DROP COLUMN runtime; ALTER TABLE episodes DROP COLUMN runtime; ALTER TABLE downloads DROP COLUMN dismissed;
		INSERT INTO settings (id, data) VALUES (1, '{"profile":{"minSeeders":3,"movieMinMB":500,"movieMaxMB":30000,"episodeMinMB":10,"episodeMaxMB":0}}');
		UPDATE schema_version SET version = ?`, before); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st, err := s.Settings(ctx, config.Default())
	if err != nil {
		t.Fatal(err)
	}
	p := st.Profile
	if p.MovieMinHour != 250 || p.MovieMaxHour != 15000 || p.EpisodeMinHour != 50 || p.EpisodeMaxHour != 0 || p.MinSeeders != 3 {
		t.Errorf("limits: %+v", p)
	}
}

func TestMigrationAddsMissingHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "seer.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	m := addMedia(t, s, 4626, "Ugly Betty", 2006)
	one := 1
	for _, d := range []Download{
		{Season: &one, Episodes: []int{2}, Title: "gone", Status: DownloadRemoved},
		{Season: &one, Episodes: []int{1, 2}, Title: "pack", Status: DownloadImported},
		{Title: "known", Status: DownloadImported},
		{Title: "bad", Status: DownloadFailed},
		{Title: "busy", Status: DownloadDownloading},
	} {
		d.MediaID, d.InfoHash = m.ID, d.Title
		if err := s.AddDownload(ctx, &d); err != nil {
			t.Fatal(err)
		}
		d.Error = "stalled for 5 checks"
		if err := s.UpdateDownload(ctx, &d); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddEvent(ctx, &Event{Kind: "upgraded", MediaID: m.ID, Title: "Ugly Betty (2006)", Detail: "known"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE subtitle_originals DROP COLUMN edited; DROP TABLE season_quality; ALTER TABLE episodes DROP COLUMN resolutions; ALTER TABLE downloads DROP COLUMN upgradable; ALTER TABLE media DROP COLUMN upgrades; ALTER TABLE downloads DROP COLUMN arrived; DROP TABLE removed_titles; DROP TABLE hidden_titles; DROP TABLE play_state; DROP TABLE mcp_tokens; DROP TABLE mcp_connections; DROP TABLE mcp_key; ALTER TABLE media DROP COLUMN alt_titles; ALTER TABLE media DROP COLUMN alt_titles_at; ALTER TABLE files DROP COLUMN found; DROP TABLE wrong_releases; ALTER TABLE downloads DROP COLUMN file_map; ALTER TABLE downloads DROP COLUMN dismissed; UPDATE schema_version SET version = version - 12`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := map[string]string{}
	ev, err := s.Events(ctx, m.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ev {
		if e.Title != "Ugly Betty (2006)" || time.Since(e.At) > time.Hour {
			t.Errorf("event %+v", e)
		}
		got[e.Detail] = e.Kind
	}
	want := map[string]string{"S01E02 · gone": "cancelled", "S01 · pack": "imported", "known": "upgraded", "bad: stalled for 5 checks": "failed"}
	if !maps.Equal(got, want) || len(ev) != len(want) {
		t.Errorf("history = %v, want %v", got, want)
	}
}
