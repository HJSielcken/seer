package core

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/subs"
)

// Version is set at build time with -ldflags "-X .../core.Version=...".
var Version = "dev"

var started = time.Now()

// ---------------------------------------------------------------- logs

// LogLine is one captured log record.
type LogLine struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Attrs   string    `json:"attrs"`
}

// LogBuffer is an slog.Handler that keeps the last records in memory for
// the system page and passes everything on to the next handler.
type LogBuffer struct {
	next  slog.Handler
	attrs []slog.Attr
	ring  *ring
}

type ring struct {
	mu    sync.Mutex
	lines []LogLine
	pos   int
	full  bool
}

func NewLogBuffer(next slog.Handler, size int) *LogBuffer {
	return &LogBuffer{next: next, ring: &ring{lines: make([]LogLine, size)}}
}

func (b *LogBuffer) Enabled(ctx context.Context, l slog.Level) bool { return b.next.Enabled(ctx, l) }

func (b *LogBuffer) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelInfo {
		var sb strings.Builder
		write := func(a slog.Attr) bool {
			if sb.Len() > 0 {
				sb.WriteByte(' ')
			}
			fmt.Fprintf(&sb, "%s=%v", a.Key, a.Value.Any())
			return true
		}
		for _, a := range b.attrs {
			write(a)
		}
		r.Attrs(write)
		b.ring.add(LogLine{Time: r.Time, Level: r.Level.String(), Message: r.Message, Attrs: sb.String()})
	}
	return b.next.Handle(ctx, r)
}

func (b *LogBuffer) WithAttrs(as []slog.Attr) slog.Handler {
	return &LogBuffer{next: b.next.WithAttrs(as), attrs: append(append([]slog.Attr{}, b.attrs...), as...), ring: b.ring}
}

func (b *LogBuffer) WithGroup(name string) slog.Handler {
	return &LogBuffer{next: b.next.WithGroup(name), attrs: b.attrs, ring: b.ring}
}

func (r *ring) add(l LogLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines[r.pos] = l
	r.pos = (r.pos + 1) % len(r.lines)
	if r.pos == 0 {
		r.full = true
	}
}

// Lines returns captured records, newest first, optionally only warnings
// and errors.
func (b *LogBuffer) Lines(problemsOnly bool) []LogLine {
	r := b.ring
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.pos
	if r.full {
		n = len(r.lines)
	}
	out := make([]LogLine, 0, n)
	for i := 1; i <= n; i++ {
		l := r.lines[(r.pos-i+len(r.lines))%len(r.lines)]
		if problemsOnly && l.Level != "WARN" && l.Level != "ERROR" {
			continue
		}
		out = append(out, l)
	}
	return out
}

// ---------------------------------------------------------------- indexer health

// IndexerHealth is how an indexer has been doing.
type IndexerHealth struct {
	Name         string     `json:"name"`
	Movies       bool       `json:"movies"`
	TV           bool       `json:"tv"`
	LastOK       *time.Time `json:"lastOk"`
	LastError    string     `json:"lastError"`
	LastErrorAt  *time.Time `json:"lastErrorAt"`
	Trouble      string     `json:"trouble"` // the last error in words
	LastResults  int        `json:"lastResults"`
	LastDuration string     `json:"lastDuration"`
	Failures     int        `json:"failures"` // in a row
	Searches     int        `json:"searches"`
	Status       string     `json:"status"` // ok, failing, unknown
}

type healthBook struct {
	mu sync.Mutex
	m  map[string]*IndexerHealth
}

func (h *healthBook) record(name string, n int, dur time.Duration, err error, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]*IndexerHealth{}
	}
	e := h.m[name]
	if e == nil {
		e = &IndexerHealth{Name: name}
		h.m[name] = e
	}
	e.Searches++
	e.LastDuration = dur.Round(10 * time.Millisecond).String()
	if err != nil {
		e.Failures++
		e.LastError = err.Error()
		if e.Trouble = trouble(e.LastError); e.Trouble == "" {
			e.Trouble = "The last search failed."
		}
		e.LastErrorAt = &now
		return
	}
	e.Failures = 0
	e.LastOK = &now
	e.LastResults = n
}

// IndexerHealth lists configured indexers with their recent results.
func (s *Service) IndexerHealth() []IndexerHealth {
	s.health.mu.Lock()
	defer s.health.mu.Unlock()
	var out []IndexerHealth
	for _, ix := range s.Indexers() {
		e := IndexerHealth{Name: ix.Name(), Status: "unknown"}
		if h := s.health.m[ix.Name()]; h != nil {
			e = *h
		}
		e.Movies, e.TV = ix.Supports("movie"), ix.Supports("tv")
		switch {
		case e.Failures > 0:
			e.Status = "failing"
		case e.LastOK != nil:
			e.Status = "ok"
		default:
			e.Status = "unknown"
		}
		out = append(out, e)
	}
	return out
}

// TestIndexers runs a small search on every indexer and records the result.
func (s *Service) TestIndexers(ctx context.Context) []IndexerHealth {
	var wg sync.WaitGroup
	for _, ix := range s.Indexers() {
		wg.Add(1)
		go func(ix indexer.Indexer) {
			defer wg.Done()
			q := indexer.Query{Type: "movie", Title: "The Matrix", Year: 1999, IMDBID: "tt0133093"}
			if !ix.Supports("movie") {
				q = indexer.Query{Type: "tv", Title: "Breaking Bad", Season: 1, Episode: 1, IMDBID: "tt0903747"}
			}
			cctx, cancel := context.WithTimeout(ctx, searchTimeout)
			defer cancel()
			start := time.Now()
			rs, err := ix.Search(cctx, q)
			if err == nil && len(rs) == 0 {
				err = fmt.Errorf("no results for a test search (%s)", q.Title)
			}
			if err != nil {
				s.Log.Warn("indexer test failed", "indexer", ix.Name(), "err", err)
			}
			s.health.record(ix.Name(), len(rs), time.Since(start), err, s.Now().UTC())
		}(ix)
	}
	wg.Wait()
	return s.IndexerHealth()
}

// ---------------------------------------------------------------- status

const chipName = "Graphics chip"

// ChipCheck is how the graphics chip does. A server without one is fine.
func ChipCheck(works, missing bool, why string) Check {
	switch {
	case works:
		return Check{Name: chipName, OK: true, Detail: "converts streams"}
	case missing:
		return Check{Name: chipName, OK: true, Detail: "none, so the processor converts streams"}
	}
	return Check{Name: chipName, Detail: "the processor converts streams", Problem: why}
}

// Check is the state of one dependency.
type Check struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail"`
	Problem string `json:"problem,omitempty"`
}

// Disk is free space on a library or download path.
type Disk struct {
	Path  string `json:"path"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	Error string `json:"error,omitempty"`
	// Low means downloads wait, because less than MinFree is free.
	Low     bool   `json:"low"`
	MinFree uint64 `json:"minFree"`
}

// SystemStatus is everything the system page shows.
type SystemStatus struct {
	Version   string          `json:"version"`
	Go        string          `json:"go"`
	Started   time.Time       `json:"started"`
	Uptime    string          `json:"uptime"`
	DataDir   string          `json:"dataDir"`
	DBSize    int64           `json:"dbSize"`
	Checks    []Check         `json:"checks"`
	Indexers  []IndexerHealth `json:"indexers"`
	Disks     []Disk          `json:"disks"`
	Counts    map[string]int  `json:"counts"`
	Problems  int             `json:"problems"`
	NextTasks []string        `json:"nextTasks"`
}

// System gathers status. dataDir locates the database for its size.
func (s *Service) System(ctx context.Context, dataDir string) SystemStatus {
	st := s.Settings()
	out := SystemStatus{Version: Version, Go: runtime.Version(), Started: started,
		Uptime: time.Since(started).Round(time.Second).String(), DataDir: dataDir, Counts: map[string]int{}}
	if fi, err := os.Stat(filepath.Join(dataDir, "seer.db")); err == nil {
		out.DBSize = fi.Size()
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	add := func(c Check) {
		mu.Lock()
		out.Checks = append(out.Checks, c)
		mu.Unlock()
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	wg.Add(3)
	go func() {
		defer wg.Done()
		c := Check{Name: "qBittorrent"}
		if v, ok := s.Torrent().(interface {
			Version(context.Context) (string, error)
		}); ok {
			ver, err := v.Version(cctx)
			c.OK, c.Detail = err == nil, "version "+ver
			if err != nil {
				c.Detail, c.Problem = st.QBittorrent.URL, err.Error()
			}
		}
		add(c)
	}()
	go func() {
		defer wg.Done()
		c := Check{Name: "Jellyfin"}
		j := s.Jellyfin()
		if !j.Configured() {
			c.Problem = "not configured"
		} else if ver, err := j.Ping(cctx); err != nil {
			c.Detail, c.Problem = st.Jellyfin.URL, err.Error()
		} else {
			c.OK, c.Detail = true, "version "+ver
		}
		add(c)
	}()
	go func() {
		defer wg.Done()
		c := Check{Name: "TMDB"}
		if st.TMDB.APIKey == "" {
			c.Problem = "no API key"
		} else if _, _, err := s.TMDB().Trending(cctx, 1); err != nil {
			c.Problem = err.Error()
		} else {
			c.OK, c.Detail = true, "reachable"
		}
		add(c)
	}()
	wg.Wait()
	sub := Check{Name: "Subtitles", OK: true, Detail: "No subtitle site is on"}
	var from []string
	if st.Subtitles.OpenSubtitlesAPIKey != "" {
		from = append(from, subs.NameOpenSubtitles)
	}
	if st.Subtitles.SubVault {
		from = append(from, subs.NameSubVault)
	}
	if st.Subtitles.YIFY {
		from = append(from, subs.NameYIFY)
	}
	if len(from) > 0 {
		sub.Detail = strings.Join(from, ", ")
	}
	if !st.Subtitles.Enabled {
		sub.Detail = "off"
	}
	out.Checks = append(out.Checks, sub)
	if s.Chip != nil && st.Play.Enabled && st.Play.Stream.Enabled {
		out.Checks = append(out.Checks, s.Chip())
	}
	order := map[string]int{"qBittorrent": 0, "Jellyfin": 1, "TMDB": 2, "Subtitles": 3, chipName: 4}
	for i := 1; i < len(out.Checks); i++ {
		for j := i; j > 0 && order[out.Checks[j].Name] < order[out.Checks[j-1].Name]; j-- {
			out.Checks[j], out.Checks[j-1] = out.Checks[j-1], out.Checks[j]
		}
	}
	out.Indexers = s.IndexerHealth()
	for _, c := range out.Checks {
		if !c.OK {
			out.Problems++
		}
	}
	for _, ix := range out.Indexers {
		if ix.Status == "failing" {
			out.Problems++
		}
	}
	seen := map[string]bool{}
	for _, p := range []string{st.Paths.MoviesLibrary, st.Paths.TVLibrary} {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		d := Disk{Path: p, MinFree: s.minFree()}
		if free, total, err := s.DiskSpace(p); err != nil {
			d.Error = err.Error()
		} else {
			d.Free, d.Total, d.Low = free, total, free < d.MinFree
		}
		if d.Low {
			out.Problems++
		}
		out.Disks = append(out.Disks, d)
	}
	if lib, err := s.Library(ctx); err == nil {
		for _, m := range lib {
			out.Counts[m.Type]++
			// The same titles as Missing in the filter of the library.
			if slices.Contains([]string{StatusWanted, StatusNotFound, StatusSpace}, m.Status) || (m.Status == StatusPartial && m.Monitored) {
				out.Counts["missing"]++
			}
		}
	}
	if pend, err := s.Store.Requests(ctx, "", "pending", 500); err == nil {
		out.Counts["pendingRequests"] = len(pend)
	}
	return out
}
