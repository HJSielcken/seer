package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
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
	if err := s.DeleteMedia(ctx, matrix.ID); err != nil {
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
	if _, err := s.db.Exec(`DROP TABLE blocked_names; ALTER TABLE media DROP COLUMN resolutions;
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
