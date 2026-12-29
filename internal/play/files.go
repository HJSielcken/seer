package play

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/HJSielcken/seer/internal/jellyfin"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Jellyfin needs a while to see a subtitle that was just downloaded or cleaned.
// seer knows its own files, so it adds those Jellyfin doesn't list yet and
// leaves out those that are gone.

// Files is what seer knows about the files that play (core.Service).
type Files interface {
	// Gone tells whether files that Jellyfin still lists were deleted.
	Gone(jellyfinPaths []string) bool
	PlayingFile(ctx context.Context, mediaID int64, jellyfinPath string) (int64, bool)
	PlayingSubtitles(ctx context.Context, file int64) ([]subs.Playing, error)
	PlayingText(ctx context.Context, file int64, key string) ([]subs.Cue, error)
}

// ownFrom is where the numbers of subtitles that Jellyfin doesn't list start.
const ownFrom = 1000

// ownIndex numbers a file by its name, so it is the same in the next playback.
func ownIndex(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return ownFrom + int(h.Sum32()%1_000_000)
}

// isFile tells whether it is a file next to the video that seer knows.
func (t Track) isFile() bool { return t.Key != "" && !strings.HasPrefix(t.Key, "track:") }

// byRequest finds the subtitle a screen asks for. Jellyfin may list by now what
// was seer's own in the playback before.
func byRequest(l []Track, index int) (Track, bool) {
	if t, ok := byIndex(l, index); ok || index < ownFrom {
		return t, ok
	}
	i := slices.IndexFunc(l, func(t Track) bool { return t.isFile() && ownIndex(t.Key) == index })
	if i < 0 {
		return Track{}, false
	}
	return l[i], true
}

// withFiles ties the subtitles Jellyfin lists to what seer knows of the file.
func (p *Player) withFiles(ctx context.Context, s *session, src jellyfin.Source, list []Track) []Track {
	if p.Files == nil || src.Path == "" {
		return list
	}
	id, ok := p.Files.PlayingFile(ctx, s.MediaID, src.Path)
	if !ok {
		return list
	}
	found, err := p.Files.PlayingSubtitles(ctx, id)
	if err != nil {
		p.Log.Warn("list the subtitles of what plays", "title", s.Title, "err", err)
		return list
	}
	s.File = id
	// Windows has other slashes, and path only knows these.
	slashes := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
	video := slashes(src.Path)
	name := strings.TrimSuffix(path.Base(video), path.Ext(video))
	inside := slices.DeleteFunc(slices.Clone(found), func(f subs.Playing) bool { return !f.Embedded })
	var tracks []int // in list
	for _, x := range src.Streams {
		i := slices.IndexFunc(list, func(t Track) bool { return t.Index == x.Index })
		if x.Type != "Subtitle" || i < 0 {
			continue
		}
		if !x.External {
			tracks = append(tracks, i)
		} else if at := slashes(x.Path); path.Dir(at) == path.Dir(video) && strings.EqualFold(path.Ext(at), ".srt") && strings.HasPrefix(path.Base(at), name+".") {
			list[i].Key = path.Base(at)
		}
	}
	// Both list the tracks in the order of the file.
	if len(tracks) == len(inside) {
		for n, i := range tracks {
			list[i].Key = inside[n].Key
		}
	}
	return merge(list, found)
}

// merge brings a list of subtitles up to date with the files there are now.
func merge(list []Track, found []subs.Playing) []Track {
	var own, rest []Track
	listed := map[string]bool{}
	for _, t := range list {
		i := slices.IndexFunc(found, func(f subs.Playing) bool { return f.Key == t.Key })
		if i < 0 && t.isFile() || t.Index >= ownFrom {
			continue // it is gone, or made again below
		}
		if i >= 0 {
			t.Tags, t.Label, t.Source, t.version = found[i].Tags, found[i].Label, found[i].Source, found[i].Version
			listed[t.Key] = true
		}
		rest = append(rest, t)
	}
	for _, f := range found {
		if !f.Embedded && !listed[f.Key] {
			own = append(own, Track{Index: ownIndex(f.Key), Name: f.Name, Label: f.Label, Source: f.Source, Lang: f.Lang, Forced: f.Forced, Key: f.Key, Tags: f.Tags, version: f.Version})
		}
	}
	return append(append([]Track{}, own...), rest...)
}

// complete fills in the addresses and delays of the subtitles of a playback.
func (p *Player) complete(ctx context.Context, s *session, list []Track) {
	delays := p.delays(ctx, s)
	base := s.URL[:strings.LastIndex(s.URL, "/")]
	for i, t := range list {
		if t.Image {
			continue
		}
		list[i].Delay = cleanDelay(cmp.Or(delays[delayKey(t)], delays[trackDelayKey(t)]))
		// Another address after the file changed, so a screen reads it again.
		list[i].URL = fmt.Sprintf("%s/subtitles/%d.vtt", base, t.Index)
		if t.version != 0 {
			list[i].URL = fmt.Sprintf("%s/subtitles/%d-%d.vtt", base, t.Index, t.version)
		}
	}
}

// Changed tells that the subtitles of what plays changed.
type Changed struct {
	// Key is the one to show now. Without it the one that was on stays, or
	// what came in its place.
	Key string `json:"key"`
	// Same says that it is the one that was on, with or without its tags.
	Same bool `json:"same"`
	// Subtitle is the one that was on.
	Subtitle int `json:"subtitle"`
}

// Subtitles are those of a playback now, and which one to show.
type Subtitles struct {
	Subtitle  int     `json:"subtitle"`
	Subtitles []Track `json:"subtitles"`
}

// SubtitlesChanged looks again which subtitles there are.
func (p *Player) SubtitlesChanged(ctx context.Context, u store.User, id string, c Changed) (Subtitles, error) {
	s, err := p.find(u, id)
	if err != nil {
		return Subtitles{}, err
	}
	return p.changed(ctx, s, c)
}

func (p *Player) changed(ctx context.Context, s *session, c Changed) (Subtitles, error) {
	old := s.subtitles()
	if p.Files == nil || s.File == 0 {
		return Subtitles{}, errors.New("seer doesn't know the file that plays")
	}
	found, err := p.Files.PlayingSubtitles(ctx, s.File)
	if err != nil {
		return Subtitles{}, err
	}
	list := merge(old, found)
	p.complete(ctx, s, list)
	was, _ := byIndex(old, c.Subtitle)
	out := Subtitles{Subtitle: -1, Subtitles: list}
	if i := slices.IndexFunc(list, func(t Track) bool { return c.Key != "" && t.Key == c.Key }); i >= 0 {
		out.Subtitle = list[i].Index
	} else if t, ok := byIndex(list, c.Subtitle); ok {
		out.Subtitle = t.Index
	} else if was.Lang != "" && c.Same {
		// Its original came back: a file that wasn't there, or else a track.
		fresh := slices.DeleteFunc(slices.Clone(list), func(t Track) bool {
			return slices.ContainsFunc(old, func(o Track) bool { return o.Index == t.Index })
		})
		if t, ok := byLang(fresh, was.Lang); ok {
			out.Subtitle = t.Index
		} else if t, ok := byLang(list, was.Lang); ok {
			out.Subtitle = t.Index
		}
	}
	s.mu.Lock()
	s.Subtitles = list
	for _, t := range old {
		if now, ok := byIndex(list, t.Index); !ok || now.URL != t.URL {
			delete(s.cues, t.Index)
		}
	}
	s.mu.Unlock()
	if out.Subtitle != c.Subtitle {
		p.choose(ctx, s, out.Subtitle)
	}
	if now, ok := byIndex(list, out.Subtitle); ok && c.Same && !now.Image && now.Delay != was.Delay {
		if err := p.setDelay(ctx, s, Delay{now.Index, was.Delay}); err != nil {
			return out, err
		}
		out.Subtitles = s.subtitles()
	}
	return out, nil
}

// resubtitle shows on the TV what changed in the subtitles.
func (c *casting) resubtitle(ctx context.Context, ch Changed) error {
	conn, s := c.link()
	s.mu.Lock()
	ch.Subtitle = s.Subtitle
	s.mu.Unlock()
	old := s.subtitles()
	was, _ := byIndex(old, ch.Subtitle)
	out, err := c.p.changed(ctx, s, ch)
	if err != nil {
		return err
	}
	now, _ := byIndex(out.Subtitles, out.Subtitle)
	if out.Subtitle == ch.Subtitle && slices.EqualFunc(old, out.Subtitles, func(a, b Track) bool { return a.Index == b.Index && a.URL == b.URL && a.Tags == b.Tags }) {
		return nil
	}
	// Google's player only takes files along with a video, and pictures go into it.
	if !conn.Own() || was.Image != now.Image {
		c.again(func(r *Request) { r.Subtitle = &out.Subtitle })
		return nil
	}
	s.mu.Lock()
	s.Subtitle = out.Subtitle
	s.mu.Unlock()
	if err := s.show(ctx, conn); err != nil {
		return err
	}
	c.p.keepCasts()
	return nil
}

var styling = regexp.MustCompile(`\{\\[^}\n]*\}|(?i:</?font[^>]*>)`)

// readCues takes over the text of a file.
func readCues(list []subs.Cue) []cue {
	var out []cue
	for _, c := range list {
		from, to, ok := strings.Cut(c.Timing, "-->")
		end := strings.Fields(to) // where it stands can come after it
		text := strings.TrimSpace(styling.ReplaceAllString(c.Text, ""))
		if !ok || len(end) == 0 || text == "" {
			continue
		}
		at := func(s string) string { return strings.Replace(strings.TrimSpace(s), ",", ".", 1) }
		// An empty line would end it.
		lines := slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return strings.TrimSpace(l) == "" })
		out = append(out, cue{vttTime(at(from)), vttTime(at(end[0])), strings.Join(lines, "\n")})
	}
	return out
}
