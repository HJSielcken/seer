package play

import (
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/jellyfin"
)

// Another wrapping alone is no loss, and must not read like one.
func TestOnlyAnotherKindOfFile(t *testing.T) {
	address := "/videos/x/master.m3u8?SegmentContainer=mp4&AudioCodec=eac3&TranscodeReasons=ContainerNotSupported,AudioCodecNotSupported"
	d := details(jellyfin.Source{Container: "mkv"}, 0, address, "container")
	if !slices.Equal(d.Reasons, []Reason{onlyFile}) || d.Sent.Container != "HLS, MP4" {
		t.Errorf("details = %+v", d)
	}
}
