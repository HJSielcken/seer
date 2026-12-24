package play

import (
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

// It names the kind of file, and not the sound that stays as it is.
func TestRepacked(t *testing.T) {
	address := "/videos/x/master.m3u8?SegmentContainer=mp4&AudioCodec=eac3&TranscodeReasons=ContainerNotSupported,AudioCodecNotSupported"
	d := details(jellyfin.Source{Container: "mkv"}, 0, address, "container", "Living room")
	if !slices.Equal(d.Reasons, []Reason{{"ContainerNotSupported", "Living room doesn't play MKV files"}}) || d.Sent.Container != "HLS, MP4" {
		t.Errorf("details = %+v", d)
	}
}
