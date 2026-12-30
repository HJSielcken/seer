package core

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/stream"
)

// StreamRelease is a release that somebody can watch while it comes in.
type StreamRelease struct {
	// ID is what to ask for it with. Its addresses stay here: who may stream can't
	// have seer open others.
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Indexer  string          `json:"indexer"`
	InfoURL  string          `json:"infoUrl,omitempty"`
	Also     []release.Place `json:"also,omitempty"`
	Seeders  int             `json:"seeders"`
	Size     int64           `json:"size"`     // of the torrent
	FileSize int64           `json:"fileSize"` // about, of what is watched, 0 when not known
	Pack     bool            `json:"pack"`     // it has other episodes too
	Info     release.Info    `json:"info"`
	// Few is true when so few people have it that the video may stop at times.
	Few bool `json:"few"`

	score int
}

// StreamState is what a search for something to stream has found so far.
type StreamState struct {
	Releases []StreamRelease `json:"releases"`
	Errors   []string        `json:"errors"`
	Sites    int             `json:"sites"`
	Waiting  []string        `json:"waiting"`
}

// streamables remembers what the searches found, for when somebody picks it.
type streamables struct {
	mu   sync.Mutex
	list map[string]streamable
}

type streamable struct {
	r     release.Release
	title stream.Title
	at    time.Time
}

const keepStreamable = 6 * time.Hour

func (l *streamables) add(id string, x streamable) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.list == nil {
		l.list = map[string]streamable{}
	}
	for k, o := range l.list {
		if x.at.Sub(o.at) > keepStreamable {
			delete(l.list, k)
		}
	}
	l.list[id] = x
}

func (l *streamables) get(id string) (streamable, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, ok := l.list[id]
	return x, ok
}

// streamID is the same each time the release is found for the same episode.
func streamID(r release.Release, t stream.Title) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %s %s %s %d %d %d", strings.ToLower(r.InfoHash), r.Indexer, r.Title, t.Type, t.TMDBID, t.Season, t.Episode))
	return hex.EncodeToString(sum[:12])
}

// SearchStreams finds what can be streamed of a movie or an episode, the best
// first. m may be a title that isn't in the library. For an episode it also looks
// for whole seasons, as seer can fetch one file of those. on gets the state each
// time an indexer is done, as with ManualSearch.
func (s *Service) SearchStreams(ctx context.Context, m store.Media, season, episode int, on func(StreamState)) error {
	if m.Type == "tv" && episode <= 0 {
		return badInput("choose an episode")
	}
	m = s.withDetails(ctx, m)
	eps, err := s.episodesOf(ctx, m, season)
	if err != nil {
		return err
	}
	title := titleOf(m, season, episode, eps)
	target := s.target(m, season, episode)
	if m.Type == "tv" {
		target.Runtime = tvRuntime(eps, season, episode)
	}
	p := s.Settings().Profile
	// What isn't good enough to keep can be fine to watch now.
	target.Resolutions = streamResolutions(target, p)
	p.MovieMinHour, p.MovieMaxHour, p.EpisodeMinHour, p.EpisodeMaxHour, p.MinSeeders = 0, 0, 0, 0, max(p.MinSeeders, 1)

	ctx = context.WithoutCancel(ctx)
	queries := []int{episode}
	if m.Type == "tv" {
		queries = append(queries, 0)
	}
	var mu sync.Mutex
	done, waiting := make([][]IndexerSearch, len(queries)), make([][]string, len(queries))
	began := make([]bool, len(queries))
	tell := func() { // mu is held
		if slices.Contains(began, false) {
			return
		}
		rs, errs := together(slices.Concat(done...))
		sites, wait := map[string]bool{}, []string{}
		for _, d := range slices.Concat(done...) {
			sites[d.Indexer] = true
		}
		for _, n := range slices.Concat(waiting...) {
			if !slices.Contains(wait, n) {
				wait = append(wait, n)
			}
			sites[n] = true
		}
		st := StreamState{Releases: s.streamable(ctx, rs, m, target, p, eps, title), Errors: []string{}, Sites: len(sites), Waiting: wait}
		for _, e := range errStrings(errs) {
			if !slices.Contains(st.Errors, e) {
				st.Errors = append(st.Errors, e)
			}
		}
		on(st)
	}
	var wg sync.WaitGroup
	for i, ep := range queries {
		wg.Go(func() {
			s.searchEach(ctx, s.query(m, season, ep), "", func(d []IndexerSearch, w []string) {
				mu.Lock()
				defer mu.Unlock()
				done[i], waiting[i], began[i] = d, w, true
				tell()
			})
			mu.Lock()
			defer mu.Unlock()
			if !began[i] { // no indexers
				began[i] = true
				tell()
			}
		})
	}
	wg.Wait()
	return nil
}

// streamResolutions are those of the settings first, and then the others.
func streamResolutions(t release.Target, p config.Profile) []string {
	out := slices.Clone(t.Resolutions)
	if len(out) == 0 {
		out = slices.Clone(p.Resolutions)
		if t.Type == "tv" {
			out = slices.Clone(p.TVResolutions)
		}
	}
	for _, r := range release.Resolutions {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// episodesOf are the episodes of a series, or of at least the season when it
// isn't in the library.
func (s *Service) episodesOf(ctx context.Context, m store.Media, season int) ([]store.Episode, error) {
	if m.Type != "tv" {
		return nil, nil
	}
	if m.ID > 0 {
		if eps, err := s.Store.Episodes(ctx, m.ID); err != nil || len(eps) > 0 {
			return eps, err
		}
	}
	sn, err := s.TMDB().Season(ctx, m.TMDBID, season)
	if err != nil {
		return nil, err
	}
	out := []store.Episode{}
	for _, e := range sn.Episodes {
		out = append(out, store.Episode{Season: season, Episode: e.EpisodeNumber, Title: e.Name, AirDate: e.AirDate, Runtime: e.Runtime})
	}
	return out, nil
}

func titleOf(m store.Media, season, episode int, eps []store.Episode) stream.Title {
	t := stream.Title{MediaID: m.ID, Type: m.Type, TMDBID: m.TMDBID, Name: m.Title, Poster: m.PosterPath, Backdrop: m.BackdropPath}
	if m.Type == "tv" {
		t.Season, t.Episode, t.Line = season, episode, fmt.Sprintf("S%02dE%02d", season, episode)
		for _, e := range eps {
			if e.Season == season && e.Episode == episode && e.Title != "" {
				t.Line += " " + e.Title
			}
		}
	}
	return t
}

func (s *Service) streamable(ctx context.Context, rs []release.Release, m store.Media, t release.Target, p config.Profile, eps []store.Episode, title stream.Title) []StreamRelease {
	out := []StreamRelease{}
	for _, r := range rs {
		part := r
		if m.Type == "tv" { // it goes by the size of the episode
			part.Size = episodeSize(r, eps)
		}
		sc := s.evaluateBy(ctx, []release.Release{part}, m.ID, t, p)[0]
		if !sc.Accepted() {
			continue
		}
		x := StreamRelease{ID: streamID(r, title), Title: r.Title, Indexer: r.Indexer, InfoURL: r.InfoURL, Also: r.Also, Seeders: r.Seeders,
			Size: r.Size, FileSize: part.Size, Pack: m.Type == "tv" && len(sc.Info.Episodes) == 0, Info: sc.Info, Few: few(r.Seeders, sc.PerHour), score: sc.Score}
		s.streams.add(x.ID, streamable{r, title, s.Now()})
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(a, b StreamRelease) int {
		return cmp.Or(compareBool(a.Few, b.Few), cmp.Compare(b.score, a.score))
	})
	return out
}

// compareBool puts false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// few tells whether so few people have a torrent that watching it may stop. The
// more data a video has, the more it takes. perHour is in MB.
func few(seeders, perHour int) bool {
	return seeders < 3+perHour/1500
}

// episodeSize is about how large an episode in a release is, 0 when nobody knows.
func episodeSize(r release.Release, eps []store.Episode) int64 {
	in := release.Parse(r.Title)
	if n := len(in.Episodes); n > 0 || r.Episode > 0 {
		return r.Size // a double one is one file as a rule
	}
	n := 0
	for _, sn := range in.Seasons {
		has := 0
		for _, e := range eps {
			if e.Season == sn {
				has++
			}
		}
		if has == 0 {
			return 0
		}
		n += has
	}
	if n == 0 {
		return 0
	}
	return r.Size / int64(n)
}

// errNoStream is for a release that seer no longer knows.
var errNoStream = badInput("seer no longer knows this torrent. Search again")

// StreamSource is what the engine needs to stream a release that SearchStreams
// found.
func (s *Service) StreamSource(ctx context.Context, id string) (stream.Source, error) {
	x, ok := s.streams.get(id)
	if !ok {
		return stream.Source{}, errNoStream
	}
	r := x.r
	if r.InfoHash == "" && r.PageURL != "" {
		var err error
		if r, err = s.resolve(ctx, r); err != nil {
			return stream.Source{}, err
		}
	}
	kept, err := json.Marshal(r)
	if err != nil {
		return stream.Source{}, err
	}
	out := stream.Source{ID: id, Kept: kept, Name: r.Title, Magnet: r.Magnet, Title: x.title, Pick: func(l []stream.File) (int, error) { return pickFile(l, r, x.title) }}
	if out.Magnet != "" {
		return out, nil
	}
	if r.TorrentURL != "" {
		var err error
		if out.Torrent, out.Magnet, err = torrentFile(ctx, r.TorrentURL); err == nil {
			return out, nil
		}
		s.Log.Warn("get the torrent file", "release", r.Title, "indexer", r.Indexer, "err", err)
	}
	if r.InfoHash == "" {
		return out, errors.New("this download has no link")
	}
	out.Magnet = "magnet:?xt=urn:btih:" + url.QueryEscape(r.InfoHash) + "&dn=" + url.QueryEscape(r.Title)
	return out, nil
}

// StreamAgain has StreamSource know a release of longer ago, by the ID it gave then.
func (s *Service) StreamAgain(ctx context.Context, id string, t stream.Title, kept []byte) error {
	if _, ok := s.streams.get(id); ok {
		return nil
	}
	var r release.Release
	if err := json.Unmarshal(kept, &r); err != nil {
		return err
	}
	if m, err := s.Store.MediaByTMDB(ctx, t.Type, t.TMDBID); err == nil {
		t.MediaID = m.ID
	} else {
		t.MediaID = 0
	}
	s.streams.add(id, streamable{r, t, s.Now()})
	return nil
}

// NextStream is the episode after the one somebody streamed, with the day it airs. id is
// what the same torrent is known by for that one, "" when it isn't in there. The title is
// empty when there is no next one.
func (s *Service) NextStream(ctx context.Context, t stream.Title, kept []byte) (next stream.Title, airs, id string, err error) {
	if t.Type != "tv" {
		return next, "", "", nil
	}
	m, err := s.Store.MediaByTMDB(ctx, t.Type, t.TMDBID)
	if errors.Is(err, store.ErrNotFound) {
		m, err = store.Media{Type: t.Type, TMDBID: t.TMDBID, Title: t.Name, PosterPath: t.Poster, BackdropPath: t.Backdrop}, nil
	}
	if err != nil {
		return next, "", "", err
	}
	for _, season := range []int{t.Season, t.Season + 1} {
		eps, err := s.episodesOf(ctx, m, season)
		if season > t.Season && err != nil {
			break // there is none after this one
		}
		if err != nil {
			return next, "", "", err
		}
		first := 0
		for _, e := range eps {
			if e.Season == season && (season > t.Season || e.Episode > t.Episode) && (first == 0 || e.Episode < first) {
				first, airs = e.Episode, e.AirDate
			}
		}
		if first > 0 {
			next = titleOf(m, season, first, eps)
			break
		}
	}
	if next.TMDBID == 0 || airs == "" {
		return stream.Title{}, "", "", nil
	}
	var r release.Release
	if json.Unmarshal(kept, &r) == nil && r.Episode == 0 {
		in := release.Parse(r.Title)
		if slices.Contains(in.Seasons, next.Season) && (len(in.Episodes) == 0 || slices.Contains(in.Episodes, next.Episode)) {
			id = streamID(r, next)
		}
	}
	return next, airs, id, nil
}

// TorrentLimits are the speed limits that qBittorrent keeps to now, in bytes a second. 0
// is none.
func (s *Service) TorrentLimits(ctx context.Context) (down, up int64, err error) {
	qb, ok := s.Torrent().(interface {
		Transfer(ctx context.Context) (qbit.TransferInfo, error)
	})
	if !ok || s.Settings().QBittorrent.URL == "" {
		return 0, 0, nil
	}
	t, err := qb.Transfer(ctx)
	return t.DLLimit, t.UPLimit, err
}

// torrentFile gets a torrent file. Some indexers lead to a magnet instead.
func torrentFile(ctx context.Context, address string) (file []byte, magnet string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", errors.New("the address of the torrent file is wrong")
	}
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme == "magnet" || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		var u *url.Error // which has the address, with its key
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, "", err
	}
	defer resp.Body.Close()
	if to := resp.Header.Get("Location"); strings.HasPrefix(to, "magnet:") {
		return nil, to, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", errors.New("the indexer answered " + resp.Status)
	}
	const most = 20 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err == nil && len(b) > most {
		err = errors.New("the torrent file is too large")
	}
	return b, "", err
}

// pickFile finds the video of a title among the files of a torrent.
func pickFile(l []stream.File, r release.Release, t stream.Title) (int, error) {
	best, videos, last := -1, 0, -1
	for i, f := range l {
		if !isVideo(f.Path, f.Size) {
			continue
		}
		videos, last = videos+1, i
		if t.Type == "tv" && !isEpisode(f.Path, t.Season, t.Episode) {
			continue
		}
		if best < 0 || f.Size > l[best].Size {
			best = i
		}
	}
	switch {
	case best >= 0:
		return best, nil
	case videos == 0:
		return -1, stream.ErrNoVideo
	case videos == 1 && (r.Episode > 0 || len(release.Parse(r.Title).Episodes) > 0):
		return last, nil // the name of the torrent says which episode it is
	}
	return -1, stream.ErrNoPart
}

// isEpisode tells whether a file is an episode, going by its name, and for the
// season by its folder.
func isEpisode(path string, season, episode int) bool {
	folder, name := "", path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		folder, name = path[:i], path[i+1:]
	}
	in := release.Parse(trimExt(name))
	seasons := in.Seasons
	if len(seasons) == 0 {
		for part := range strings.SplitSeq(folder, "/") {
			if found := release.Parse(part).Seasons; len(found) == 1 {
				seasons = found
			}
		}
	}
	return slices.Contains(in.Episodes, episode) && slices.Contains(seasons, season)
}
