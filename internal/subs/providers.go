package subs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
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
	ErrBusy = errors.New("the subtitle site is busy, try again in a few minutes")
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

// Search asks every provider at the same time. The error joins what went
// wrong; subtitles from the providers that did answer come with it.
func (ps Providers) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	found, errs := make([][]Subtitle, len(ps)), make([]error, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		if !p.Configured() || !p.Covers(q) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			list, err := p.Search(ctx, q)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", p.Name(), err)
			}
			for _, s := range list {
				s.Provider = p.Name()
				found[i] = append(found[i], s)
			}
		}()
	}
	wg.Wait()
	var out []Subtitle
	for _, list := range found {
		out = append(out, list...)
	}
	return out, errors.Join(errs...)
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
