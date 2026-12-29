package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func TestMCPSubtitles(t *testing.T) {
	m := newMCP(t)
	ctx := context.Background()
	media := store.Media{Type: "tv", TMDBID: 1438, Title: "The Wire", Year: 2002}
	if err := m.svc.Store.UpsertMedia(ctx, &media); err != nil {
		t.Fatal(err)
	}
	srt := func(ep int) string { return filepath.Join(m.library, fmt.Sprintf("The.Wire.S01E%02d.en.srt", ep)) }
	const original = "1\n00:00:01,000 --> 00:00:02,000\nmcnulty and bunk\n\n2\n00:00:03,000 --> 00:00:04,000\n<i>i sleep in a bunk.</i>\n\n3\n00:00:05,000 --> 00:00:06,000\nSubs by nobody\n"
	for ep := 1; ep <= 3; ep++ {
		one, e := 1, ep
		f := store.File{MediaID: media.ID, Season: &one, Episode: &e, Path: strings.TrimSuffix(srt(ep), ".en.srt") + ".mkv"}
		if err := m.svc.Store.AddFile(ctx, &f); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.Path, []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
		if ep < 3 { // the third has none
			if err := os.WriteFile(srt(ep), []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := m.session()
	do := func(tool string, bad bool, args map[string]any) (map[string]any, string) {
		t.Helper()
		args["mediaId"] = media.ID
		out, text, isErr := call(t, s, tool, args)
		if isErr != bad {
			t.Fatalf("%s %v: %s", tool, args, text)
		}
		return out, text
	}
	file := func(ep int) string {
		b, _ := os.ReadFile(srt(ep))
		return string(b)
	}
	first := func(out map[string]any) map[string]any { return out["subtitles"].([]any)[0].(map[string]any) }

	do("read_subtitle", true, map[string]any{})
	do("read_subtitle", true, map[string]any{"season": 1})
	do("read_subtitle", true, map[string]any{"season": 2, "episode": 1})
	if _, text := do("read_subtitle", false, map[string]any{"season": 1, "text": "MCNULTY"}); strings.Count(text, "mcnulty and bunk") != 2 || !strings.Contains(text, `"fileId":3,"error"`) {
		t.Error(text)
	}
	out, text1 := do("read_subtitle", false, map[string]any{"season": 1, "episode": 1, "limit": 2})
	if first(out)["next"] != float64(3) || !strings.Contains(text1, `2 [00:00:03] <i>i sleep in a bunk.</i>`) {
		t.Error(text1)
	}
	version := first(out)["version"]

	names := []any{map[string]any{"find": "mcnulty", "to": "McNulty"}, map[string]any{"find": "i", "to": "I"}}
	if out, text := do("edit_subtitle", false, map[string]any{"season": 1, "replace": names, "preview": true}); out["changed"] != float64(4) || !strings.Contains(text, "mcnulty and bunk → McNulty and bunk") {
		t.Error(text)
	}
	if strings.Contains(file(1), "McNulty") {
		t.Error("a preview wrote")
	}
	if out, text := do("edit_subtitle", false, map[string]any{"season": 1, "replace": names}); out["changed"] != float64(4) || !strings.Contains(text, "1 files gave an error") {
		t.Error(text)
	}
	if !strings.Contains(file(2), "McNulty and bunk") || !strings.Contains(file(2), "<i>I sleep in a bunk.</i>") {
		t.Error(file(2))
	}

	lines := []any{map[string]any{"line": 1, "text": "McNulty\nand Bunk"}, map[string]any{"line": 3, "text": ""}}
	do("edit_subtitle", true, map[string]any{"season": 1, "lines": lines, "version": version})
	do("edit_subtitle", true, map[string]any{"season": 1, "episode": 1, "lines": lines})
	if out, text := do("edit_subtitle", false, map[string]any{"season": 1, "episode": 1, "lines": lines, "version": version}); out["changed"] != nil || !strings.Contains(text, "has changed since") {
		t.Error("an old version passes", text)
	}
	out, _ = do("read_subtitle", false, map[string]any{"season": 1, "episode": 1})
	out, text2 := do("edit_subtitle", false, map[string]any{"season": 1, "episode": 1, "lines": lines, "version": first(out)["version"]})
	if out["changed"] != float64(2) || first(out)["totalLines"] != float64(2) || !strings.Contains(file(1), "McNulty\nand Bunk") || strings.Contains(file(1), "nobody") {
		t.Error(text2, file(1))
	}
	do("edit_subtitle", true, map[string]any{"season": 1, "replace": []any{map[string]any{"find": "bunk", "to": "[hidden]"}}})

	// A complete file, there and back.
	out, _ = do("read_subtitle", false, map[string]any{"season": 1, "episode": 2, "srt": true})
	srt2, v2 := first(out)["srt"].(string), first(out)["version"]
	if srt2 != file(2) {
		t.Errorf("%q", srt2)
	}
	do("read_subtitle", true, map[string]any{"season": 1, "srt": true})
	later := strings.ReplaceAll(srt2, "00:00:0", "00:01:0") + "\n9\n00:02:00,000 --> 00:02:01,000\nnew\n"
	write := func(bad bool, srt string, more map[string]any) (map[string]any, string) {
		t.Helper()
		args := map[string]any{"season": 1, "episode": 2, "srt": srt, "version": v2}
		for k, v := range more {
			args[k] = v
		}
		return do("write_subtitle", bad, args)
	}
	write(true, later, map[string]any{"version": "old"})
	write(true, "nothing", nil)
	write(true, "1\n00:00:01,000 --> 00:00:02,000\nthe rest is missing\n", nil)
	write(true, strings.Replace(later, "--> 00:02:01", "--> 00:01:59", 1), nil)
	write(true, later, map[string]any{"from": 2, "to": 9})
	out, text3 := write(false, later, nil)
	if first(out)["totalLines"] != float64(4) || !strings.Contains(file(2), "4\n00:02:00,000 --> 00:02:01,000\nnew") || strings.Contains(file(2), "00:00:01") {
		t.Error(text3, file(2))
	}
	v2 = first(out)["version"]
	write(false, "00:01:03,000 --> 00:01:04,000\ntwo\n", map[string]any{"from": 2, "to": 2})
	if !strings.Contains(file(2), "2\n00:01:03,000 --> 00:01:04,000\ntwo\n\n3\n") {
		t.Error(file(2))
	}

	if _, text := do("restore_subtitle", false, map[string]any{"season": 1}); !strings.Contains(text, "Restored 2 of 3") || file(1) != original || file(2) != original {
		t.Error(text, file(1))
	}
}

// wire makes a season on disk: files are by their name, and those that are videos
// go in the library as the episode in it.
func wire(t *testing.T, m *mcpTest, files map[string]string) (do func(tool string, bad bool, args map[string]any) (map[string]any, string), read func(name string) string) {
	t.Helper()
	ctx := context.Background()
	media := store.Media{Type: "tv", TMDBID: 1438, Title: "The Wire", Year: 2002}
	if err := m.svc.Store.UpsertMedia(ctx, &media); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(m.library, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		var ep int
		if strings.HasSuffix(name, ".srt") {
			continue
		} else if _, err := fmt.Sscanf(name, "e%d", &ep); err != nil {
			t.Fatal(err)
		}
		one := 1
		if err := m.svc.Store.AddFile(ctx, &store.File{MediaID: media.ID, Season: &one, Episode: &ep, Path: path}); err != nil {
			t.Fatal(err)
		}
	}
	s := m.session()
	return func(tool string, bad bool, args map[string]any) (map[string]any, string) {
			t.Helper()
			args["mediaId"] = media.ID
			out, text, isErr := call(t, s, tool, args)
			if isErr != bad {
				t.Fatalf("%s %v: %s", tool, args, text)
			}
			return out, text
		}, func(name string) string {
			b, err := os.ReadFile(filepath.Join(m.library, name))
			if err != nil {
				return ""
			}
			return string(b)
		}
}

func TestMCPAllTracks(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/indexed.mkv") // it says Hello
	if err != nil {
		t.Fatal(err)
	}
	const text = "1\n00:00:01,000 --> 00:00:02,000\nmcnulty\n\n2\n00:00:03,000 --> 00:00:04,000\nHello mcnulty\n"
	files := map[string]string{
		"e1.avi": "video", "e1.en.srt": text, "e1.1.en.srt": text, "e1.2.en.srt": text, "e1.nl.srt": text, "e1.srt": text,
		"e2.avi": "video", "e2.en.srt": text, "e2.1.en.srt": "not a subtitle", "e2.2.en.srt": text,
		"e3.mkv": string(video),
		"e4.mkv": strings.Replace(string(video), "S_TEXT/UTF8", "S_HDMV/PGSX", 1), "e4.en.srt": text,
	}
	do, read := wire(t, newMCP(t), files)
	names := []any{map[string]any{"find": "mcnulty", "to": "McNulty"}, map[string]any{"find": "Hello", "to": "Omar"}}
	args := func(more map[string]any) map[string]any {
		out := map[string]any{"season": 1, "lang": "en", "replace": names}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	untouched := func(which ...string) {
		t.Helper()
		for _, name := range which {
			if read(name) != files[name] {
				t.Errorf("%s changed: %q", name, read(name))
			}
		}
	}
	every := []string{"e1.en.srt", "e1.1.en.srt", "e1.2.en.srt", "e1.nl.srt", "e1.srt", "e2.en.srt", "e2.1.en.srt", "e2.2.en.srt", "e3.mkv", "e4.mkv", "e4.en.srt"}

	// What doesn't go together.
	line := []any{map[string]any{"line": 1, "text": "x"}}
	for _, more := range []map[string]any{
		{"tracks": "all", "episode": 1, "key": "e1.en.srt"}, {"tracks": "all", "episode": 1, "lines": line, "version": "x"}, {"tracks": "some"},
	} {
		if _, msg := do("edit_subtitle", true, args(more)); !strings.Contains(msg, "tracks") {
			t.Error(msg)
		}
	}
	do("restore_subtitle", true, map[string]any{"season": 1, "episode": 1, "key": "e1.en.srt", "tracks": "all"})

	out, msg := do("edit_subtitle", false, args(map[string]any{"tracks": "all", "preview": true}))
	if out["changed"] != float64(13) || !strings.Contains(msg, "mcnulty → McNulty") {
		t.Error(msg)
	}
	untouched(every...)
	if read("e3.en.srt") != "" {
		t.Error("a preview wrote")
	}

	// Without tracks only the one that players show.
	do("edit_subtitle", false, args(map[string]any{"episode": 1}))
	if !strings.Contains(read("e1.en.srt"), "Omar McNulty") {
		t.Error(read("e1.en.srt"))
	}
	untouched("e1.1.en.srt", "e1.2.en.srt", "e1.nl.srt", "e1.srt")

	out, msg = do("edit_subtitle", false, args(map[string]any{"tracks": "all"}))
	for _, name := range []string{"e1.en.srt", "e1.1.en.srt", "e1.2.en.srt", "e2.en.srt", "e2.2.en.srt", "e4.en.srt"} {
		if !strings.Contains(read(name), "Omar McNulty") {
			t.Errorf("%s: %q", name, read(name))
		}
	}
	untouched("e1.nl.srt", "e1.srt", "e2.1.en.srt", "e3.mkv", "e4.mkv")
	if !strings.Contains(read("e3.en.srt"), "Omar") || !strings.Contains(msg, "1 subtitles gave an error") {
		t.Error(msg)
	}
	skipped, _ := out["skipped"].([]any)
	if len(skipped) != 1 || skipped[0].(map[string]any)["episode"] != "S01E04" {
		t.Errorf("skipped %v", skipped)
	}
	keys := map[string]map[string]any{}
	for _, x := range out["subtitles"].([]any) {
		x := x.(map[string]any)
		keys[x["key"].(string)] = x
	}
	if x := keys["e1.2.en.srt"]; len(keys) != 8 || x["changed"] != float64(2) || x["episode"] != "S01E01" || x["version"] == nil || keys["e2.1.en.srt"]["error"] == nil {
		t.Errorf("%v", keys)
	}

	// Once more: the track goes on in its file, and the first originals stay.
	names = []any{map[string]any{"find": "Omar", "to": "Bunk"}}
	if _, msg := do("edit_subtitle", false, args(map[string]any{"tracks": "all"})); !strings.Contains(read("e3.en.srt"), "Bunk") || !strings.Contains(read("e1.1.en.srt"), "Bunk McNulty") || !strings.Contains(msg, "used instead") {
		t.Error(msg)
	}
	if _, msg := do("restore_subtitle", false, map[string]any{"season": 1, "lang": "en", "tracks": "all"}); !strings.Contains(msg, "Restored 7 of 7") {
		t.Error(msg)
	}
	untouched(every...)
	if read("e3.en.srt") != "" {
		t.Error("the file of the track is still there")
	}
}

func TestMCPWriteContent(t *testing.T) {
	const text = "1\n00:00:01,000 --> 00:00:02,000\nmcnulty\n"
	const fresh = "1\n00:00:01,500 --> 00:00:02,500\nMcNulty\n"
	do, read := wire(t, newMCP(t), map[string]string{"e1.avi": "video", "e1.en.srt": text, "e2.avi": "video", "e2.en.srt": text})
	version := func(ep int) any {
		out, _ := do("read_subtitle", false, map[string]any{"season": 1, "episode": ep})
		return out["subtitles"].([]any)[0].(map[string]any)["version"]
	}
	write := func(ep int, bad bool, more map[string]any) {
		t.Helper()
		more["season"], more["episode"], more["version"] = 1, ep, version(ep)
		do("write_subtitle", bad, more)
	}
	for _, more := range []map[string]any{
		{}, {"content": fresh, "srt": fresh}, {"content": "no subtitle"}, {"content": "1\n00:00:05,000 --> 00:00:02,000\nback\n"},
		{"content": "sha256:0123abcd"}, {"srt": " sha256:0123abcd"}, {"content": "sha256:0123\n" + fresh},
	} {
		write(1, true, more)
	}
	if read("e1.en.srt") != text {
		t.Errorf("changed: %q", read("e1.en.srt"))
	}
	write(1, false, map[string]any{"content": fresh})
	write(2, false, map[string]any{"srt": fresh})
	if read("e1.en.srt") != fresh || read("e2.en.srt") != fresh {
		t.Errorf("%q and %q", read("e1.en.srt"), read("e2.en.srt"))
	}
}
