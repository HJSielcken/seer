package stream

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"golang.org/x/time/rate"

	"github.com/HJSielcken/seer/internal/config"
)

func TestLimits(t *testing.T) {
	const kb = 1 << 10
	set, down, up, fails := config.Stream{}, int64(0), int64(0), error(nil)
	e := &Engine{Log: slog.New(slog.DiscardHandler), Settings: func() config.Stream { return set },
		Limits: func(context.Context) (int64, int64, error) { return down, up, fails }}
	a, b := e.speed.start()
	for _, x := range []struct {
		name             string
		on               bool
		qDown, qUp       int64
		fails            error
		wantDown, wantUp rate.Limit
	}{
		{"none", true, 0, 0, nil, rate.Inf, uploadMost},
		{"qBittorrent's", true, 2000 * kb, 100 * kb, nil, 2000 * kb, 100 * kb},
		{"qBittorrent can't be reached", true, 0, 0, errors.New("no"), 2000 * kb, 100 * kb},
		{"a high one", true, 9000 * kb, 9000 * kb, nil, 9000 * kb, uploadMost},
		{"off", false, 2000 * kb, 100 * kb, nil, rate.Inf, uploadMost},
	} {
		set, down, up, fails = config.Stream{QBittorrentLimits: x.on}, x.qDown, x.qUp, x.fails
		e.limit(e.speed.now())
		if a.Limit() != x.wantDown || b.Limit() != x.wantUp {
			t.Errorf("%s: %v down, %v up", x.name, a.Limit(), b.Limit())
		}
	}
}
