package jellyfin

import "testing"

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
