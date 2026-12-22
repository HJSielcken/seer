package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/store"
)

func subKeys(items []SubtitleItem) []string {
	var out []string
	for _, i := range items {
		s := i.Key + " " + i.Lang
		if i.HI {
			s += " HI"
		}
		if i.Loose {
			s += " loose"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestFileSubtitles(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), map[string]string{
		"Dune.1.en.srt": cleanSRT, "Dune.2.en.srt": hiSRT, "Dune.English.srt": cleanSRT, "Dune.srt": cleanSRT, "Dune.nl.SRT": cleanSRT,
		"English.srt": cleanSRT, "Dune.en.txt": "x",
	})
	ctx := context.Background()
	_ = os.MkdirAll(filepath.Join(dir, "Subs", "Dune"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Subs", "2_French.srt"), []byte(cleanSRT), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Subs", "Dune", "3_Dutch.srt"), []byte(cleanSRT), 0o644)
	want := []string{"Dune.1.en.srt en", "Dune.2.en.srt en HI", "Dune.English.srt en", "Dune.nl.SRT nl", "Dune.srt ",
		"English.srt en loose", "Subs/2_French.srt fr loose", "Subs/Dune/3_Dutch.srt nl loose"}
	if got := subKeys(svc.FileSubtitles(ctx, f)); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// With a second video only those that name this one are its own.
	_ = os.WriteFile(filepath.Join(dir, "Dune Part Two.mkv"), []byte("x"), 0o644)
	want = slices.DeleteFunc(want, func(s string) bool { return s == "English.srt en loose" || s == "Subs/2_French.srt fr loose" })
	if got := subKeys(svc.FileSubtitles(ctx, f)); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestDeleteSubtitle(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), map[string]string{"Dune.en.srt": hiSRT, "Dune.2.en.srt": cleanSRT, "Other.nfo": "x"})
	ctx := context.Background()
	state := func() string {
		got, _ := svc.Store.File(ctx, f.ID)
		return got.Subtitles["en"]
	}
	// Cleaning one of two doesn't touch the other.
	if key, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt"); err != nil || key != "Dune.en.srt" || state() != SubCleaned {
		t.Fatalf("%q %v %s", key, err, state())
	}
	for _, bad := range []string{"", ".", "Dune.mkv", "Other.nfo", "../" + filepath.Base(dir) + "/Dune.en.srt", filepath.Join(dir, "Dune.en.srt")} {
		if err := svc.DeleteSubtitle(ctx, f, bad); err != ErrNoSubtitle {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := svc.DeleteSubtitle(ctx, f, "track:1"); err != ErrSubtitleInVideo {
		t.Fatal(err)
	}
	if err := svc.DeleteSubtitle(ctx, f, "Dune.en.srt"); err != nil || state() != SubSidecar {
		t.Fatalf("%v %s", err, state())
	}
	if _, err := svc.Store.SubtitleOriginal(ctx, f.ID, "en"); err != store.ErrNotFound {
		t.Fatalf("original: %v", err)
	}
	if err := svc.DeleteSubtitle(ctx, f, "Dune.2.en.srt"); err != nil || state() != SubMissing {
		t.Fatalf("%v %s", err, state())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("left: %v", entries)
	}
}

func TestAddSubtitle(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), nil)
	ctx := context.Background()
	for _, want := range []string{"Dune.en.srt", "Dune.2.en.srt"} {
		if key, err := svc.AddSubtitle(ctx, f, "en", []byte(hiSRT)); err != nil || key != want {
			t.Fatalf("%q %v", key, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, want)); string(b) != hiSRT {
			t.Fatalf("%q", b)
		}
	}
	if got, _ := svc.Store.File(ctx, f.ID); got.Subtitles["en"] != SubSidecar {
		t.Fatalf("%v", got.Subtitles)
	}
	if _, err := svc.AddSubtitle(ctx, f, "../x", []byte(hiSRT)); err != ErrSubtitleLanguage {
		t.Fatal(err)
	}
	if _, err := svc.AddSubtitle(ctx, f, "en", []byte("PK\x03\x04 a zip")); err != ErrNotSRT {
		t.Fatal(err)
	}
}

func TestImportSubsOfSeasonPack(t *testing.T) {
	svc, _ := newService(t, nil)
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.Languages = true, []string{"en", "nl"}
	_ = svc.SaveSettings(context.Background(), st)
	src, dst := t.TempDir(), t.TempDir()
	var files []sourceFile
	for _, n := range []string{"Subs/Show.S01E01/2_English.srt", "Subs/Show.S01E01/3_English.srt", "Subs/Show.S01E01/4_Dutch.srt", "Subs/Show.S01E01/5_French.srt",
		"Subs/Show.S01E01/6_English.SDH.srt", "Subs/Show.S01E02/2_English.srt", "Show.S01E01.en.forced.srt", "Show.S01E011.en.srt"} {
		p := filepath.Join(src, n)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(cleanSRT), 0o644)
		files = append(files, sourceFile{path: p, rel: n})
	}
	svc.importSubs(files, sourceFile{path: filepath.Join(src, "Show.S01E01.mkv")}, filepath.Join(dst, "Show - 1x01.mkv"), true, false)
	entries, _ := os.ReadDir(dst)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{"Show - 1x01.2.en.srt", "Show - 1x01.en.forced.srt", "Show - 1x01.en.sdh.srt", "Show - 1x01.en.srt", "Show - 1x01.nl.srt"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
