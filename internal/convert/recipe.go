package convert

import (
	"fmt"
	"strconv"
)

// recipe is a way to make a video. When ffmpeg fails with one before there is any video, the
// next is tried.
type recipe struct {
	name string
	// input is what comes before the file, and picture what happens to it.
	input   []string
	picture []string
}

const (
	onChip     = "graphics chip"
	halfOnChip = "graphics chip, colours on the processor"
	onCPU      = "processor"
	asItIs     = "as it is"
)

func (e *Engine) recipes(w Want) []recipe {
	if w.CopyPicture {
		tag := []string{"-c:v", "copy"}
		if w.Tag != "" {
			tag = append(tag, "-tag:v", w.Tag, "-strict", "unofficial")
		}
		out := []recipe{{name: asItIs, picture: tag}}
		if w.PlainHDR {
			// An older ffmpeg doesn't know how, and most players skip what they don't know.
			out = append([]recipe{{name: asItIs + ", without Dolby Vision", picture: append([]string{"-bsf:v", "dovi_rpu=strip=1"}, tag...)}}, out...)
		}
		return out
	}
	c := e.Chip()
	keys := []string{"-force_key_frames", fmt.Sprintf("expr:if(isnan(prev_forced_t),1,gt(floor((t+0.001)/%[1]g),floor((prev_forced_t+0.001)/%[1]g)))", pieceTime)}
	size := fmt.Sprintf("w=%d:h=%d", w.Width, w.Height)
	plain := "zscale=t=linear:npl=100,format=gbrpf32le,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:p=bt709:r=tv,"
	if c.tonemapx {
		plain = "tonemapx=tonemap=bt2390:desat=0:peak=100:t=bt709:m=bt709:p=bt709:format=yuv420p,"
	}
	if w.Colours == "" {
		plain = ""
	}
	var out []recipe
	if c.Device != "" {
		if w.Colours == "" {
			out = append(out, recipe{onChip, append(c.open(), c.decode()...), []string{"-vf", c.upload(w.TenBit) + ",scale_vaapi=" + size + ":format=nv12"}})
		} else {
			if w.Colours == "HDR10" {
				// A bit brighter first, or it gets too dark.
				out = append(out, recipe{onChip, append(c.open(), c.decode()...),
					[]string{"-vf", c.upload(true) + ",scale_vaapi=" + size + ":format=p010:extra_hw_frames=24,procamp_vaapi=b=16:c=1:extra_hw_frames=16,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709:extra_hw_frames=32"}})
			}
			out = append(out, recipe{halfOnChip, append(c.open(), c.decode()...),
				[]string{"-vf", c.upload(true) + ",scale_vaapi=" + size + ":format=p010,hwdownload,format=p010," + plain + "format=nv12,hwupload"}})
		}
		for i := range out {
			out[i].picture = append(append(out[i].picture, c.encoder(w.Bits)...), keys...)
		}
	}
	soft := []string{"-vf", "scale=" + size + ":flags=fast_bilinear," + plain + "format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "21",
		"-maxrate", strconv.Itoa(w.Bits * 5 / 4), "-bufsize", strconv.Itoa(w.Bits * 2), "-profile:v", "high"}
	out = append(out, recipe{onCPU, nil, append(soft, keys...)})
	e.mu.Lock()
	defer e.mu.Unlock()
	// What failed before goes last.
	var good, bad []recipe
	for _, r := range out {
		if e.broken[r.name+w.Colours] {
			bad = append(bad, r)
		} else {
			good = append(good, r)
		}
	}
	return append(good, bad...)
}

// failed remembers that a way didn't work where another did.
func (e *Engine) failed(w Want, r recipe) {
	if w.CopyPicture || r.name == onCPU {
		return
	}
	e.mu.Lock()
	if e.broken == nil {
		e.broken = map[string]bool{}
	}
	e.broken[r.name+w.Colours] = true
	e.mu.Unlock()
}

// Formats are the kinds of file that ffmpeg may open, so that a video can't make it open
// anything else.
const Formats = "matroska,mov,avi,mpegts,asf,mpeg,flv"

// args is the whole command, from a time on.
func (r recipe) args(w Want, from float64) []string {
	a := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	a = append(a, r.input...)
	if from > 0 {
		if w.CopyPicture {
			// ffmpeg looks a bit earlier than asked, so that it doesn't miss a picture. This
			// has it find the one that is meant, and not the one before.
			from += .2
			a = append(a, "-noaccurate_seek")
		}
		a = append(a, "-ss", strconv.FormatFloat(from, 'f', 3, 64))
	}
	a = append(a, "-copyts", "-protocol_whitelist", "http,tcp", "-format_whitelist", Formats, "-i", w.Input, "-map", fmt.Sprintf("0:%d", w.Video))
	if w.Audio >= 0 {
		a = append(a, "-map", fmt.Sprintf("0:%d", w.Audio))
		if w.CopySound {
			a = append(a, "-c:a", "copy")
		} else {
			a = append(a, "-c:a", "aac", "-ac", strconv.Itoa(w.Channels), "-ar", "48000", "-b:a", fmt.Sprintf("%dk", 96*w.Channels))
		}
	}
	a = append(a, r.picture...)
	return append(a, "-map_metadata", "-1", "-map_chapters", "-1", "-max_muxing_queue_size", "4096", "-avoid_negative_ts", "disabled",
		"-f", "mp4", "-movflags", "+frag_keyframe+empty_moov+default_base_moof+delay_moov+frag_discont+negative_cts_offsets", "pipe:1")
}
