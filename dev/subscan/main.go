// Command subscan tries the hearing-impaired rules on a library: it reads the
// .srt files and subtitle tracks below the given folders and prints what the
// rules take out and what they may have missed. It changes nothing.
//
//	go run ./dev/subscan [-lang en] [-n 40] /data/Movies /data/Series
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/HJSielcken/seer/internal/subs"
)

// Lines that still look like they hold a tag after cleaning.
var suspects = []struct {
	name string
	re   *regexp.Regexp
}{
	{"bracket", regexp.MustCompile(`[\[\]()【】（）［］]`)},
	{"music", regexp.MustCompile(`[♪♫♬♩¶#]`)},
	{"star or tilde", regexp.MustCompile(`[*~]`)},
	{"name with colon", regexp.MustCompile(`^(?:<[^>]*>|[-–—\s])*[\p{L}\p{N}][\p{L}\p{N} .,'’&-]{0,30}:(?:\s|$|<)`)},
	{"all capitals", regexp.MustCompile(`^(?:<[^>]*>|[-–—\s])*\p{Lu}[\p{Lu} ,.'’-]{5,}(?:<[^>]*>)*$`)},
}

type samples struct {
	count map[string]int
	from  map[string]string
}

func (s *samples) add(text, file string) {
	if s.count == nil {
		s.count, s.from = map[string]int{}, map[string]string{}
	}
	if s.count[text]++; s.from[text] == "" {
		s.from[text] = file
	}
}

func (s *samples) print(title string, n int) {
	keys := make([]string, 0, len(s.count))
	total := 0
	for k, c := range s.count {
		keys = append(keys, k)
		total += c
	}
	sort.Slice(keys, func(i, j int) bool {
		if s.count[keys[i]] != s.count[keys[j]] {
			return s.count[keys[i]] > s.count[keys[j]]
		}
		return keys[i] < keys[j]
	})
	fmt.Printf("\n== %s: %d, %d different\n", title, total, len(keys))
	for _, k := range keys[:min(n, len(keys))] {
		fmt.Printf("%5d  %q  (%s)\n", s.count[k], k, s.from[k])
	}
}

func main() {
	lang := flag.String("lang", "en", "language of the tracks inside videos")
	n := flag.Int("n", 40, "examples per kind")
	slow := flag.Bool("slow", false, "also read tracks without an index, going through the whole video")
	flag.Parse()

	var left [5]samples
	var names, other samples
	var files, tagged, hi, cueCount, tagCount int
	skipped := samples{}
	check := func(file string, cues []subs.Cue) {
		here := 0
		for _, c := range cues {
			clean, parts := subs.StripHI(c.Text)
			if parts != nil {
				here++
			}
			for _, p := range parts {
				t := strings.TrimSpace(p.Text)
				if !p.Removed || t == "" || t == "-" {
					continue
				}
				if strings.HasSuffix(t, ":") {
					names.add(t, file)
				} else if !strings.HasPrefix(t, "[") && !strings.HasPrefix(t, "(") {
					other.add(t, file)
				}
			}
			for _, l := range strings.Split(clean, "\n") {
				for i, s := range suspects {
					if s.re.MatchString(l) {
						left[i].add(l, file)
						break
					}
				}
			}
		}
		files++
		cueCount += len(cues)
		tagCount += here
		if here > 0 {
			tagged++
		}
		isHI := subs.IsHI(here, len(cues))
		if isHI {
			hi++
		}
		fmt.Printf("%5d of %5d tagged  hi=%-5v  %s\n", here, len(cues), isHI, file)
	}

	ctx := context.Background()
	for _, root := range flag.Args() {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := filepath.Base(path)
			var tracks []subs.Track
			switch strings.ToLower(filepath.Ext(path)) {
			case ".srt":
				if data, err := os.ReadFile(path); err == nil {
					check(name, subs.ParseSRT(data))
				}
				return nil
			case ".mkv", ".webm":
				tracks, err = subs.MKVSubtitleTracks(path)
			case ".mp4", ".m4v", ".mov":
				tracks, err = subs.MP4SubtitleTracks(path)
			default:
				return nil
			}
			if err != nil {
				skipped.add("can't read tracks: "+err.Error(), name)
			}
			for _, t := range tracks {
				if t.Forced || !subs.SameLanguage(t.Language, *lang) {
					continue
				}
				var cues []subs.Cue
				start := time.Now()
				switch {
				case t.Codec == "tx3g":
					cues, err = subs.MP4Text(ctx, path, t)
				case *slow:
					cues, err = subs.MKVText(ctx, path, t, nil)
				default:
					cues, err = subs.MKVIndexedText(ctx, path, t)
				}
				if err != nil {
					skipped.add(t.Codec+": "+err.Error(), name)
					continue
				}
				check(fmt.Sprintf("%s [track %q, marked hi=%v, read in %v]", name, t.Name, t.MarkedHI(), time.Since(start).Round(time.Millisecond)), cues)
			}
			return nil
		})
	}
	fmt.Printf("\n%d subtitles, %d with tags, %d counted as for the hearing-impaired; %d of %d cues tagged\n", files, tagged, hi, tagCount, cueCount)
	skipped.print("not read", 20)
	for i, s := range suspects {
		left[i].print("maybe missed, "+s.name, *n)
	}
	names.print("names taken out", *n*2)
	other.print("other text taken out", *n)
}
