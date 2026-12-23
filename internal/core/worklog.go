package core

import (
	"cmp"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/release"
	"github.com/HJSielcken/seer/internal/store"
)

const (
	slowJob  = 10 * time.Second // downloads aren't looked at meanwhile
	slowCall = 3 * time.Second
	// Smaller files, such as subtitles, are copied without a word.
	bigFile = 50 << 20
)

// timed runs a background job, and logs it when it took long.
func (s *Service) timed(name string, job func()) {
	start := time.Now()
	job()
	if took := time.Since(start); took >= slowJob {
		s.Log.Info("background job took long", "job", name, "seconds", inSeconds(took))
	}
}

// slowCalls logs the calls to a service that take long, without their query,
// as that can hold a key.
type slowCalls struct {
	s     *Service
	name  string
	after time.Duration
}

func (c slowCalls) RoundTrip(r *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := http.DefaultTransport.RoundTrip(r)
	if took := time.Since(start); took >= c.after {
		attrs := []any{"service", c.name, "method", r.Method, "path", r.URL.Path, "seconds", inSeconds(took)}
		if err != nil {
			attrs = append(attrs, "err", err)
		} else {
			attrs = append(attrs, "status", resp.StatusCode)
		}
		c.s.Log.Info("slow answer", attrs...)
	}
	return resp, err
}

// whyNot tells for the log why none of these releases was taken: the reasons
// that turned down most of them, and what was wrong with the best one.
func whyNot(scored []release.Scored) []any {
	if len(scored) == 0 {
		return nil
	}
	count := map[string]int{}
	for _, sc := range scored {
		for _, why := range sc.Rejected {
			why, _, _ = strings.Cut(why, " (") // too big (12.3 GB per hour)
			count[why]++
		}
	}
	reasons := make([]string, 0, len(count))
	for why := range count {
		reasons = append(reasons, why)
	}
	slices.SortFunc(reasons, func(a, b string) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), strings.Compare(a, b))
	})
	for i, why := range reasons {
		reasons[i] = fmt.Sprintf("%d %s", count[why], why)
	}
	// The one with the fewest things wrong.
	near := slices.MinFunc(scored, func(a, b release.Scored) int { return cmp.Compare(len(a.Rejected), len(b.Rejected)) })
	return []any{"reasons", strings.Join(reasons[:min(len(reasons), 4)], ", "),
		"closest", near.Title, "because", strings.Join(near.Rejected, ", ")}
}

// skipBook remembers why titles aren't searched, so each round doesn't log the
// same again.
type skipBook struct {
	mu sync.Mutex
	m  map[int64]string
}

// skipped logs why a title isn't searched now, when that changed; "" means it is.
func (s *Service) skipped(m store.Media, why string) {
	s.skips.mu.Lock()
	was := s.skips.m[m.ID]
	if s.skips.m == nil {
		s.skips.m = map[int64]string{}
	}
	if s.skips.m[m.ID] = why; why == "" {
		delete(s.skips.m, m.ID)
	}
	s.skips.mu.Unlock()
	if why != "" && why != was {
		s.Log.Info("not searched now", "media", m.Title, "why", why)
	}
}

// putFile puts a file in the library with a hard link, or logs why it had to
// be copied: that takes long, and the disk space twice.
func (s *Service) putFile(src, dst string) error {
	start := time.Now()
	noLink, err := linkOrCopy(src, dst)
	if err != nil || noLink == nil {
		return err
	}
	if fi, serr := os.Stat(dst); serr == nil && fi.Size() >= bigFile {
		s.Log.Info("copied a file, as it couldn't be linked", "file", dst, "size", gigabytes(uint64(fi.Size())),
			"seconds", inSeconds(time.Since(start)), "why", noLink)
	}
	return nil
}

// changedSettings names the settings that differ, never what is in them.
func changedSettings(old, new config.Settings) []string {
	a, b := reflect.ValueOf(old), reflect.ValueOf(new)
	var out []string
	for i := range a.NumField() {
		if !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
			name, _, _ := strings.Cut(a.Type().Field(i).Tag.Get("json"), ",")
			out = append(out, name)
		}
	}
	return out
}
