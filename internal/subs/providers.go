package subs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Provider is a site that subtitles are searched on and downloaded from.
type Provider interface {
	Name() string
	Configured() bool
	// Covers reports whether the site can have subtitles for this video.
	Covers(q Query) bool
	Search(ctx context.Context, q Query) ([]Subtitle, error)
	Download(ctx context.Context, sub Subtitle) ([]byte, error)
}

// Names of the providers, as recorded in Subtitle.Provider.
const (
	NameOpenSubtitles = "OpenSubtitles"
	NameSubVault      = "SubVault"
	NameYIFY          = "YIFY Subtitles"
)

var (
	// ErrBusy is returned when a provider asks to come back later.
	ErrBusy = errors.New("the subtitle site is busy. Try again in a few minutes")
	// ErrNotSubtitle is returned when a download holds no usable subtitle.
	ErrNotSubtitle = errors.New("the download is not an .srt subtitle")
	// ErrUnknown is returned for a subtitle that no enabled provider offers.
	ErrUnknown = errors.New("unknown subtitle")
)

// Providers searches several sites as if they were one.
type Providers []Provider

// Configured reports whether any provider can be used.
func (ps Providers) Configured() bool {
	for _, p := range ps {
		if p.Configured() {
			return true
		}
	}
	return false
}

// Progress is what a search has found so far.
type Progress struct {
	Found   []Subtitle
	Errors  []error
	Sites   int      // how many are asked
	Waiting []string // those that haven't answered yet; empty when it is done
}

// Search asks every provider at the same time. The error joins what went
// wrong; subtitles from the providers that did answer come with it.
func (ps Providers) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	var last Progress
	ps.SearchEach(ctx, q, func(p Progress) { last = p })
	return last.Found, errors.Join(last.Errors...)
}

// SearchEach is Search that tells on what there is each time a provider is
// done, the last one included. Without any provider it is called once.
func (ps Providers) SearchEach(ctx context.Context, q Query, on func(Progress)) {
	var asked []Provider
	for _, p := range ps {
		if p.Configured() && p.Covers(q) {
			asked = append(asked, p)
		}
	}
	if len(asked) == 0 {
		on(Progress{Waiting: []string{}})
		return
	}
	found, errs, done := make([][]Subtitle, len(asked)), make([]error, len(asked)), make([]bool, len(asked))
	type answer struct {
		i    int
		list []Subtitle
		err  error
	}
	answers := make(chan answer, len(asked))
	for i, p := range asked {
		go func() {
			list, err := p.Search(ctx, q)
			answers <- answer{i, list, err}
		}()
	}
	for range asked {
		a := <-answers
		name := asked[a.i].Name()
		done[a.i] = true
		if a.err != nil {
			errs[a.i] = fmt.Errorf("%s: %w", name, a.err)
		}
		for _, s := range a.list {
			s.Provider = name
			s.Forced = s.Forced || namedForced(s.Release)
			found[a.i] = append(found[a.i], s)
		}
		st := Progress{Sites: len(asked), Waiting: []string{}}
		for i, p := range asked {
			st.Found = append(st.Found, found[i]...)
			if errs[i] != nil {
				st.Errors = append(st.Errors, errs[i])
			}
			if !done[i] {
				st.Waiting = append(st.Waiting, p.Name())
			}
		}
		on(st)
	}
}

// namedForced reports whether every release a subtitle names says it is for
// the forced lines only. It can be stuck to the group, like "NTbforced".
func namedForced(names string) bool {
	for name := range strings.SplitSeq(names, "\n") {
		if !strings.Contains(strings.ToLower(afterTitle(name)), "forced") || afterTitle(name) == name {
			return false
		}
	}
	return true
}

// withWords keeps the subtitles that have all words of the query in one of
// their release names. It is for sites that only list what they have for a
// title. The words may name the title too, which release names often leave out.
func withWords(list []Subtitle, q Query) []Subtitle {
	words := strings.Fields(plainWords(q.Words))
	if len(words) == 0 {
		return list
	}
	about := plainWords(strings.Join(q.Titles, " "))
	if q.IsEpisode() {
		about += fmt.Sprintf(" s%02de%02d %dx%02d", q.Season, q.Episode, q.Season, q.Episode)
	}
	var out []Subtitle
	for _, s := range list {
		for name := range strings.SplitSeq(s.Release, "\n") {
			text, all := about+" "+plainWords(name), true
			for _, w := range words {
				all = all && strings.Contains(text, w)
			}
			if all {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

func plainWords(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
}

// Download fetches a subtitle from the provider that offered it.
func (ps Providers) Download(ctx context.Context, sub Subtitle) ([]byte, error) {
	for _, p := range ps {
		if p.Name() != sub.Provider || !p.Configured() {
			continue
		}
		data, err := p.Download(ctx, sub)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name(), err)
		}
		if !bytes.Contains(data, []byte("-->")) {
			return nil, fmt.Errorf("%s: %w", p.Name(), ErrNotSubtitle)
		}
		return data, nil
	}
	return nil, ErrUnknown
}

// languageNames are the names SubVault and YIFY Subtitles use, by ISO 639-1.
var languageNames = map[string]string{
	"ar": "Arabic", "bg": "Bulgarian", "bn": "Bengali", "cs": "Czech", "da": "Danish", "de": "German",
	"el": "Greek", "en": "English", "es": "Spanish", "fi": "Finnish", "fr": "French", "he": "Hebrew",
	"hr": "Croatian", "hu": "Hungarian", "id": "Indonesian", "it": "Italian", "ja": "Japanese",
	"ko": "Korean", "mk": "Macedonian", "nl": "Dutch", "no": "Norwegian", "pl": "Polish",
	"pt": "Portuguese", "ro": "Romanian", "ru": "Russian", "sl": "Slovenian", "sq": "Albanian",
	"sr": "Serbian", "sv": "Swedish", "th": "Thai", "tr": "Turkish", "vi": "Vietnamese", "zh": "Chinese",
}

// statusError is an answer other than 200.
type statusError int

func (e statusError) Error() string {
	return fmt.Sprintf("answered %d %s", int(e), http.StatusText(int(e)))
}

func isStatus(err error, code int) bool {
	var s statusError
	return errors.As(err, &s) && int(s) == code
}

// fetch gets a URL. Sites asking to slow down give ErrBusy.
func fetch(ctx context.Context, c *http.Client, u, agent string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	case http.StatusLocked, http.StatusTooManyRequests:
		return nil, ErrBusy
	}
	return nil, statusError(resp.StatusCode)
}

// pause keeps a provider quiet for a while after it said it is busy.
type pause struct {
	mu    sync.Mutex
	until time.Time
}

func (p *pause) active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.until)
}

func (p *pause) start(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.until = time.Now().Add(d)
}
