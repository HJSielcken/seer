package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBlockedReleases(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	if err := s.UpsertMedia(ctx, &m); err != nil {
		t.Fatal(err)
	}
	_ = s.Block(ctx, "aa", m.ID, "Dune.2021.1080p", "stalled")
	_ = s.Block(ctx, "bb", 99, "Gone.2020.1080p", "stalled")
	_ = s.BlockName(ctx, "dune 2021 720p", m.ID, "Dune.2021.720p", "from Radarr")
	list, err := s.BlockedReleases(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, b := range list {
		if gone := b.Hash == "bb"; gone != (b.MediaID == 0) || gone != (b.MediaTitle == "") {
			t.Errorf("%+v", b)
		}
	}
	if err := s.Unblock(ctx, "aa", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Unblock(ctx, "aa", ""); err != ErrNotFound {
		t.Fatal(err)
	}
	if err := s.UnblockMedia(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.BlockedReleases(ctx); len(list) != 1 || list[0].Hash != "bb" {
		t.Fatalf("%+v", list)
	}
	if err := s.UnblockMedia(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.BlockedReleases(ctx); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

func TestSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "seer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = s.UpsertMedia(ctx, &m)
	if _, err := s.UpsertUser(ctx, User{ID: "u1", Name: "kid"}, true); err != nil {
		t.Fatal(err)
	}
	_ = s.CreateSession(ctx, "secret-token", "u1", time.Now().Add(time.Hour))
	path := filepath.Join(dir, "copy.db")
	if err := s.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, path); err != nil {
		t.Fatal(err)
	}
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := c.Media(ctx, m.ID); err != nil || got.Title != "Dune" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := c.SessionUser(ctx, "secret-token"); err != ErrNotFound {
		t.Fatal("the copy still has the sign-ins")
	}
	if _, err := s.SessionUser(ctx, "secret-token"); err != nil {
		t.Fatal("the original lost its sign-ins")
	}

	// What isn't a database of seer, or one of a later version, is turned down.
	junk := filepath.Join(dir, "junk.db")
	_ = os.WriteFile(junk, []byte("hello there, this is no database at all"), 0o600)
	if err := Check(ctx, junk); err == nil {
		t.Error("junk passes")
	}
	other := filepath.Join(dir, "newer.db")
	_ = s.Snapshot(ctx, other)
	n, _ := Open(other)
	_, _ = n.db.Exec(`UPDATE schema_version SET version = 9999`)
	n.Close()
	if err := Check(ctx, other); err == nil {
		t.Error("a newer version passes")
	}
}
