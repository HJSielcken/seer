package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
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
	if key, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", nil); err != nil || key != "Dune.en.srt" || state() != SubCleaned {
		t.Fatalf("%q %v %s", key, err, state())
	}
	for _, bad := range []string{"", ".", "Dune.mkv", "Other.nfo", "../" + filepath.Base(dir) + "/Dune.en.srt", filepath.Join(dir, "Dune.en.srt")} {
		if err := svc.DeleteSubtitle(ctx, f, bad, false); err != ErrNoSubtitle {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := svc.DeleteSubtitle(ctx, f, "track:1", false); err != ErrSubtitleInVideo {
		t.Fatal(err)
	}
	if err := svc.DeleteSubtitle(ctx, f, "Dune.en.srt", false); err != nil || state() != SubSidecar {
		t.Fatalf("%v %s", err, state())
	}
	if _, err := svc.Store.SubtitleOriginal(ctx, f.ID, "en"); err != store.ErrNotFound {
		t.Fatalf("original: %v", err)
	}
	if err := svc.DeleteSubtitle(ctx, f, "Dune.2.en.srt", false); err != nil || state() != SubMissing {
		t.Fatalf("%v %s", err, state())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("left: %v", entries)
	}
}

func TestAddSubtitle(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), nil)
	ctx := context.Background()
	for _, want := range []string{"Dune.en.srt", "Dune.Added.en.srt", "Dune.Added 2.en.srt"} {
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

// sites answers with the text of each subtitle, and counts the downloads.
type sites struct {
	list      []subs.Subtitle
	text      map[string]string
	downloads []string
}

func (s *sites) Configured() bool { return true }
func (s *sites) Search(context.Context, subs.Query) ([]subs.Subtitle, error) {
	return s.list, nil
}
func (s *sites) SearchEach(ctx context.Context, q subs.Query, on func(subs.Progress)) {
	searchOnce(ctx, s, q, on)
}
func (s *sites) Download(_ context.Context, sub subs.Subtitle) ([]byte, error) {
	s.downloads = append(s.downloads, sub.Provider+sub.ID)
	return []byte(s.text[sub.Provider+sub.ID]), nil
}

func TestBlacklistSubtitle(t *testing.T) {
	const name = "Dune.2021.1080p.BluRay.x264-AAA"
	svc, f, dir := cleanSetup(t, name+".mp4", make([]byte, 200<<10), nil)
	ctx := context.Background()
	// a2 and b1 are the same subtitle as a1; a3 is another one.
	web := &sites{text: map[string]string{"a1": hiSRT, "a2": hiSRT, "b1": hiSRT, "a3": cleanSRT}}
	for _, s := range []string{"a1", "a2", "b1", "a3"} {
		web.list = append(web.list, subs.Subtitle{Provider: s[:1], ID: s[1:], Release: name, HearingImpair: true})
	}
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return web }
	_ = svc.SaveSettings(ctx, svc.Settings())
	check := func() string {
		web.downloads = nil
		if err := svc.ProcessSubtitles(ctx, f); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(dir, name+".en.srt"))
		f, _ = svc.Store.File(ctx, f.ID)
		return string(b)
	}
	if got := check(); got != cleanSRT || !slices.Equal(web.downloads, []string{"a1"}) {
		t.Fatalf("%q %v", got, web.downloads)
	}
	if items := svc.FileSubtitles(ctx, f); len(items) != 1 || !items[0].Downloaded || items[0].Source != SubCleaned {
		t.Fatalf("%+v", items)
	}
	// Deleted only, the same one comes back.
	del := func(block bool) {
		if err := svc.DeleteSubtitle(ctx, f, name+".en.srt", block); err != nil {
			t.Fatal(err)
		}
	}
	del(false)
	if check(); !slices.Equal(web.downloads, []string{"a1"}) {
		t.Fatal(web.downloads)
	}
	// Blacklisted, its copies are skipped too.
	del(true)
	if check(); !slices.Contains(web.downloads, "a3") || slices.Contains(web.downloads, "a1") {
		t.Fatal(web.downloads)
	}
	if o, err := svc.Store.SubtitleOriginal(ctx, f.ID, "en"); err == nil {
		t.Fatalf("a blacklisted one is back: %+v", o)
	}
	found, err := svc.FindSubtitles(ctx, f, "en", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range found.Subtitles {
		if s.Blocked != (s.ID != "3") {
			t.Fatalf("%+v", s)
		}
	}
	list, err := svc.Store.BlockedSubtitles(ctx, f)
	if err != nil || len(list) != 1 || list[0].Lang != "en" || list[0].Provider != "a" || list[0].Release != name || list[0].Name != name+".en.srt" {
		t.Fatalf("%+v %v", list, err)
	}
	if other, _ := svc.Store.BlockedSubtitles(ctx, store.File{MediaID: f.MediaID, Season: new(int), Episode: new(int)}); len(other) != 0 {
		t.Fatalf("of another episode: %+v", other)
	}
	// Choosing it by hand takes it off the blacklist.
	del(false)
	if _, err := svc.ChooseSubtitle(ctx, f, "en", web.list[0]); err != nil {
		t.Fatal(err)
	}
	if blocked, _ := svc.Store.SubtitleIDBlocked(ctx, "b", "1"); blocked {
		t.Fatal("still blacklisted")
	}
}

func TestCleanEmbeddedNextToAnother(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/indexed.mkv")
	if err != nil {
		t.Fatal(err)
	}
	svc, f, dir := cleanSetup(t, "Dune.mkv", video, map[string]string{"Dune.en.srt": cleanSRT})
	ctx := context.Background()
	track := ""
	for _, i := range svc.FileSubtitles(ctx, f) {
		if i.Source == SubEmbedded {
			track = i.Key
		}
	}
	key, err := svc.CleanSubtitle(ctx, f, track, nil)
	if err != nil || key != "Dune.Cleaned.en.srt" {
		t.Fatalf("%q %v", key, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.srt")); string(b) != cleanSRT {
		t.Fatalf("the other one changed: %q", b)
	}
	if _, err := svc.CleanSubtitle(ctx, f, track, nil); err != ErrAlreadyCleaned {
		t.Fatalf("again: %v", err)
	}
	if err := svc.RestoreSubtitle(ctx, f, key); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("left: %v", entries)
	}
}
