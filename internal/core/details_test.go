package core

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFileDetails(t *testing.T) {
	w := newWire(t)
	ctx := context.Background()
	details := func(i int) FileDetails {
		t.Helper()
		f, err := w.svc.Store.File(ctx, w.ids[i])
		if err != nil {
			t.Fatal(err)
		}
		d, err := w.svc.FileDetails(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := details(0); d.Problem == "" || d.Size != 1000 || d.Path != w.paths[0] {
		t.Fatalf("without jellyfin: %+v", d)
	}

	lib := filepath.Dir(filepath.Dir(w.series))
	source := func(path, codec string) map[string]any {
		return map[string]any{"Path": "/media" + path[len(lib):], "Container": "mkv", "RunTimeTicks": 36000000000, "Bitrate": 8000000,
			"MediaStreams": []map[string]any{
				{"Type": "Video", "Codec": codec, "Width": 1920, "Height": 1080, "VideoRangeType": "SDR", "RealFrameRate": 23.976},
				{"Type": "Audio", "Codec": "eac3", "Channels": 6, "Language": "eng", "IsDefault": true},
				{"Type": "Subtitle", "Codec": "PGSSUB", "Language": "dut", "IsForced": true},
				{"Type": "EmbeddedImage", "Codec": "mjpeg"},
			}}
	}
	withJellyfin(t, w.svc, lib, map[string][]map[string]any{
		"Series": {{"Id": "wire", "ProviderIds": map[string]string{"Tmdb": "1438"}}},
		// The second one is probed, the third isn't there.
		"Episode": {
			{"Id": "e1", "MediaSources": []any{source(w.paths[0], "hevc")}},
			{"Id": "e3", "MediaSources": []any{source(w.paths[1], "h264")}},
		},
	})
	// Not synced yet, so it is found by its TMDB id.
	d := details(1)
	if d.Problem != "" || d.Container != "mkv" || d.Duration != 3600 || d.BitRate != 8000000 || len(d.Video) != 1 || len(d.Audio) != 1 || len(d.Subtitles) != 1 {
		t.Fatalf("%+v", d)
	}
	if v, a, s := d.Video[0], d.Audio[0], d.Subtitles[0]; v.Codec != "H.264" || v.FrameRate != 23.976 || a.Channels != "5.1" || !a.Default ||
		s.Codec != "PGS" || !s.Forced || !s.Picture {
		t.Fatalf("%+v", d)
	}
	if err := w.svc.Store.SetMediaFile(ctx, w.id, false, "wire"); err != nil {
		t.Fatal(err)
	}
	if d := details(0); len(d.Video) != 1 || d.Video[0].Codec != "HEVC" {
		t.Fatalf("%+v", d)
	}
	if d := details(2); d.Problem == "" || len(d.Video) != 0 {
		t.Fatalf("not in jellyfin: %+v", d)
	}
}
