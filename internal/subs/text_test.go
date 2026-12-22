package subs

import (
	"context"
	"testing"
)

// The files in testdata hold the same two subtitles: indexed.mkv with an
// index and compression (mkvmerge), live.mkv without index and with clusters
// of unknown size, and text.mp4 (both ffmpeg).
func TestReadTextTracks(t *testing.T) {
	for _, name := range []string{"indexed.mkv", "live.mkv", "text.mp4"} {
		path := "testdata/" + name
		var (
			tracks []Track
			cues   []Cue
			err    error
		)
		if name == "text.mp4" {
			if tracks, err = MP4SubtitleTracks(path); err == nil && len(tracks) == 1 {
				cues, err = MP4Text(context.Background(), path, tracks[0])
			}
		} else if tracks, err = MKVSubtitleTracks(path); err == nil && len(tracks) == 1 {
			cues, err = MKVText(context.Background(), path, tracks[0], nil)
		}
		if err != nil || len(cues) != 2 {
			t.Errorf("%s: %v, tracks %+v, cues %+v", name, err, tracks, cues)
			continue
		}
		if cues[0] != (Cue{Timing: "00:00:01,000 --> 00:00:02,000", Text: "[DOOR CREAKS]\nHello é"}) ||
			cues[1] != (Cue{Timing: "00:00:03,500 --> 00:00:04,000", Text: "JOHN: Hi."}) {
			t.Errorf("%s: %+v", name, cues)
		}
		if name == "indexed.mkv" && !tracks[0].MarkedHI() {
			t.Errorf("%s is not marked as for the hearing-impaired: %+v", name, tracks[0])
		}
	}
	if _, err := MKVIndexedText(context.Background(), "testdata/live.mkv", Track{Codec: "S_TEXT/UTF8", number: 1}); err != ErrNoIndex {
		t.Errorf("without an index: %v", err)
	}
	if cues, err := MKVIndexedText(context.Background(), "testdata/indexed.mkv", Track{Codec: "S_TEXT/UTF8", number: 1, encoding: contentEncoding{kind: encodingZlib}}); err != nil || len(cues) != 2 {
		t.Errorf("with an index: %+v %v", cues, err)
	}
	if _, err := MKVText(context.Background(), "testdata/live.mkv", Track{Codec: "S_HDMV/PGS"}, nil); err != ErrNotText {
		t.Errorf("pictures: %v", err)
	}
}

func TestMarkedHI(t *testing.T) {
	for name, want := range map[string]bool{"English SDH": true, "English (CC)": true, "English SRT [SDH Stripped]": false,
		"English": false, "Non-SDH": false, "This": false} {
		if got := (Track{Name: name}).MarkedHI(); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}
