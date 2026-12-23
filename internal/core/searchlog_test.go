package core

import (
	"errors"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/release"
)

func TestSearchLog(t *testing.T) {
	svc, _ := newService(t, nil)
	each := func(fast, slow time.Duration, err error) []IndexerSearch {
		return []IndexerSearch{
			{Indexer: "fast", Took: fast, Releases: make([]release.Release, 2)},
			{Indexer: "slow", Took: slow, Err: err, Solves: []indexer.Solve{{Took: slow / 2}}},
		}
	}
	for i := range 10 {
		var err error
		if i == 9 {
			err = errors.New("away")
		}
		svc.noteSearch(indexer.Query{Type: "tv", Title: "Severance", Season: 2}, time.Second, each(time.Second, time.Duration(i+1)*2*time.Second, err))
	}
	got := Speeds(svc.Searches(time.Time{}, "severance"))
	want := IndexerSpeed{Name: "slow", Queries: 10, Failed: 1, Empty: 9, Median: 10, P90: 18, Slowest: 20, Solves: 10, Solving: 5, Held: 10}
	if len(got) != 2 || got[0] != want || got[1].Median != 1 || got[1].Held != 0 {
		t.Errorf("%+v", got)
	}
	if n := len(svc.Searches(svc.Now().Add(time.Hour), "")) + len(svc.Searches(time.Time{}, "other")); n != 0 {
		t.Error("filters", n)
	}
	for range maxSearches {
		svc.noteSearch(indexer.Query{Title: "Heat", Year: 1995}, time.Second, each(1, 2, nil))
	}
	if all := svc.Searches(time.Time{}, ""); len(all) != maxSearches || all[len(all)-1].For != "Heat (1995)" {
		t.Error("kept", len(all))
	}
}
