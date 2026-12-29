package jellyfin

import (
	"strings"
	"testing"
	"time"
)

func TestWords(t *testing.T) {
	for want, s := range map[string]Stream{
		"HEVC Main 10, 3840 × 1608, Dolby Vision 8.1 with HDR10": {Type: "Video", Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 1608,
			VideoRangeType: "DOVIWithHDR10", VideoDoViTitle: "Dolby Vision Profile 8.1 (HDR10)"},
		"HEVC, HDR10+":                       {Type: "Video", Codec: "hevc", VideoRangeType: "HDR10Plus"},
		"H.264 High, 1920 × 1080, SDR":       {Type: "Video", Codec: "h264", Profile: "High", Width: 1920, Height: 1080, VideoRangeType: "SDR"},
		"AV1":                                {Type: "Video", Codec: "av1", VideoRangeType: "Unknown"},
		"Dolby Digital Plus with Atmos, 5.1": {Type: "Audio", Codec: "eac3", Profile: "Dolby Digital Plus + Dolby Atmos", ChannelLayout: "5.1(side)", Channels: 6},
		"DTS-HD MA, 7.1":                     {Type: "Audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 8},
		"AAC, Stereo":                        {Type: "Audio", Codec: "aac", Profile: "LC", ChannelLayout: "stereo", Channels: 2},
		"PCM, Mono":                          {Type: "Audio", Codec: "pcm_s16le", Channels: 1},
		"PGS":                                {Type: "Subtitle", Codec: "PGSSUB"},
		"XYZ":                                {Type: "Subtitle", Codec: "xyz"},
	} {
		if got := s.Words(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestLastFirst(t *testing.T) {
	item := func(id, series, day string) Item {
		it := Item{ID: id, SeriesID: series}
		if day != "" {
			at, err := time.Parse(time.DateOnly, day)
			if err != nil {
				t.Fatal(err)
			}
			it.UserData.LastPlayedDate = Time{Time: at}
		}
		return it
	}
	got := lastFirst(
		[]Item{item("dexter 1", "dexter", "2026-12-29"), item("godzilla", "", "2026-12-27"), item("severance 1", "severance", "2026-01-12")},
		// The terror was only ticked as watched. That slow horses was opened doesn't count.
		[]Item{item("wire 10", "wire", ""), item("terror 1", "terror", ""), item("horses 1", "horses", "2026-12-28"), item("svu 2", "svu", "")},
		[]Item{item("wire 9", "wire", "2026-12-28"), item("svu 1", "svu", "2026-12-24"), item("wire 8", "wire", "2026-12-26"), item("terror 0", "terror", "")},
	)
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	if want := "dexter 1, wire 10, godzilla, svu 2, severance 1, terror 1, horses 1"; strings.Join(ids, ", ") != want {
		t.Errorf("got %s, not %s", strings.Join(ids, ", "), want)
	}
}
