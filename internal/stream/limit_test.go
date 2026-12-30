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
	a, b := e.speed.start(set)
	for _, x := range []struct {
		name             string
		downKB, upKB     int
		too              bool
		qDown, qUp       int64
		fails            error
		wantDown, wantUp rate.Limit
	}{
		{"none", 0, 512, true, 0, 0, nil, rate.Inf, 512 * kb},
		{"its own", 3000, 512, true, 0, 0, nil, 3000 * kb, 512 * kb},
		{"qBittorrent's", 0, 512, true, 2000 * kb, 100 * kb, nil, 2000 * kb, 100 * kb},
		{"qBittorrent can't be reached", 0, 512, true, 0, 0, errors.New("no"), 2000 * kb, 100 * kb},
		{"the lowest", 1000, 50, true, 2000 * kb, 100 * kb, nil, 1000 * kb, 50 * kb},
		{"not qBittorrent's", 0, 512, false, 2000 * kb, 100 * kb, nil, rate.Inf, 512 * kb},
		{"no upload", 0, 0, true, 0, 0, nil, rate.Inf, 1},
	} {
		set, down, up, fails = config.Stream{DownloadKB: x.downKB, UploadKB: x.upKB, QBittorrentLimits: x.too}, x.qDown, x.qUp, x.fails
		e.limit(e.speed.now())
		if a.Limit() != x.wantDown || b.Limit() != x.wantUp {
			t.Errorf("%s: %v down, %v up", x.name, a.Limit(), b.Limit())
		}
	}
}
