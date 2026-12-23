package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/indexer"
)

// maxSearches is how many searches are remembered, since seer started.
const maxSearches = 1000

// PastSearch is a search on all indexers, with how long that took.
type PastSearch struct {
	At       time.Time     `json:"at"`
	For      string        `json:"for"`
	Seconds  float64       `json:"seconds"`
	Found    int           `json:"found"`
	Indexers []PastIndexer `json:"indexers"` // slowest first
}

// PastIndexer is one query to one indexer in it.
type PastIndexer struct {
	Name    string  `json:"name"`
	Asked   string  `json:"asked,omitempty"` // when it was another text than the title
	Seconds float64 `json:"seconds"`
	Found   int     `json:"found"`
	Solves  int     `json:"flareSolverrPages,omitempty"`
	Solving float64 `json:"flareSolverrSeconds,omitempty"`
	Error   string  `json:"error,omitempty"`
}

// IndexerSpeed is how fast an indexer was over a number of searches.
type IndexerSpeed struct {
	Name    string  `json:"name"`
	Queries int     `json:"queries"`
	Failed  int     `json:"failed"`
	Empty   int     `json:"empty"`  // worked, and found nothing
	Median  float64 `json:"median"` // seconds
	P90     float64 `json:"p90"`    // 9 of 10 were as fast as this
	Slowest float64 `json:"slowest"`
	Solves  int     `json:"flareSolverrPages"`
	Solving float64 `json:"flareSolverrMedian"` // seconds a query spent there, of those that did
	Held    int     `json:"heldUp"`             // searches that waited for this one the longest
}

type searchBook struct {
	mu   sync.Mutex
	list []PastSearch // oldest first
}

func inSeconds(d time.Duration) float64 {
	return float64(d.Round(10*time.Millisecond).Milliseconds()) / 1000
}

// noteSearch remembers a search and logs it.
func (s *Service) noteSearch(q indexer.Query, took time.Duration, each []IndexerSearch) {
	if len(each) == 0 {
		return
	}
	p := PastSearch{At: s.Now().UTC(), For: titleYear(q.Title, q.Year), Seconds: inSeconds(took)}
	if q.Season > 0 {
		p.For += fmt.Sprintf(" S%02d", q.Season)
		if q.Episode > 0 {
			p.For += fmt.Sprintf("E%02d", q.Episode)
		}
	}
	if q.Text != "" {
		p.For = q.Text
	}
	failed := 0
	for _, e := range each {
		i := PastIndexer{Name: e.Indexer, Seconds: inSeconds(e.Took), Found: len(e.Releases), Solves: len(e.Solves)}
		if e.Query.Text != q.Text {
			i.Asked = e.Query.Text
		}
		var solving time.Duration
		for _, sv := range e.Solves {
			solving += sv.Took
		}
		i.Solving = inSeconds(solving)
		if e.Err != nil {
			i.Error = e.Err.Error()
			failed++
		}
		p.Found += i.Found
		p.Indexers = append(p.Indexers, i)
	}
	slices.SortStableFunc(p.Indexers, func(a, b PastIndexer) int { return cmp.Compare(b.Seconds, a.Seconds) })
	s.searches.mu.Lock()
	if len(s.searches.list) >= maxSearches {
		s.searches.list = slices.Delete(s.searches.list, 0, len(s.searches.list)-maxSearches+1)
	}
	s.searches.list = append(s.searches.list, p)
	s.searches.mu.Unlock()
	slowest := p.Indexers[0]
	s.Log.Info("searched", "for", p.For, "found", p.Found, "seconds", p.Seconds, "slowest", slowest.Name, "flaresolverr", slowest.Solving, "failed", failed)
}

// Searches lists the searches since a time, newest first, only those with the
// text in what they were for.
func (s *Service) Searches(since time.Time, text string) []PastSearch {
	s.searches.mu.Lock()
	defer s.searches.mu.Unlock()
	out := []PastSearch{}
	for _, p := range slices.Backward(s.searches.list) {
		if p.At.Before(since) {
			break
		}
		if strings.Contains(strings.ToLower(p.For), strings.ToLower(text)) {
			out = append(out, p)
		}
	}
	return out
}

// Speeds sums searches up per indexer, slowest first.
func Speeds(searches []PastSearch) []IndexerSpeed {
	took, solving := map[string][]float64{}, map[string][]float64{}
	sums := map[string]*IndexerSpeed{}
	for _, p := range searches {
		for n, i := range p.Indexers {
			sum := sums[i.Name]
			if sum == nil {
				sum = &IndexerSpeed{Name: i.Name}
				sums[i.Name] = sum
			}
			sum.Queries++
			sum.Solves += i.Solves
			switch {
			case i.Error != "":
				sum.Failed++
			case i.Found == 0:
				sum.Empty++
			}
			if n == 0 {
				sum.Held++
			}
			took[i.Name] = append(took[i.Name], i.Seconds)
			if i.Solves > 0 {
				solving[i.Name] = append(solving[i.Name], i.Solving)
			}
		}
	}
	out := []IndexerSpeed{}
	for name, sum := range sums {
		sum.Median, sum.P90, sum.Slowest = quantile(took[name], 0.5), quantile(took[name], 0.9), quantile(took[name], 1)
		sum.Solving = quantile(solving[name], 0.5)
		out = append(out, *sum)
	}
	slices.SortFunc(out, func(a, b IndexerSpeed) int {
		return cmp.Or(cmp.Compare(b.Median, a.Median), strings.Compare(a.Name, b.Name))
	})
	return out
}

// quantile is the value that a part of the list is at or below.
func quantile(list []float64, part float64) float64 {
	if len(list) == 0 {
		return 0
	}
	slices.Sort(list)
	return list[max(int(part*float64(len(list))+0.999999)-1, 0)]
}
