package core

import (
	"fmt"
	"testing"
)

func TestReleaseOf(t *testing.T) {
	for _, c := range []struct{ kind, detail, want string }{
		{EventGrabbed, "S27E15 · Law and Order Special Victims Unit S27E15 Thirsty 720p AMZN WEB-DL DDP5 1 H 264-NTb · EZTV",
			"Law and Order Special Victims Unit S27E15 Thirsty 720p AMZN WEB-DL DDP5 1 H 264-NTb|27|[15]|720p|webdl|EZTV"},
		{EventGrabbed, "S01 · Law and Order SVU S01 1080p WEBRip x264-NTb[rartv] · LimeTorrents · replaces what you have",
			"Law and Order SVU S01 1080p WEBRip x264-NTb[rartv]|1|[]|1080p|webrip|LimeTorrents · replaces what you have"},
		{EventGrabbed, "Emma (1996) (1080p BluRay x265 HEVC 10bit AAC 2 0 Tigole · LimeTorrents",
			"Emma (1996) (1080p BluRay x265 HEVC 10bit AAC 2 0 Tigole|-|[]|1080p|bluray|LimeTorrents"},
		{EventImported, "S05 · Slow.Horses.S05E01E02.1080p.WEB-DL", "Slow.Horses.S05E01E02.1080p.WEB-DL|5|[1 2]|1080p|webdl|"},
		{EventFailed, "Star Wars: Andor S01E03 1080p WEB-DL: import failed: rename: no space left",
			"Star Wars: Andor S01E03 1080p WEB-DL|1|[3]|1080p|webdl|import failed: rename: no space left"},
		{EventFailed, "Arrival.2016.1080p.BluRay: stalled for 5 checks · the file you have stays",
			"Arrival.2016.1080p.BluRay|-|[]|1080p|bluray|stalled for 5 checks · the file you have stays"},
		{EventFailed, "Star Wars: Andor S01E03 1080p WEB-DL: Can't add this to the library: rename: no space left",
			"Star Wars: Andor S01E03 1080p WEB-DL|1|[3]|1080p|webdl|Can't add this to the library: rename: no space left"},
		{EventFailed, "Arrival.2016.1080p.BluRay: No progress for 15 minutes · the file you have stays",
			"Arrival.2016.1080p.BluRay|-|[]|1080p|bluray|No progress for 15 minutes · the file you have stays"},
		{EventFailed, "Arrival.2016.1080p.BluRay: qBittorrent can't find the files",
			"Arrival.2016.1080p.BluRay|-|[]|1080p|bluray|qBittorrent can't find the files"},
		{EventFailed, "Arrival.2016.1080p.BluRay: Contains a blocked file: a.exe",
			"Arrival.2016.1080p.BluRay|-|[]|1080p|bluray|Contains a blocked file: a.exe"},
		{EventCancelled, "S01E02 · Slow.Horses.S01E02.720p.WEB-DL · by harmen", "Slow.Horses.S01E02.720p.WEB-DL|1|[2]|720p|webdl|by harmen"},
		{EventRemoved, "Arrival.2016.1080p.BluRay is no longer in qBittorrent", "Arrival.2016.1080p.BluRay|-|[]|1080p|bluray|"},
	} {
		r := releaseOf(c.kind, c.detail)
		season := "-"
		if r.Season != nil {
			season = fmt.Sprint(*r.Season)
		}
		if got := fmt.Sprintf("%s|%s|%v|%s|%s|%s", r.Name, season, r.Episodes, r.Resolution, r.Source, r.Note); got != c.want {
			t.Errorf("%s %q\n got %s\nwant %s", c.kind, c.detail, got, c.want)
		}
	}
	if r := releaseOf(EventRequested, "first season · by harmen"); r != nil {
		t.Errorf("a request has no release, got %+v", r)
	}
}
