package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Solver is FlareSolverr, or Byparr, which has the same API: a browser in a
// container of its own that gets past Cloudflare's check.
type Solver struct {
	URL  string // e.g. http://flaresolverr:8191
	HTTP *http.Client
}

type solverCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain,omitempty"`
	Path   string `json:"path,omitempty"`
}

type solution struct {
	Status    int            `json:"status"`
	Response  string         `json:"response"`
	Cookies   []solverCookie `json:"cookies"`
	UserAgent string         `json:"userAgent"`
}

// open has the browser open a page, or send it a form. It takes seconds, up to
// what ctx allows.
func (s *Solver) open(ctx context.Context, u, form string, cookies []*http.Cookie) (solution, error) {
	timeout := time.Minute
	if t, ok := ctx.Deadline(); ok {
		// It has to give up before we do, or we never hear why. It counts from
		// when its browser runs, and starting that takes seconds.
		left := time.Until(t)
		timeout = max(left-min(left/4, 10*time.Second), time.Second)
	}
	in := map[string]any{"cmd": "request.get", "url": u, "maxTimeout": timeout.Milliseconds()}
	if form != "" {
		// It reads %20 as a space but not +, and returns without waiting for
		// the answer to the form.
		in["cmd"], in["postData"], in["waitInSeconds"] = "request.post", strings.ReplaceAll(form, "+", "%20"), 3
	} else if len(cookies) > 0 { // it would send a form twice with these
		list := []solverCookie{}
		for _, c := range cookies {
			list = append(list, solverCookie{Name: c.Name, Value: c.Value})
		}
		in["cookies"] = list
	}
	body, err := json.Marshal(in)
	if err != nil {
		return solution{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint("/v1"), bytes.NewReader(body))
	if err != nil {
		return solution{}, fmt.Errorf("FlareSolverr: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Status   string   `json:"status"`
		Message  string   `json:"message"`
		Solution solution `json:"solution"`
	}
	if err := s.do(req, &out); err != nil {
		return solution{}, err
	}
	if out.Status != "ok" {
		return solution{}, fmt.Errorf("FlareSolverr could not pass the Cloudflare check: %s", out.Message)
	}
	return out.Solution, nil
}

// Version asks whether it is there, and which version it is.
func (s *Solver) Version(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint("/"), nil)
	if err != nil {
		return "", fmt.Errorf("FlareSolverr: %w", err)
	}
	var out struct {
		Version string `json:"version"`
	}
	err = s.do(req, &out)
	return out.Version, err
}

func (s *Solver) endpoint(path string) string {
	// Prowlarr wants the address alone, other apps want it with /v1.
	return strings.TrimSuffix(strings.TrimRight(s.URL, "/"), "/v1") + path
}

func (s *Solver) do(req *http.Request, out any) error {
	c := s.HTTP
	if c == nil {
		c = http.DefaultClient // ctx has the time limit
	}
	// A time limit reads the same whether nothing is there or it is still busy
	// with the page, so note whether there was a connection.
	var reached atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { reached.Store(true) },
	}))
	start := time.Now()
	failed := func(err error) error {
		switch {
		case !reached.Load():
			return fmt.Errorf("FlareSolverr can't be reached: %w", err)
		case errors.Is(err, context.DeadlineExceeded):
			return fmt.Errorf("FlareSolverr was still busy after %.0f seconds: %w", time.Since(start).Seconds(), err)
		}
		return fmt.Errorf("FlareSolverr gave no usable answer: %w", err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return failed(err)
	}
	defer resp.Body.Close()
	// What went wrong is in the JSON, also with status 500.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		return failed(fmt.Errorf("%s: %w", resp.Status, err))
	}
	return nil
}

var errChallenge = errors.New("blocked by a Cloudflare check")

// Site is a web site that is read as a browser does, with its cookies. Pages
// behind Cloudflare's check go through the solver. The cookies it gets there
// are tried first the next time, as that is a lot faster.
type Site struct {
	Solver *Solver // nil without one
	HTTP   *http.Client

	once    sync.Once
	client  *http.Client
	solving sync.Mutex // one browser at a time per site

	mu    sync.Mutex
	agent string // the browser the cookies belong to
}

func (s *Site) init() {
	s.once.Do(func() {
		c := *defaultClient
		if s.HTTP != nil {
			c = *s.HTTP
		}
		c.Jar, _ = cookiejar.New(nil)
		s.client = &c
	})
}

func (s *Site) userAgent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agent == "" {
		return browserAgent
	}
	return s.agent
}

// Get reads a page.
func (s *Site) Get(ctx context.Context, u string) (string, error) {
	s.init()
	page, err := s.send(ctx, u, "")
	if !errors.Is(err, errChallenge) || s.Solver == nil {
		return page, err
	}
	s.solving.Lock()
	defer s.solving.Unlock()
	// Another request may have passed the check while this one waited.
	if page, err = s.send(ctx, u, ""); !errors.Is(err, errChallenge) {
		return page, err
	}
	return s.solve(ctx, u, "")
}

// Post sends a form.
func (s *Site) Post(ctx context.Context, u, form string) (string, error) {
	s.init()
	page, err := s.send(ctx, u, form)
	if !errors.Is(err, errChallenge) || s.Solver == nil {
		return page, err
	}
	s.solving.Lock()
	defer s.solving.Unlock()
	return s.solve(ctx, u, form)
}

func (s *Site) solve(ctx context.Context, u, form string) (string, error) {
	at, err := url.Parse(u)
	if err != nil {
		return "", err
	}
	start := time.Now()
	got, err := s.Solver.open(ctx, u, form, s.client.Jar.Cookies(at))
	traceOf(ctx).add(Solve{URL: redact(u), Took: time.Since(start), Err: err})
	if err != nil {
		return "", err
	}
	var cookies []*http.Cookie
	for _, c := range got.Cookies {
		cookies = append(cookies, &http.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path})
	}
	s.client.Jar.SetCookies(at, cookies)
	if got.UserAgent != "" {
		s.mu.Lock()
		s.agent = got.UserAgent
		s.mu.Unlock()
	}
	if isChallenge([]byte(got.Response)) {
		return "", errChallenge
	}
	if got.Status >= 400 {
		return "", fmt.Errorf("%s: %d %s", redact(u), got.Status, http.StatusText(got.Status))
	}
	return got.Response, nil
}

// send does one request, a POST when there is a form.
func (s *Site) send(ctx context.Context, u, form string) (string, error) {
	method, in := http.MethodGet, io.Reader(nil)
	if form != "" {
		method, in = http.MethodPost, strings.NewReader(form)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, in)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", s.userAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if form != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	if resp.Header.Get("Cf-Mitigated") == "challenge" || isChallenge(body) {
		return "", errChallenge
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", redact(u), resp.Status)
	}
	if !utf8.Valid(body) {
		// Russian sites still use windows-1251.
		return charmap.Windows1251.NewDecoder().String(string(body))
	}
	return string(body), nil
}

// isChallenge spots a Cloudflare interstitial instead of real content.
func isChallenge(body []byte) bool {
	s := string(body[:min(len(body), 4096)])
	return strings.Contains(s, "<title>Just a moment...</title>") || strings.Contains(s, "cf-chl-")
}
