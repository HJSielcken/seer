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
	out := subtitleOut{FileID: f.ID, Key: e.Key, Lang: e.Lang, Edited: e.Edited, Version: e.Version, Total: len(e.Cues)}
	if f.Season != nil && f.Episode != nil {
		out.Episode = fmt.Sprintf("S%02dE%02d", *f.Season, *f.Episode)
	}
	switch {
	case errors.Is(err, core.ErrSubtitleReading):
		out.State = fmt.Sprintf("still being read from the video, %d%%: call again in a while", int(e.Progress*100))
	case err != nil:
		out.Error = err.Error()
	}
	return out
}

// readSubtitles reads the subtitles of files at the same time, as a track
// inside a video can take a while.
func (s *Server) readSubtitles(ctx context.Context, files []store.File, in subtitleIn) ([]core.EditableSubtitle, []error) {
	got, errs := make([]core.EditableSubtitle, len(files)), make([]error, len(files))
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Go(func() { got[i], errs[i] = s.Svc.EditableSubtitle(ctx, f, in.Key, in.Lang) })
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
}

func (in editIn) check(files int) error {
	switch {
	case len(in.Replace) == 0 && len(in.Lines) == 0:
		return errors.New("give words to replace or lines to rewrite")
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
			got, errs := s.readSubtitles(ctx, files, in.subtitleIn)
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
		"Files in the state of still being read weren't changed: call again with the same input, which does no harm to the others. After lines are taken out the numbers of the rest move up, so go on with the version and numbers of a new read.",
		func(ctx context.Context, in editIn) (any, error) {
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			if err := in.check(len(files)); err != nil {
				return nil, err
			}
			got, errs := s.readSubtitles(ctx, files, in.subtitleIn)
			out := subtitlesOut{Title: named(m), Subtitles: []subtitleOut{}}
			room, waiting, failed := maxLines, 0, 0
			for i, f := range files {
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
					e, err = s.Svc.EditSubtitle(ctx, f, in.Key, in.Lang, change)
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
					for _, l := range lines {
						if room -= len(l); room < 0 {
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
			if waiting > 0 {
				out.Done += fmt.Sprintf(" %d files are still being read: call again.", waiting)
			}
			if failed > 0 {
				out.Done += fmt.Sprintf(" %d files gave an error.", failed)
			}
			return out, nil
		})

	type writeIn struct {
		subtitleIn
		SRT     string `json:"srt" jsonschema:"the new lines as SRT, each with its time and text; numbers don't matter"`
		Version string `json:"version" jsonschema:"the version that read_subtitle or the last change gave"`
		From    int    `json:"from,omitempty" jsonschema:"with to: replace only the lines from this number"`
		To      int    `json:"to,omitempty" jsonschema:"to this one, included"`
		Shorter bool   `json:"shorter,omitempty" jsonschema:"it is right that many lines are gone"`
	}
	tool(s, srv, "write_subtitle", "Write a subtitle", changes, "Puts a complete SRT in place of a subtitle of one movie or episode, or of a part of it with from and to. For what edit_subtitle can't do: other times, added, split or merged lines, or a text that is new everywhere. "+
		"Read it with srt first, and give every line, also those that stay as they are. The original is kept, for restore_subtitle, and the video itself isn't touched. In parts, go on with the version and the numbers that the last part gave.",
		func(ctx context.Context, in writeIn) (any, error) {
			m, files, err := s.subtitleFiles(ctx, in.subtitleIn)
			if err != nil {
				return nil, err
			}
			if len(files) > 1 {
				return nil, errors.New("write one file at a time: give the episode or the fileId")
			}
			if strings.Contains(in.SRT, hidden) {
				return nil, errHidden
			}
			fresh := subs.ParseSRT([]byte(in.SRT))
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

	tool(s, srv, "restore_subtitle", "Restore a subtitle", removes, "Puts back the original of subtitles that were edited, of a movie, an episode or a whole season. All edits are lost, and hearing-impaired tags that were taken out before come back too.",
		func(ctx context.Context, in subtitleIn) (any, error) {
			m, files, err := s.subtitleFiles(ctx, in)
			if err != nil {
				return nil, err
			}
			out, n := subtitlesOut{Title: named(m), Subtitles: []subtitleOut{}}, 0
			for _, f := range files {
				key, err := s.Svc.RestoreEdited(ctx, f, in.Key, in.Lang)
				if err == nil {
					n++
				}
				o := subtitleOf(f, core.EditableSubtitle{Key: key}, err)
				if err == nil {
					o.State = "restored"
				}
				out.Subtitles = append(out.Subtitles, o)
			}
			out.Done = fmt.Sprintf("Restored %d of %d.", n, len(files))
			return out, nil
		})
}
