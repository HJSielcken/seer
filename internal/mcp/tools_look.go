package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/indexer"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

// Tools that only look: what seer has, does and did, and what the services
// around it say.

// titleIn is how tools are told which title.
type titleIn struct {
	MediaID int64  `json:"mediaId,omitempty" jsonschema:"id of a title in the library"`
	Type    string `json:"type,omitempty" jsonschema:"movie or tv, with tmdbId"`
	TMDBID  int64  `json:"tmdbId,omitempty" jsonschema:"TMDB id, with type; for titles that may not be in the library"`
}

func (s *Server) title(ctx context.Context, in titleIn) (store.Media, error) {
	return s.Svc.Title(ctx, in.MediaID, in.Type, in.TMDBID)
}

func named(m store.Media) string {
	if m.Year == 0 {
		return m.Title
	}
	return fmt.Sprintf("%s (%d)", m.Title, m.Year)
}

// limit is how many to give: what was asked, within reason.
func limit(asked, normal, most int) int {
	if asked <= 0 {
		return normal
	}
	return min(asked, most)
}

func (s *Server) lookTools(srv *sdk.Server) {
	type none struct{}
	tool(s, srv, "status", "Status", reads, "How seer is doing: its version, since when it runs, whether TMDB, qBittorrent, Jellyfin and the subtitle service answer, how each indexer did lately, free disk space, and what is broken right now. Shows the person a card.",
		func(ctx context.Context, _ none) (any, error) {
			outages, err := s.Svc.Store.Outages(ctx)
			if err != nil {
				return nil, err
			}
			type outage struct {
				Name   string    `json:"name"`
				Detail string    `json:"detail"`
				Since  time.Time `json:"since"`
			}
			broken := []outage{}
			for _, o := range outages {
				broken = append(broken, outage{o.Name, o.Detail, o.Since})
			}
			slices.SortFunc(broken, func(a, b outage) int { return a.Since.Compare(b.Since) })
			return struct {
				core.SystemStatus
				Outages []outage `json:"outages"`
			}{s.Svc.System(ctx, s.Env.DataDir), broken}, nil
		})

	tool(s, srv, "needs_attention", "What needs attention", reads, "Titles whose downloads failed and that are still missing, problems people reported that are still open, and requests that wait for approval.",
		func(ctx context.Context, _ none) (any, error) {
			failed, err := s.Svc.Attention(ctx)
			if err != nil {
				return nil, err
			}
			problems, err := s.Svc.Store.Problems(ctx, "", "open", 0)
			if err != nil {
				return nil, err
			}
			requests, err := s.requests(ctx, store.RequestPending, 50)
			return map[string]any{"failed": failed, "problems": problems, "requests": requests}, err
		})

	type logsIn struct {
		Level   string `json:"level,omitempty" jsonschema:"problems for only warnings and errors; everything otherwise"`
		Text    string `json:"text,omitempty" jsonschema:"only lines with this in them, whatever the case"`
		Minutes int    `json:"minutes,omitempty" jsonschema:"only of the last so many minutes"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many lines, 100 by default, at most 500"`
	}
	tool(s, srv, "logs", "Logs", reads, "What seer logged, newest first. It keeps the last 5000 lines since it started.",
		func(ctx context.Context, in logsIn) (any, error) {
			buf := s.Svc.Logs
			if buf == nil {
				return nil, errors.New("seer keeps no logs here")
			}
			problems := in.Level != "" && !slices.Contains([]string{"all", "info", "debug"}, strings.ToLower(in.Level))
			all := buf.Lines(problems)
			lines, matches := []string{}, 0
			for _, l := range all {
				if in.Minutes > 0 && time.Since(l.Time) > time.Duration(in.Minutes)*time.Minute {
					break
				}
				line := strings.TrimSpace(fmt.Sprintf("%s %s %s %s", l.Time.UTC().Format("2006-01-02 15:04:05"), l.Level, l.Message, l.Attrs))
				if !strings.Contains(strings.ToLower(line), strings.ToLower(in.Text)) {
					continue
				}
				if matches++; len(lines) < limit(in.Limit, 100, 500) {
					lines = append(lines, line)
				}
			}
			return map[string]any{"lines": lines, "matches": matches, "kept": len(all)}, nil
		})

	tool(s, srv, "get_title", "Look at a title", reads, "All about one title: its state, files (and whether they are really on the disk), seasons, downloads, requests, release dates, and the names by which seer recognises its releases. Works for titles that aren't in the library too, with less. Shows the person a card.",
		func(ctx context.Context, in titleIn) (any, error) {
			m, err := s.title(ctx, in)
			if err != nil {
				return nil, err
			}
			return s.describe(ctx, m)
		})

	type speedIn struct {
		Hours   int    `json:"hours,omitempty" jsonschema:"only the last so many hours; all since seer started when left out"`
		Text    string `json:"text,omitempty" jsonschema:"only searches for this title"`
		Slowest bool   `json:"slowest,omitempty" jsonschema:"list the slowest searches instead of the newest"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many searches to list, 10 by default, at most 100"`
	}
	tool(s, srv, "search_performance", "Search performance", reads, "How fast searching on the indexers is, from the last 1000 searches since seer started, also its own automatic ones: per indexer the median, the 90th percentile and the slowest in seconds, how many failed or found nothing, the time spent in FlareSolverr, and how often it held up the rest. Then the single searches with what each indexer took. Shows the person a card. To time one search now, use search_downloads.",
		func(_ context.Context, in speedIn) (any, error) {
			since := time.Time{}
			if in.Hours > 0 {
				since = time.Now().Add(-time.Duration(in.Hours) * time.Hour)
			}
			all := s.Svc.Searches(since, in.Text)
			speeds := core.Speeds(all)
			if in.Slowest {
				slices.SortStableFunc(all, func(a, b core.PastSearch) int { return cmp.Compare(b.Seconds, a.Seconds) })
			}
			return map[string]any{"total": len(all), "indexers": speeds, "searches": all[:min(len(all), limit(in.Limit, 10, 100))], "slowest": in.Slowest}, nil
		})

	type historyIn struct {
		MediaID int64    `json:"mediaId,omitempty" jsonschema:"only of this title"`
		Kinds   []string `json:"kinds,omitempty" jsonschema:"only these, of requested, approved, declined, withdrawn, grabbed (download started), imported, upgraded, subtitle, failed, cancelled, removed (the torrent is gone), deleted (files or title), moved (a file went to another title), waiting (for disk space), broken, solved, problem, answered"`
		Limit   int      `json:"limit,omitempty" jsonschema:"30 by default, at most 200"`
		Offset  int      `json:"offset,omitempty" jsonschema:"skip this many"`
	}
	tool(s, srv, "history", "History", reads, "What seer did, newest first: requests, releases it picked (from which site, with which score), imports, failures with the reason, subtitles, and files that were replaced, moved or deleted. Shows the person a timeline.",
		func(ctx context.Context, in historyIn) (any, error) {
			lines, err := s.Svc.History(ctx, true, in.MediaID, limit(in.Limit, 30, 200), max(in.Offset, 0), in.Kinds...)
			out := make([]historyOut, len(lines))
			for i, l := range lines {
				out[i] = historyOut{At: l.At, Kind: l.Kind, MediaID: l.MediaID, Title: l.Title, PosterPath: l.PosterPath, Detail: l.Detail, Release: l.Release}
				if d := l.Download; d != nil {
					out[i].Download = &historyDownload{d.ID, d.Status, d.Indexer, d.Score, d.Size, d.Error, d.InfoHash, d.Files, d.Blocked}
				}
			}
			return map[string]any{"history": out, "mediaId": in.MediaID, "offset": max(in.Offset, 0)}, err
		})

	type downloadsIn struct {
		MediaID int64    `json:"mediaId,omitempty" jsonschema:"only of this title"`
		Status  []string `json:"status,omitempty" jsonschema:"queued, downloading, completed (being imported), imported, failed or removed; without it those that are busy, or all of a title"`
		IDs     []int64  `json:"ids,omitempty" jsonschema:"only these downloads"`
		Limit   int      `json:"limit,omitempty" jsonschema:"30 by default, at most 100"`
	}
	tool(s, srv, "downloads", "Downloads", reads, "seer's downloads, with the site each release came from, its score, and how qBittorrent is doing with it. Shows the person a card that keeps itself up to date, so don't type the progress out.",
		func(ctx context.Context, in downloadsIn) (any, error) {
			status := in.Status
			if len(status) == 0 && in.MediaID == 0 && len(in.IDs) == 0 {
				status = activeDownloads
			}
			dls, err := s.Svc.Store.Downloads(ctx, in.MediaID, status...)
			if err != nil {
				return nil, err
			}
			if len(in.IDs) > 0 {
				dls = slices.DeleteFunc(dls, func(d store.Download) bool { return !slices.Contains(in.IDs, d.ID) })
			}
			return s.downloadList(ctx, dls, limit(in.Limit, 30, 100)), nil
		})

	type torrentsIn struct {
		Text     string `json:"text,omitempty" jsonschema:"only torrents with this in their name"`
		Category string `json:"category,omitempty" jsonschema:"only this category of qBittorrent"`
		Limit    int    `json:"limit,omitempty" jsonschema:"30 by default, at most 200"`
	}
	tool(s, srv, "torrents", "Torrents in qBittorrent", reads, "What is in qBittorrent, also what seer didn't add: state, speed, seeders, ratio, category and paths. Newest first. Shows the person a list.",
		func(ctx context.Context, in torrentsIn) (any, error) {
			ts, err := s.Svc.Torrent().Torrents(ctx, in.Category)
			if err != nil {
				return nil, err
			}
			ts = slices.DeleteFunc(ts, func(t qbit.Torrent) bool {
				return !strings.Contains(strings.ToLower(t.Name), strings.ToLower(in.Text))
			})
			slices.SortFunc(ts, func(a, b qbit.Torrent) int { return int(b.AddedOn - a.AddedOn) })
			return map[string]any{"total": len(ts), "torrents": append([]qbit.Torrent{}, ts[:min(len(ts), limit(in.Limit, 30, 200))]...)}, nil
		})

	type filesIn struct {
		DownloadID int64  `json:"downloadId,omitempty" jsonschema:"id of one of seer's downloads"`
		Hash       string `json:"hash,omitempty" jsonschema:"or the hash of a torrent"`
	}
	tool(s, srv, "torrent_files", "Files in a torrent", reads, "The files inside a torrent in qBittorrent: size, progress, whether it is skipped, and what seer makes of each (video, sample, subtitle, blocked, which episodes, and ready when it is in the library while the rest downloads).",
		func(ctx context.Context, in filesIn) (any, error) {
			d := store.Download{InfoHash: strings.ToLower(in.Hash)}
			if in.DownloadID > 0 {
				var err error
				if d, err = s.Svc.Store.Download(ctx, in.DownloadID); err != nil {
					return nil, err
				}
			} else if !torrentHash.MatchString(d.InfoHash) {
				return nil, errors.New("give a downloadId or the hash of a torrent")
			}
			files, err := s.Svc.DownloadFiles(ctx, d)
			return map[string]any{"total": len(files), "files": files[:min(len(files), 300)]}, err
		})

	type requestsIn struct {
		Status string `json:"status,omitempty" jsonschema:"pending, approved or declined"`
		Limit  int    `json:"limit,omitempty" jsonschema:"30 by default, at most 200"`
	}
	tool(s, srv, "requests", "Requests", reads, "Who asked for what, newest first.", func(ctx context.Context, in requestsIn) (any, error) {
		list, err := s.requests(ctx, in.Status, limit(in.Limit, 30, 200))
		return map[string]any{"requests": list}, err
	})

	type blockedIn struct {
		Text string `json:"text,omitempty" jsonschema:"only with this in the name"`
	}
	tool(s, srv, "blocked_releases", "Blocked releases", reads, "Releases seer won't download again, and why.", func(ctx context.Context, in blockedIn) (any, error) {
		list, err := s.Svc.Store.BlockedReleases(ctx)
		list = slices.DeleteFunc(list, func(b store.BlockedRelease) bool {
			return !strings.Contains(strings.ToLower(b.Title+" "+b.MediaTitle), strings.ToLower(in.Text))
		})
		return map[string]any{"total": len(list), "blocked": append([]store.BlockedRelease{}, list[:min(len(list), 100)]...)}, err
	})

	type judgeIn struct {
		titleIn
		Name    string  `json:"name" jsonschema:"the name of the release"`
		SizeGB  float64 `json:"sizeGb,omitempty" jsonschema:"its size, to check that too"`
		Seeders int     `json:"seeders,omitempty" jsonschema:"how many people share it; 10 when left out"`
		Season  int     `json:"season,omitempty"`
		Episode int     `json:"episode,omitempty"`
	}
	tool(s, srv, "judge_release", "Judge a release", reads, "Explains a release name: what seer reads in it, and which titles in the library it could be of. With a title it also tells the score, or why seer would reject it for that one.",
		func(ctx context.Context, in judgeIn) (any, error) {
			if strings.TrimSpace(in.Name) == "" {
				return nil, errors.New("give the name of a release")
			}
			if in.Seeders == 0 {
				in.Seeders = 10
			}
			r := release.Release{Title: in.Name, Size: int64(in.SizeGB * 1e9), Seeders: in.Seeders, Indexer: "judge"}
			fits, err := s.Svc.TitlesFor(ctx, r)
			if err != nil {
				return nil, err
			}
			could := []map[string]any{}
			for _, m := range fits[:min(len(fits), 20)] {
				could = append(could, map[string]any{"mediaId": m.ID, "type": m.Type, "title": named(m)})
			}
			out := map[string]any{"reads": release.Parse(in.Name), "couldBe": could}
			if in.MediaID > 0 || in.TMDBID > 0 {
				m, err := s.title(ctx, in.titleIn)
				if err != nil {
					return nil, err
				}
				sc := s.Svc.Judge(ctx, m, r, in.Season, in.Episode)
				own, other := s.Svc.MatchTitles(ctx, m)
				out["for"] = map[string]any{"title": named(m), "accepted": sc.Accepted(), "rejected": sc.Rejected, "score": sc.Score, "mbPerHour": sc.PerHour, "matches": own, "alsoMatches": other}
			}
			return out, nil
		})

	type jellyfinIn struct {
		MediaID int64  `json:"mediaId,omitempty" jsonschema:"id of a title in the library"`
		Type    string `json:"type,omitempty" jsonschema:"movie or tv; required with tmdbId, optional with name (both when left out)"`
		TMDBID  int64  `json:"tmdbId,omitempty" jsonschema:"TMDB id, with type; for titles that may not be in the library"`
		Name    string `json:"name,omitempty" jsonschema:"look for this name instead"`
		Season  int    `json:"season,omitempty" jsonschema:"only this season of a series; with a name and no type it finds series only"`
	}
	tool(s, srv, "jellyfin_files", "Files in Jellyfin", reads, "Which files Jellyfin has for a title, found by its TMDB id and by its name, which can differ. For each: whether it is a movie or a series (tv), and per file the path in Jellyfin and in seer, whether seer can reach it on the disk, and under which title seer has it.",
		func(ctx context.Context, in jellyfinIn) (any, error) {
			typ, id, name := in.Type, in.TMDBID, in.Name
			if in.MediaID > 0 || in.TMDBID > 0 {
				m, err := s.title(ctx, titleIn{MediaID: in.MediaID, Type: in.Type, TMDBID: in.TMDBID})
				if err != nil {
					return nil, err
				}
				typ, id = m.Type, m.TMDBID
				if name == "" {
					name = m.Title
				}
			} else if err := validType(typ); err != nil {
				return nil, err
			}
			if name == "" {
				return nil, errors.New("give a title or a name")
			}
			list, err := s.Svc.InspectJellyfin(ctx, typ, id, name, in.Season)
			return map[string]any{"found": list}, err
		})

	type diskIn struct {
		Path string `json:"path,omitempty" jsonschema:"a folder or file; leave out to see which folders there are"`
	}
	tool(s, srv, "look_on_disk", "Look on the disk", reads, "Lists a folder in the library or download folders, as seer sees them, with sizes and how many names a file has (2 or more is a hardlink).",
		func(ctx context.Context, in diskIn) (any, error) {
			roots, entries, err := s.Svc.LookOnDisk(ctx, in.Path)
			if err != nil {
				return nil, err
			}
			if in.Path == "" {
				return map[string]any{"folders": roots}, nil
			}
			return map[string]any{"path": in.Path, "total": len(entries), "entries": entries[:min(len(entries), 500)]}, nil
		})

	type tmdbIn struct {
		Path  string            `json:"path" jsonschema:"path after /3, such as /movie/550/release_dates, /tv/1396/season/1 or /search/movie"`
		Query map[string]string `json:"query,omitempty" jsonschema:"such as query, page, language, region or append_to_response"`
	}
	tool(s, srv, "tmdb_get", "Ask TMDB", reads, "TMDB's own answer to any GET of its API (version 3), for what the other tools leave out: alternative titles, release dates per country, translations, credits, external ids, people, collections, /discover with filters.",
		func(ctx context.Context, in tmdbIn) (any, error) {
			first, _, _ := strings.Cut(strings.TrimPrefix(in.Path, "/"), "/")
			if !tmdbPath.MatchString(in.Path) || !slices.Contains(tmdbParts, first) {
				return nil, fmt.Errorf("the path has to look like /movie/550, and start with one of: %s", strings.Join(tmdbParts, ", "))
			}
			q := url.Values{}
			for k, v := range in.Query {
				if k != "api_key" && k != "session_id" {
					q.Set(k, v)
				}
			}
			return s.Svc.TMDB().Raw(ctx, in.Path, q)
		})

	tool(s, srv, "settings", "Settings", reads, "seer's settings, without passwords, keys and tokens (it tells whether those are set).", func(context.Context, none) (any, error) {
		return maskedSettings(s.Svc.Settings())
	})

	type testIn struct {
		Service string `json:"service" jsonschema:"tmdb, qbittorrent, library, jellyfin, indexers or subtitles"`
	}
	tool(s, srv, "test_service", "Test a service", tests, "Runs the checks behind the Test button of a part of the settings, step by step. That of the library makes a small file in the folders for a moment, to see whether hardlinks work.",
		func(ctx context.Context, in testIn) (any, error) {
			steps, err := s.Svc.Diagnose(ctx, in.Service)
			return map[string]any{"steps": steps}, err
		})

	type searchIn struct {
		titleIn
		Season   int    `json:"season,omitempty" jsonschema:"of a series; without an episode it looks for the whole season"`
		Episode  int    `json:"episode,omitempty"`
		Text     string `json:"text,omitempty" jsonschema:"search for this instead of the title"`
		AltTitle string `json:"altTitle,omitempty" jsonschema:"search by one of its other titles"`
		Indexer  string `json:"indexer,omitempty" jsonschema:"only this indexer, by its name in status"`
		Limit    int    `json:"limit,omitempty" jsonschema:"how many releases, 15 by default, at most 60"`
	}
	tool(s, srv, "search_downloads", "Search downloads", reads, "Searches all indexers for releases of a movie, a season or an episode, right now. Gives the best first with their score, or why seer rejects them, and per indexer what it was asked, how many it had, how long it took (also in FlareSolverr) and what went wrong. Starts nothing: that is start_download, with the ref of a release. Can take a minute. Shows the person a list to pick from.",
		func(ctx context.Context, in searchIn) (any, error) {
			m, err := s.title(ctx, in.titleIn)
			if err != nil {
				return nil, err
			}
			if m.Type == "tv" && in.Season == 0 {
				return nil, errors.New("say which season, and maybe which episode")
			}
			if m.Type != "tv" {
				in.Season, in.Episode = 0, 0
			}
			each, found := s.Svc.InspectSearch(ctx, m, core.ReleaseSearch{Season: in.Season, Episode: in.Episode, Text: in.Text, AltTitle: in.AltTitle, Indexer: in.Indexer})
			if len(each) == 0 {
				return nil, errors.New("no indexer is on for this")
			}
			own, other := s.Svc.MatchTitles(ctx, m)
			why := map[string]int{}
			accepted := 0
			for _, r := range found {
				if r.Accepted() {
					accepted++
				}
				for _, reason := range r.Rejected {
					why[reason]++
				}
			}
			releases := []releaseOut{}
			for _, r := range found[:min(len(found), limit(in.Limit, 15, 60))] {
				o := outOf(r)
				o.Ref = s.found.keep(pick{release: r.Release, typ: m.Type, tmdbID: m.TMDBID, season: in.Season, episode: in.Episode})
				releases = append(releases, o)
			}
			files := 0
			if m.ID > 0 {
				if now, err := s.Svc.CurrentFiles(ctx, m, in.Season, in.Episode); err == nil {
					files = len(now)
				}
			}
			return map[string]any{"title": s.card(ctx, m), "season": in.Season, "episode": in.Episode, "indexers": indexersOut(each), "total": len(found), "accepted": accepted,
				"whyRejected": why, "releases": releases, "filesNow": files, "matches": own, "alsoMatches": other}, nil
		})
}

var (
	activeDownloads = []string{store.DownloadQueued, store.DownloadDownloading, store.DownloadCompleted}
	torrentHash     = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	tmdbPath        = regexp.MustCompile(`^(/[a-z0-9_-]+)+$`)
	tmdbParts       = []string{"movie", "tv", "search", "find", "person", "collection", "discover", "trending", "genre", "configuration", "certification",
		"watch", "network", "company", "keyword", "credit", "review"}
)

// ---------------------------------------------------------------- answers

type historyOut struct {
	At         time.Time            `json:"at"`
	Kind       string               `json:"kind"`
	MediaID    int64                `json:"mediaId,omitempty"`
	Title      string               `json:"title"`
	PosterPath string               `json:"posterPath,omitempty"`
	Detail     string               `json:"detail,omitempty"`
	Release    *core.HistoryRelease `json:"release,omitempty"`
	Download   *historyDownload     `json:"download,omitempty"`
}

type historyDownload struct {
	ID       int64              `json:"id"`
	Status   string             `json:"status"`
	Indexer  string             `json:"indexer"`
	Score    int                `json:"score"`
	Size     int64              `json:"size"`
	Error    string             `json:"error,omitempty"`
	InfoHash string             `json:"infoHash"`
	Files    []core.HistoryFile `json:"files,omitempty"` // those still in the library
	Blocked  bool               `json:"blocked,omitempty"`
}

type fileOut struct {
	ID         int64             `json:"id"`
	Season     *int              `json:"season,omitempty"`
	Episode    *int              `json:"episode,omitempty"`
	Path       string            `json:"path"`
	OnDisk     bool              `json:"onDisk"`
	Size       int64             `json:"size"`
	Release    string            `json:"release,omitempty"`
	Resolution string            `json:"resolution,omitempty"`
	Subtitles  map[string]string `json:"subtitles,omitempty"`
	AddedAt    time.Time         `json:"addedAt"`
	Found      bool              `json:"onlyKnownFromJellyfin,omitempty"`
}

type seasonOut struct {
	Season    int   `json:"season"`
	Episodes  int   `json:"episodes"`
	Aired     int   `json:"aired"`
	Files     int   `json:"files"`
	Monitored int   `json:"monitored"`
	Missing   []int `json:"missing,omitempty"` // monitored, aired and not here
	// Quality of its own, best first; without it a season follows the series
	// and an episode the season.
	Resolutions []string         `json:"resolutions,omitempty"`
	Episode     map[int][]string `json:"episodeResolutions,omitempty"`
}

// describe is what get_title tells.
func (s *Server) describe(ctx context.Context, m store.Media) (any, error) {
	own, other := s.Svc.MatchTitles(ctx, m)
	out := map[string]any{"title": s.card(ctx, m), "imdbId": m.IMDBID, "originalTitle": m.OriginalTitle, "originalLanguage": m.OriginalLanguage,
		"releaseDate": m.ReleaseDate, "runtime": m.Runtime, "backdropPath": m.BackdropPath, "matches": own, "alsoMatches": other}
	if m.ID == 0 {
		return out, nil
	}
	sum, err := s.Svc.Summarize(ctx, m)
	if err != nil {
		return nil, err
	}
	files, err := s.Svc.Store.Files(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	dls, err := s.Svc.Store.Downloads(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	requests, err := s.Svc.Store.MediaRequests(ctx, m.ID, "")
	if err != nil {
		return nil, err
	}
	outFiles := []fileOut{}
	for _, f := range files[:min(len(files), 300)] {
		fi, err := os.Stat(f.Path)
		outFiles = append(outFiles, fileOut{f.ID, f.Season, f.Episode, f.Path, err == nil && fi.Mode().IsRegular(), f.Size, f.Release, f.Resolution, f.Subtitles, f.AddedAt, f.Found})
	}
	out["links"], out["monitored"], out["addedAt"], out["lastSearchAt"] = sum.Links, m.Monitored, m.AddedAt, m.LastSearchAt
	out["search"] = s.Svc.MissingSearch(m.ID)
	out["upgrades"] = cmp.Or(m.Upgrades, "as in Settings")
	out["resolutions"], out["files"], out["downloads"], out["requests"] = m.Resolutions, outFiles, s.downloadList(ctx, dls, 20).Downloads, requests
	if m.Type == "movie" {
		out["releaseDates"] = s.Svc.ReleaseDates(ctx, m)
		return out, nil
	}
	eps, err := s.Svc.Store.Episodes(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	quality, err := s.Svc.Store.SeasonResolutions(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	today := time.Now().UTC().Format("2006-01-02")
	seasons := []seasonOut{}
	for _, e := range eps {
		i := slices.IndexFunc(seasons, func(o seasonOut) bool { return o.Season == e.Season })
		if i < 0 {
			i, seasons = len(seasons), append(seasons, seasonOut{Season: e.Season, Resolutions: quality[e.Season]})
		}
		o := &seasons[i]
		aired := e.AirDate != "" && e.AirDate <= today
		o.Episodes++
		if len(e.Resolutions) > 0 {
			if o.Episode == nil {
				o.Episode = map[int][]string{}
			}
			o.Episode[e.Episode] = e.Resolutions
		}
		if aired {
			o.Aired++
		}
		if e.HasFile {
			o.Files++
		}
		if e.Monitored {
			o.Monitored++
			if aired && !e.HasFile {
				o.Missing = append(o.Missing, e.Episode)
			}
		}
	}
	out["seasons"], out["newEpisodes"] = seasons, m.NewEpisodes
	return out, nil
}

type downloadOut struct {
	ID         int64     `json:"id"`
	MediaID    int64     `json:"mediaId"`
	Title      string    `json:"title"`
	PosterPath string    `json:"posterPath,omitempty"`
	Season     *int      `json:"season,omitempty"`
	Episodes   []int     `json:"episodes,omitempty"`
	Release    string    `json:"release"`
	Indexer    string    `json:"indexer"`
	Score      int       `json:"score"`
	Resolution string    `json:"resolution,omitempty"`
	Size       int64     `json:"size"`
	Status     string    `json:"status"`
	Progress   float64   `json:"progress"` // 0 to 1
	Error      string    `json:"error,omitempty"`
	Upgrade    bool      `json:"replacesFiles,omitempty"`
	Strikes    int       `json:"stalledChecks,omitempty"`
	AddedAt    time.Time `json:"addedAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Path       string    `json:"path,omitempty"`
	Torrent    *liveOut  `json:"torrent,omitempty"`
}

type liveOut struct {
	State string  `json:"state"`
	Speed int64   `json:"speed"` // bytes a second
	ETA   int64   `json:"eta,omitempty"`
	Seeds int     `json:"seeds"`
	Peers int     `json:"peers"`
	Ratio float64 `json:"ratio"`
}

type downloadsOut struct {
	Total     int           `json:"total"`
	Downloads []downloadOut `json:"downloads"`
	Trouble   string        `json:"trouble,omitempty"`
	Done      string        `json:"done,omitempty"`
}

// noETA is what qBittorrent says when it can't tell.
const noETA = 8640000

func (s *Server) downloadList(ctx context.Context, dls []store.Download, most int) downloadsOut {
	out := downloadsOut{Total: len(dls), Downloads: []downloadOut{}}
	media := map[int64]store.Media{}
	busy := false
	for _, d := range dls[:min(len(dls), most)] {
		m, ok := media[d.MediaID]
		if !ok {
			m, _ = s.Svc.Store.Media(ctx, d.MediaID)
			media[d.MediaID] = m
		}
		path := d.ContentPath
		if path == "" {
			path = d.SavePath
		}
		busy = busy || slices.Contains(activeDownloads, d.Status)
		out.Downloads = append(out.Downloads, downloadOut{d.ID, d.MediaID, named(m), m.PosterPath, d.Season, d.Episodes, d.Title, d.Indexer, d.Score, d.Resolution, d.Size,
			d.Status, d.Progress, d.Error, d.Upgrade, d.Strikes, d.AddedAt, d.UpdatedAt, path, nil})
	}
	if !busy {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ts, err := s.Svc.Torrent().Torrents(ctx, "")
	if err != nil {
		out.Trouble = "qBittorrent: " + err.Error()
		return out
	}
	live := qbit.Index(ts)
	for i := range out.Downloads {
		o := &out.Downloads[i]
		t, ok := live[dls[i].InfoHash]
		if !ok || !slices.Contains(activeDownloads, o.Status) {
			continue
		}
		o.Progress = t.Progress
		o.Torrent = &liveOut{t.State, t.DLSpeed, t.ETA, t.NumSeeds, t.NumLeechs, t.Ratio}
		if t.ETA >= noETA {
			o.Torrent.ETA = 0
		}
	}
	return out
}

func (s *Server) requests(ctx context.Context, status string, most int) ([]map[string]any, error) {
	list, err := s.Svc.Store.Requests(ctx, "", status, most)
	out := []map[string]any{}
	for _, r := range list {
		m := store.Media{}
		if r.Removed != nil {
			m = *r.Removed
		} else {
			m, _ = s.Svc.Store.Media(ctx, r.MediaID)
		}
		out = append(out, map[string]any{"id": r.ID, "mediaId": r.MediaID, "title": named(m), "type": m.Type, "seasons": r.Seasons, "monitor": r.Monitor, "by": r.RequestedBy,
			"status": r.Status, "decidedBy": r.DecidedBy, "reason": r.Reason, "at": r.CreatedAt, "nowRemoved": r.Removed != nil})
	}
	return out, err
}

type releaseOut struct {
	Ref        string       `json:"ref"`
	Name       string       `json:"name"`
	Indexer    string       `json:"indexer"`
	Also       []string     `json:"also,omitempty"`
	Size       int64        `json:"size"`
	Seeders    int          `json:"seeders"`
	Score      int          `json:"score"`
	Rejected   []string     `json:"rejected,omitempty"`
	MBPerHour  int          `json:"mbPerHour,omitempty"`
	Resolution string       `json:"resolution,omitempty"`
	Page       string       `json:"page,omitempty"`
	Reads      release.Info `json:"reads"`
}

func outOf(r release.Scored) releaseOut {
	o := releaseOut{Name: r.Title, Indexer: r.Indexer, Size: r.Size, Seeders: r.Seeders, Score: r.Score, Rejected: r.Rejected, MBPerHour: r.PerHour,
		Resolution: r.Info.Resolution, Page: r.InfoURL, Reads: r.Info}
	for _, a := range r.Also {
		o.Also = append(o.Also, a.Indexer)
	}
	return o
}

type indexerOut struct {
	Name    string     `json:"name"`
	Found   int        `json:"found"`
	Seconds float64    `json:"seconds"`
	Queries []queryOut `json:"queries"`
	Error   string     `json:"error,omitempty"`
}

type queryOut struct {
	Asked        string     `json:"asked"`
	Found        int        `json:"found"`
	Seconds      float64    `json:"seconds"`
	FlareSolverr []solveOut `json:"flareSolverr,omitempty"`
	Error        string     `json:"error,omitempty"`
}

type solveOut struct {
	Page    string  `json:"page"`
	Seconds float64 `json:"seconds"`
	Error   string  `json:"error,omitempty"`
}

func seconds(d time.Duration) float64 {
	return float64(d.Round(100*time.Millisecond).Milliseconds()) / 1000
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func asked(q indexer.Query) string {
	if q.Text != "" {
		return q.Text
	}
	parts := []string{q.Title}
	if q.Year > 0 {
		parts = append(parts, fmt.Sprint(q.Year))
	}
	if q.Season > 0 {
		parts = append(parts, fmt.Sprintf("season %d", q.Season))
	}
	if q.Episode > 0 {
		parts = append(parts, fmt.Sprintf("episode %d", q.Episode))
	}
	if q.IMDBID != "" {
		parts = append(parts, q.IMDBID)
	}
	return strings.Join(parts, ", ")
}

func indexersOut(each []core.IndexerSearch) []indexerOut {
	out := []indexerOut{}
	for _, e := range each {
		i := slices.IndexFunc(out, func(o indexerOut) bool { return o.Name == e.Indexer })
		if i < 0 {
			i, out = len(out), append(out, indexerOut{Name: e.Indexer})
		}
		q := queryOut{Asked: asked(e.Query), Found: len(e.Releases), Seconds: seconds(e.Took), Error: errText(e.Err)}
		for _, sv := range e.Solves {
			q.FlareSolverr = append(q.FlareSolverr, solveOut{sv.URL, seconds(sv.Took), errText(sv.Err)})
		}
		o := &out[i]
		o.Queries = append(o.Queries, q)
		o.Found += q.Found
		o.Seconds = max(o.Seconds, q.Seconds) // they ran next to each other
		if q.Error != "" {
			o.Error = q.Error
		}
	}
	return out
}

var secretName = regexp.MustCompile(`(?i)key$|password|token|secret`)

// maskedSettings are the settings as JSON, with only whether a secret is set.
func maskedSettings(st any) (any, error) {
	b, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	var walk func(v any, webhook bool)
	walk = func(v any, webhook bool) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x, webhook)
			}
		case map[string]any:
			for k, x := range v {
				text, isText := x.(string)
				switch {
				case isText && text != "" && secretName.MatchString(k):
					v[k] = "[set]"
				case isText && webhook && k == "url":
					if u, err := url.Parse(text); err == nil && u.Host != "" {
						v[k] = u.Host
					} else {
						v[k] = "[set]"
					}
				default:
					walk(x, webhook || k == "webhooks")
				}
			}
		}
	}
	walk(out, false)
	return out, nil
}
