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
