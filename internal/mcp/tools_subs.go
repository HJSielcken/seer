package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

// Tools to read and edit subtitles.

// maxLines is how much text of subtitles goes in one answer, in bytes. What an
// edit did has to fit in maxAnswer always, as it is done by then.
const maxLines = 40_000

// maxRead is the same for reading. It can be more, as an answer that is too
// long only has to be asked for again.
const maxRead = 65_000

// jsonSize is about how much room a text takes in an answer.
func jsonSize(text string) int {
	return len(text) + strings.Count(text, "\n") + strings.Count(text, `"`) + 12
}

type subtitleIn struct {
	titleIn
	Season  *int   `json:"season,omitempty" jsonschema:"of a series; without episode it is the whole season"`
	Episode int    `json:"episode,omitempty"`
	FileID  int64  `json:"fileId,omitempty" jsonschema:"id of a file in get_title, when the title has several"`
	Lang    string `json:"lang,omitempty" jsonschema:"language code such as en or nl; when left out the first of the person's languages that the file has"`
	Key     string `json:"key,omitempty" jsonschema:"one subtitle of one file, as in others, instead of the one that players show in lang"`
}

type subtitleOut struct {
	Episode string `json:"episode,omitempty"`
	FileID  int64  `json:"fileId"`
	Key     string `json:"key,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Edited  bool   `json:"edited,omitempty"`
	Version string `json:"version,omitempty"`
	Total   int    `json:"totalLines,omitempty"`
	Changed int    `json:"changed,omitempty"`
	// Lines are "number [time] text", and for an edit "number [time] was → now".
	Lines []string `json:"lines,omitempty"`
	// Next is the line to read on from, More how many changes aren't in Lines.
	SRT    string      `json:"srt,omitempty"` // the lines as in the file, with their full times
	Next   int         `json:"next,omitempty"`
	More   int         `json:"more,omitempty"`
	State  string      `json:"state,omitempty"`
	Error  string      `json:"error,omitempty"`
	Others []otherSubs `json:"others,omitempty"`
}

type otherSubs struct {
	Key    string `json:"key"`
	Lang   string `json:"lang"`
	Source string `json:"source"`
	Forced bool   `json:"forced,omitempty"`
}

type subtitlesOut struct {
	Title     string        `json:"title"`
	Changed   int           `json:"changed,omitempty"`
	Done      string        `json:"done,omitempty"`
	Subtitles []subtitleOut `json:"subtitles"`
	Skipped   []skippedSubs `json:"skipped,omitempty"`
}

// skippedSubs is one that tracks "all" leaves alone.
type skippedSubs struct {
	Episode string `json:"episode,omitempty"`
	FileID  int64  `json:"fileId"`
	Key     string `json:"key"`
	Lang    string `json:"lang"`
	Reason  string `json:"reason"`
}

// checkTracks tells whether a tool has to take every subtitle in a language.
func checkTracks(tracks, key string) (all bool, err error) {
	switch {
	case tracks == "" || tracks == "default":
		return false, nil
	case tracks != "all":
		return false, errors.New(`tracks is "default" or "all"`)
	case key != "":
		return false, errors.New(`tracks "all" can't go with key, which is one subtitle: leave one of them out`)
	}
	return true, nil
}

// target is one subtitle to change: key is "" for the one that players show.
type target struct {
	f   store.File
	key string
	err error // it can't be found
}

// targets lists the subtitles to change. With all these are all of the files in a
// language, without those that aren't text.
func (s *Server) targets(files []store.File, in subtitleIn, all bool) (out []target, skipped []skippedSubs) {
	for _, f := range files {
		if !all {
			out = append(out, target{f: f, key: in.Key})
			continue
		}
		list, err := s.Svc.SubtitlesIn(f, in.Lang)
		for _, x := range list {
			if x.Text {
				out = append(out, target{f: f, key: x.Key})
			} else {
				skipped = append(skipped, skippedSubs{episodeOf(f), f.ID, x.Key, x.Lang, "pictures or styled text, which seer can't edit"})
			}
		}
		if err != nil {
			out = append(out, target{f: f, err: err})
		}
	}
	return out, skipped
}

func episodeOf(f store.File) string {
	if f.Season == nil || f.Episode == nil {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", *f.Season, *f.Episode)
}

// subtitleFiles finds the files that a tool is asked about.
func (s *Server) subtitleFiles(ctx context.Context, in subtitleIn) (store.Media, []store.File, error) {
	m, err := s.title(ctx, in.titleIn)
	if err != nil {
		return m, nil, err
	}
	if m.ID == 0 {
		return m, nil, errors.New("this title isn't in the library")
	}
	files, err := s.Svc.SubtitleFiles(ctx, m, in.FileID, in.Season, in.Episode)
	if err == nil && in.Key != "" && len(files) > 1 {
		err = errors.New("a key is of one file: give the episode or the fileId too")
	}
	return m, files, err
}

func subtitleOf(f store.File, e core.EditableSubtitle, err error) subtitleOut {
	out := subtitleOut{Episode: episodeOf(f), FileID: f.ID, Key: e.Key, Lang: e.Lang, Edited: e.Edited, Version: e.Version, Total: len(e.Cues)}
	switch {
	case errors.Is(err, core.ErrSubtitleReading):
		out.State = fmt.Sprintf("still being read from the video, %d%%: call again in a while", int(e.Progress*100))
	case err != nil:
		out.Error = err.Error()
	}
	return out
}

// readSubtitles reads subtitles at the same time, as a track
// inside a video can take a while.
func (s *Server) readSubtitles(ctx context.Context, list []target, lang string) ([]core.EditableSubtitle, []error) {
	got, errs := make([]core.EditableSubtitle, len(list)), make([]error, len(list))
	var wg sync.WaitGroup
	for i, t := range list {
		if errs[i] = t.err; t.err == nil {
			wg.Go(func() { got[i], errs[i] = s.Svc.EditableSubtitle(ctx, t.f, t.key, lang) })
		}
	}
	wg.Wait()
	return got, errs
}

func cueStart(c subs.Cue) string {
	start, _, _ := strings.Cut(strings.TrimSpace(c.Timing), " ")
	start, _, _ = strings.Cut(start, ",")
	return start
}

var (
	errHidden     = errors.New(hidden + " stands for something seer keeps out of its answers, so it can't be written")
	errOldVersion = errors.New("this subtitle has changed since that version: read it again")
)

type wordIn struct {
	Find string `json:"find" jsonschema:"exactly as it is there now, capitals included"`
	To   string `json:"to"`
	Part bool   `json:"part,omitempty" jsonschema:"also inside longer words; only whole words otherwise"`
}

type lineIn struct {
	Line int    `json:"line" jsonschema:"number of the line in read_subtitle"`
	Text string `json:"text" jsonschema:"all of its new text, with \\n between rows and with its <i> tags; empty takes the line out"`
}

type editIn struct {
	subtitleIn
	Replace []wordIn `json:"replace,omitempty" jsonschema:"words to replace everywhere, one after the other"`
	Lines   []lineIn `json:"lines,omitempty" jsonschema:"lines to rewrite, of one file, with its version"`
	Version string   `json:"version,omitempty" jsonschema:"with lines: the version that read_subtitle or the last edit gave, so the numbers are right"`
	Preview bool     `json:"preview,omitempty" jsonschema:"only show what would change"`
	Tracks  string   `json:"tracks,omitempty" jsonschema:"default for only the subtitle that players show, which it is when left out; all for every subtitle in lang of each file, only with replace"`
}

func (in editIn) check(files int) error {
	switch {
	case len(in.Replace) == 0 && len(in.Lines) == 0:
		return errors.New("give words to replace or lines to rewrite")
	case len(in.Lines) > 0 && in.Tracks == "all":
		return errors.New(`tracks "all" can't go with lines, which are of one subtitle: give replace`)
	case len(in.Lines) > 0 && files > 1:
		return errors.New("lines are of one file: give the episode or the fileId too")
	case len(in.Lines) > 0 && in.Version == "":
		return errors.New("lines need the version that read_subtitle gave")
	}
	for _, r := range in.Replace {
		if strings.TrimSpace(r.Find) == "" {
			return errors.New("find is empty")
		}
		if strings.Contains(r.To, hidden) {
			return errHidden
		}
	}
	for _, l := range in.Lines {
		if strings.Contains(l.Text, hidden) {
			return errHidden
		}
	}
	return nil
}

// apply makes the changes. The cues stay in their places; those to take out
// are empty.
func (in editIn) apply(e core.EditableSubtitle) ([]subs.Cue, error) {
	if len(in.Lines) > 0 && in.Version != e.Version {
		return nil, errOldVersion
	}
	cues := slices.Clone(e.Cues)
	for i, c := range cues {
		text := c.Text
		for _, r := range in.Replace {
			text = subs.ReplaceWord(text, r.Find, r.To, r.Part)
		}
		if text != c.Text {
			var err error
			if cues[i].Text, err = subs.CueText(text); err != nil {
				return nil, err
			}
		}
	}
	for _, l := range in.Lines {
		if l.Line < 1 || l.Line > len(cues) {
			return nil, fmt.Errorf("there is no line %d: this subtitle has %d", l.Line, len(cues))
		}
		text, err := subs.CueText(l.Text)
		if err != nil {
			return nil, err
		}
		cues[l.Line-1].Text = text
	}
	return cues, nil
}

func (s *Server) subtitleTools(srv *sdk.Server) {
	type readIn struct {
		subtitleIn
		Text  string `json:"text,omitempty" jsonschema:"only lines with this in them, whatever the case; needed for a whole season"`
		From  int    `json:"from,omitempty" jsonschema:"start at this line"`
		Limit int    `json:"limit,omitempty" jsonschema:"how many lines; as many as fit by default"`
		SRT   bool   `json:"srt,omitempty" jsonschema:"give the file itself, as SRT with the full times, such as to write it back with write_subtitle; of one file, without text"`
	}
	tool(s, srv, "read_subtitle", "Read a subtitle", reads, "Reads the text of a subtitle of a movie or episode as players show it now, line by line as \"number [time] text\", or finds text in the subtitles of a whole season. "+
		"An episode has about 1000 lines, which mostly fits in one answer; next tells where to go on. A subtitle inside a video can take minutes to read the first time; call again until it is there. Subtitles that are pictures can't be read. For one file, others lists all its subtitles.",
		func(ctx context.Context, in readIn) (any, error) {
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			text := strings.ToLower(in.Text)
			if len(files) > 1 && text == "" {
				return nil, errors.New("read one file at a time, with episode or fileId, or give text to find")
			}
			if in.SRT && (len(files) > 1 || text != "") {
				return nil, errors.New("srt is for one file, without text")
			}
			list, _ := s.targets(files, in.subtitleIn, false)
			got, errs := s.readSubtitles(ctx, list, in.Lang)
			out := subtitlesOut{Title: named(m), Subtitles: []subtitleOut{}}
			left, room := limit(in.Limit, 5000, 5000), maxRead
			var srt []subs.Cue
			for i, f := range files {
				o := subtitleOf(f, got[i], errs[i])
				for n := max(in.From, 1) - 1; errs[i] == nil && n < len(got[i].Cues); n++ {
					c := got[i].Cues[n]
					if text != "" && !strings.Contains(strings.ToLower(strings.ReplaceAll(c.Text, "\n", " ")), text) {
						continue
					}
					line := fmt.Sprintf("%d [%s] %s", n+1, cueStart(c), c.Text)
					if in.SRT {
						line = string(subs.FormatSRT([]subs.Cue{c}))
					}
					size := jsonSize(line)
					if left == 0 || size > room {
						o.Next = n + 1
						break
					}
					left--
					room -= size
					if in.SRT {
						c.Number = fmt.Sprint(n + 1)
						srt = append(srt, c)
						continue
					}
					o.Lines = append(o.Lines, line)
				}
				o.SRT = string(subs.FormatSRT(srt))
				if len(files) == 1 {
					for _, x := range s.Svc.FileSubtitles(ctx, f) {
						if x.Text {
							o.Others = append(o.Others, otherSubs{x.Key, x.Lang, x.Source, x.Forced})
						}
					}
				}
				out.Subtitles = append(out.Subtitles, o)
			}
			return out, nil
		})

	tool(s, srv, "edit_subtitle", "Edit a subtitle", changes, "Changes the text of the subtitles of a movie, an episode or a whole season: replaces words everywhere, such as mcnulty by McNulty, or rewrites single lines. "+
		"write_subtitle changes times too. The original is kept, for restore_subtitle, and the video itself isn't touched: for a subtitle inside it, seer puts the edited one next to it, which players go for first. "+
		"To fix names: replace those that are nothing but a name at once, for a season at a time. Look first with preview at one that is also an ordinary word, such as bunk or stringer, or part of one, such as don in don't, and fix those with lines. "+
		"Files often have more subtitles in a language than the one players show, such as one for the hearing-impaired. With tracks all, words are replaced in all of them at once, in lang only; the answer has each with its key, version and how many lines changed, a few of those as an example, and skipped has those that can't be edited. "+
		"Files in the state of still being read weren't changed: call again with the same input, which does no harm to the others. After lines are taken out the numbers of the rest move up, so go on with the version and numbers of a new read.",
		func(ctx context.Context, in editIn) (any, error) {
			all, err := checkTracks(in.Tracks, in.Key)
			if err != nil {
				return nil, err
			}
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			if err := in.check(len(files)); err != nil {
				return nil, err
			}
			list, skipped := s.targets(files, in.subtitleIn, all)
			got, errs := s.readSubtitles(ctx, list, in.Lang)
			out := subtitlesOut{Title: named(m), Subtitles: []subtitleOut{}, Skipped: skipped}
			room, waiting, failed := maxLines, 0, 0
			each := room
			if all { // so there are examples of each, next to what every one takes itself
				each = max(room/max(len(list), 1)-200, 0)
			}
			for i, t := range list {
				if all && errs[i] == nil && got[i].Replaced {
					out.Skipped = append(out.Skipped, skippedSubs{episodeOf(t.f), t.f.ID, t.key, got[i].Lang, "it has a changed version next to the video, which is used instead"})
					continue
				}
				f := t.f
				var lines []string
				e, err := got[i], errs[i]
				change := func(was core.EditableSubtitle) ([]subs.Cue, error) {
					cues, err := in.apply(was)
					if err != nil {
						return nil, err
					}
					for n, c := range cues {
						if was.Cues[n].Text != c.Text {
							now := c.Text
							if now == "" {
								now = "(taken out)"
							}
							lines = append(lines, fmt.Sprintf("%d [%s] %s → %s", n+1, cueStart(c), was.Cues[n].Text, now))
						}
					}
					return cues, nil
				}
				switch {
				case err != nil:
				case in.Preview:
					_, err = change(e)
				default:
					e, err = s.Svc.EditSubtitle(ctx, f, t.key, in.Lang, change)
				}
				o := subtitleOf(f, e, err)
				switch {
				case o.State != "":
					waiting++
				case err != nil:
					failed++
				default:
					o.Changed = len(lines)
					out.Changed += len(lines)
					mine := each
					for _, l := range lines {
						room -= jsonSize(l)
						if mine -= jsonSize(l); room < 0 || mine < 0 {
							o.More = len(lines) - len(o.Lines)
							break
						}
						o.Lines = append(o.Lines, l)
					}
				}
				out.Subtitles = append(out.Subtitles, o)
			}
			verb := "Changed"
			if in.Preview {
				verb = "Nothing is changed yet. This would change"
			}
			out.Done = fmt.Sprintf("%s %d lines.", verb, out.Changed)
			what := "files"
			if all {
				what = "subtitles"
			}
			if waiting > 0 {
				out.Done += fmt.Sprintf(" %d %s are still being read: call again.", waiting, what)
			}
			if failed > 0 {
				out.Done += fmt.Sprintf(" %d %s gave an error.", failed, what)
			}
			return out, nil
		})

	type writeIn struct {
		subtitleIn
		Content string `json:"content,omitempty" jsonschema:"the new lines as SRT, each with its time and text; numbers don't matter"`
		SRT     string `json:"srt,omitempty" jsonschema:"another name for content; give one of the two"`
		Version string `json:"version" jsonschema:"the version that read_subtitle or the last change gave"`
		From    int    `json:"from,omitempty" jsonschema:"with to: replace only the lines from this number"`
		To      int    `json:"to,omitempty" jsonschema:"to this one, included"`
		Shorter bool   `json:"shorter,omitempty" jsonschema:"it is right that many lines are gone"`
	}
	tool(s, srv, "write_subtitle", "Write a subtitle", changes, "Puts a complete SRT in place of a subtitle of one movie or episode, or of a part of it with from and to. For what edit_subtitle can't do: other times, added, split or merged lines, or a text that is new everywhere. "+
		"Read it with srt first, and give every line, also those that stay as they are. The original is kept, for restore_subtitle, and the video itself isn't touched. In parts, go on with the version and the numbers that the last part gave. "+
		"The SRT goes in content, as text or as a file that your app puts in its place. Apps take up to 64 KB per call: write a longer subtitle in parts, with from and to.",
		func(ctx context.Context, in writeIn) (any, error) {
			if (in.Content == "") == (in.SRT == "") {
				return nil, errors.New("give the subtitle in content, or in srt, and not in both")
			}
			text := in.Content + in.SRT
			if strings.HasPrefix(strings.TrimSpace(text), "sha256:") {
				return nil, errors.New("this is a reference to a file, not its text: the app didn't put the text in its place, so give the text itself")
			}
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			if len(files) > 1 {
				return nil, errors.New("write one file at a time: give the episode or the fileId")
			}
			if strings.Contains(text, hidden) {
				return nil, errHidden
			}
			fresh := subs.ParseSRT([]byte(text))
			if len(fresh) == 0 {
				return nil, core.ErrNotSRT
			}
			before := 0
			e, err := s.Svc.EditSubtitle(ctx, files[0], in.Key, in.Lang, func(was core.EditableSubtitle) ([]subs.Cue, error) {
				if in.Version != was.Version {
					return nil, errOldVersion
				}
				before = len(was.Cues)
				from, to := 1, before
				if in.From != 0 || in.To != 0 {
					from, to = in.From, in.To
				}
				if from < 1 || to < from || to > before {
					return nil, fmt.Errorf("give from and to between 1 and %d", before)
				}
				if n := to - from + 1; !in.Shorter && len(fresh)*4 < n*3 {
					return nil, fmt.Errorf("this has %d lines in place of %d: give all of them, or say shorter if that is right", len(fresh), n)
				}
				known := map[string]bool{}
				for _, c := range was.Cues {
					known[c.Timing] = true
				}
				for i, c := range fresh {
					if !known[c.Timing] { // what was in the file may stay, however odd
						if err := subs.CheckTiming(c.Timing); err != nil {
							return nil, err
						}
					}
					if fresh[i].Text, err = subs.CueText(c.Text); err != nil {
						return nil, err
					}
				}
				cues := slices.Concat(was.Cues[:from-1], fresh, was.Cues[to:])
				for i := range cues {
					cues[i].Number = ""
				}
				return cues, nil
			})
			if err != nil {
				return nil, err
			}
			return subtitlesOut{Title: named(m), Subtitles: []subtitleOut{subtitleOf(files[0], e, nil)},
				Done: fmt.Sprintf("Written. It had %d lines and has %d now.", before, len(e.Cues))}, nil
		})

	type restoreIn struct {
		subtitleIn
		Tracks string `json:"tracks,omitempty" jsonschema:"default for only the subtitle that players show, which it is when left out; all for every edited subtitle in lang of each file"`
	}
	tool(s, srv, "restore_subtitle", "Restore a subtitle", removes, "Puts back the original of subtitles that were edited, of a movie, an episode or a whole season. All edits are lost, and hearing-impaired tags that were taken out before come back too. "+
		"With tracks all it does every edited subtitle in lang, not only the one that players show; those that weren't edited stay out of the answer.",
		func(ctx context.Context, in restoreIn) (any, error) {
			all, err := checkTracks(in.Tracks, in.Key)
			if err != nil {
				return nil, err
			}
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			list, _ := s.targets(files, in.subtitleIn, all)
			out, n := subtitlesOut{Title: named(m), Subtitles: []subtitleOut{}}, 0
			for _, t := range list {
				f := t.f
				if t.err != nil { // what is inside the video can't be edited, so not restored either
					continue
				}
				key, err := s.Svc.RestoreEdited(ctx, f, t.key, in.Lang)
				if all && errors.Is(err, core.ErrNotEdited) {
					continue
				}
				if err == nil {
					n++
				}
				o := subtitleOf(f, core.EditableSubtitle{Key: key}, err)
				if err == nil {
					o.State = "restored"
				}
				out.Subtitles = append(out.Subtitles, o)
			}
			out.Done = fmt.Sprintf("Restored %d of %d.", n, len(out.Subtitles))
			return out, nil
		})
}
