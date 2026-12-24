package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

const hiSRT = "1\n00:00:01,000 --> 00:00:02,000\n[DOOR CREAKS]\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\n[THUNDER]\n"
const cleanSRT = "1\n00:00:01,000 --> 00:00:02,000\nHello\n"

// cleanSetup adds a movie file with the content of video, and what else is in
// files next to it.
func cleanSetup(t *testing.T, name string, video []byte, files map[string]string) (*Service, store.File, string) {
	t.Helper()
	svc, _ := newService(t, nil)
	ctx := context.Background()
	st := svc.Settings()
	st.Subtitles.Enabled, st.Subtitles.PreferNonHI, st.Subtitles.Languages = true, true, []string{"en"}
	_ = svc.SaveSettings(ctx, st)
	m := store.Media{Type: "movie", TMDBID: 1, Title: "Dune", Year: 2021}
	_ = svc.Store.UpsertMedia(ctx, &m)
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, video, 0o644); err != nil {
		t.Fatal(err)
	}
	for n, text := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := store.File{MediaID: m.ID, Path: path}
	if err := svc.Store.AddFile(ctx, &f); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	return svc, f, dir
}

func hasHI(ctx context.Context, svc *Service, f store.File, key string) bool {
	return slices.ContainsFunc(svc.FileSubtitles(ctx, f), func(i SubtitleItem) bool { return i.Key == key && i.HI })
}

func TestCleanSidecar(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), map[string]string{"Dune.en.sdh.srt": hiSRT})
	ctx := context.Background()
	if f.Subtitles["en"] != SubSidecar || !hasHI(ctx, svc, f, "Dune.en.sdh.srt") {
		t.Fatalf("before: %v %v", f.Subtitles, f.SubtitlesHI)
	}
	v, err := svc.ViewSubtitle(ctx, f, "Dune.en.sdh.srt")
	if err != nil || !v.HI || v.Tagged != 2 || len(v.Cues) != 2 || v.Cleaned || v.Cues[0].Clean != "Hello" || v.Cues[1].Clean != "" {
		t.Fatalf("view: %+v %v", v, err)
	}
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.sdh.srt", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.srt")); string(b) != cleanSRT {
		t.Fatalf("cleaned = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dune.en.sdh.srt")); !os.IsNotExist(err) {
		t.Fatal("the uncleaned file is still there")
	}
	// Checking again keeps it, and the view still shows what went.
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if f.Subtitles["en"] != SubCleaned || hasHI(ctx, svc, f, "Dune.en.srt") {
		t.Fatalf("after: %v %v", f.Subtitles, f.SubtitlesHI)
	}
	if v, err = svc.ViewSubtitle(ctx, f, "Dune.en.srt"); err != nil || !v.Cleaned || v.Tagged != 2 {
		t.Fatalf("view after: %+v %v", v, err)
	}
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", nil); err != ErrNothingToClean {
		t.Fatalf("again: %v", err)
	}
	if err := svc.RestoreSubtitle(ctx, f, "Dune.en.srt"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.sdh.srt")); string(b) != hiSRT {
		t.Fatalf("restored = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dune.en.srt")); !os.IsNotExist(err) {
		t.Fatal("the cleaned file is still there")
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if f.Subtitles["en"] != SubSidecar || !hasHI(ctx, svc, f, "Dune.en.sdh.srt") {
		t.Fatalf("restored: %v %v", f.Subtitles, f.SubtitlesHI)
	}
	if err := svc.RestoreSubtitle(ctx, f, "Dune.en.sdh.srt"); err != ErrNotCleaned {
		t.Fatalf("again: %v", err)
	}
	for _, bad := range []string{"en", "../x", "Dune.mkv"} {
		if _, err := svc.CleanSubtitle(ctx, f, bad, nil); err != ErrNoSubtitle {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestCleanEmbedded(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/indexed.mkv")
	if err != nil {
		t.Fatal(err)
	}
	svc, f, dir := cleanSetup(t, "Dune.mkv", video, nil)
	ctx := context.Background()
	track := svc.FileSubtitles(ctx, f)[0].Key
	if f.Subtitles["en"] != SubEmbedded || !hasHI(ctx, svc, f, track) {
		t.Fatalf("before: %v %v", f.Subtitles, f.SubtitlesHI)
	}
	if _, err := svc.CleanSubtitle(ctx, f, track, nil); err != nil {
		t.Fatal(err)
	}
	srt := filepath.Join(dir, "Dune.en.srt")
	want := "1\n00:00:01,000 --> 00:00:02,000\nHello é\n\n2\n00:00:03,500 --> 00:00:04,000\nHi.\n"
	if b, _ := os.ReadFile(srt); string(b) != want {
		t.Fatalf("cleaned = %q", b)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if f.Subtitles["en"] != SubCleaned || hasHI(ctx, svc, f, "Dune.en.srt") {
		t.Fatalf("after: %v %v", f.Subtitles, f.SubtitlesHI)
	}
	if err := svc.RestoreSubtitle(ctx, f, "Dune.en.srt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(srt); !os.IsNotExist(err) {
		t.Fatal("the cleaned file is still there")
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if f.Subtitles["en"] != SubEmbedded || !hasHI(ctx, svc, f, track) {
		t.Fatalf("restored: %v %v", f.Subtitles, f.SubtitlesHI)
	}
}

func TestDownloadedKeepsOriginal(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mp4", make([]byte, 200<<10), nil)
	ctx := context.Background()
	if err := svc.writeSubtitle(ctx, f, "en", subtitlePath(f, "en"), []byte(hiSRT), subs.Subtitle{HearingImpair: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.updateSubtitle(ctx, f.ID, "en", SubDownloaded); err != nil {
		t.Fatal(err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	v, err := svc.ViewSubtitle(ctx, f, "Dune.en.srt")
	if b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.srt")); string(b) != cleanSRT || err != nil || !v.Cleaned || v.Tagged != 2 {
		t.Fatalf("%q %+v %v", b, v, err)
	}
	// Without the file the original means nothing any more.
	_ = os.Remove(filepath.Join(dir, "Dune.en.srt"))
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return nil }
	_ = svc.SaveSettings(ctx, svc.Settings())
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.SubtitleOriginal(ctx, f.ID, "en"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("original: %v", err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if _, err := svc.ViewSubtitle(ctx, f, "Dune.en.srt"); err == nil {
		t.Fatal("view of a missing subtitle")
	}
}

func TestDownloadedHIByText(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mp4", make([]byte, 200<<10), nil)
	ctx := context.Background()
	path := filepath.Join(dir, "Dune.en.srt")
	// download writes a subtitle that its site doesn't mark, and tells whether
	// it was cleaned with its original kept.
	download := func(srt string) (cleaned bool) {
		t.Helper()
		if err := svc.writeSubtitle(ctx, f, "en", path, []byte(srt), subs.Subtitle{}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		o, err := svc.Store.SubtitleOriginal(ctx, f.ID, originalKey(f, path, "en"))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
		if cleaned = err == nil; cleaned && string(o.Data) != srt || cleaned == (string(b) == srt) {
			t.Fatalf("file %q, original %q", b, o.Data)
		}
		return cleaned
	}
	if !download(hiSRT) {
		t.Fatal("not cleaned")
	}
	if b, _ := os.ReadFile(path); string(b) != cleanSRT {
		t.Fatalf("cleaned = %q", b)
	}
	// A stray tag doesn't make it one for the hearing-impaired.
	cues := []subs.Cue{{Text: "[bang]\nHello"}}
	for range 50 {
		cues = append(cues, subs.Cue{Text: "Hello"})
	}
	if download(string(subs.FormatSRT(cues))) {
		t.Fatal("cleaned for one tag in 51 lines")
	}
	st := svc.Settings()
	st.Subtitles.PreferNonHI = false
	if err := svc.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	if download(hiSRT) {
		t.Fatal("cleaned while the setting is off")
	}
}

func TestCleanKeepsCues(t *testing.T) {
	const srt = "1\n00:00:01,000 --> 00:00:02,000\n[sighs] One\n\n2\n00:00:03,000 --> 00:00:04,000\n[Two] is a number\n\n3\n00:00:05,000 --> 00:00:06,000\n[bang]\n\n4\n00:00:07,000 --> 00:00:08,000\nFour\n"
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), map[string]string{"Dune.en.srt": srt})
	ctx := context.Background()
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", []int{4}); err != ErrSubtitleChanged {
		t.Fatal(err)
	}
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", []int{0, 1, 2}); err != ErrNothingToClean {
		t.Fatal(err)
	}
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", []int{1}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.srt"))
	if want := "1\n00:00:01,000 --> 00:00:02,000\nOne\n\n2\n00:00:03,000 --> 00:00:04,000\n[Two] is a number\n\n4\n00:00:07,000 --> 00:00:08,000\nFour\n"; string(b) != want {
		t.Fatalf("%q", b)
	}
	v, err := svc.ViewSubtitle(ctx, f, "Dune.en.srt")
	if err != nil || v.Tagged != 2 || v.Cues[0].Clean != "One" || !v.Cues[1].Kept || v.Cues[1].Parts != nil || v.Cues[2].Parts == nil || v.Cues[3].Parts != nil {
		t.Fatalf("%+v %v", v, err)
	}
	if hasHI(ctx, svc, f, "Dune.en.srt") {
		t.Fatal("still marked HI")
	}
	// Cleaned by earlier rules: it shows what is in use, not what would be.
	_ = os.WriteFile(filepath.Join(dir, "Dune.en.srt"), []byte("4\n00:00:07,000 --> 00:00:08,000\nFo\n"), 0o644)
	if v, _ = svc.ViewSubtitle(ctx, f, "Dune.en.srt"); v.Tagged != 4 || v.Cues[3].Clean != "Fo" || v.Cues[0].Clean != "" {
		t.Fatalf("%+v", v)
	}
}
