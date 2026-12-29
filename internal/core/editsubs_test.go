package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/store"
	"github.com/HJSielcken/seer/internal/subs"
)

func capital(from, to string) func(EditableSubtitle) ([]subs.Cue, error) {
	return func(e EditableSubtitle) ([]subs.Cue, error) {
		for i := range e.Cues {
			e.Cues[i].Text = subs.ReplaceWord(e.Cues[i].Text, from, to, false)
		}
		return e.Cues, nil
	}
}

func source(ctx context.Context, svc *Service, f store.File, key string) string {
	for _, i := range svc.FileSubtitles(ctx, f) {
		if i.Key == key {
			return i.Source
		}
	}
	return ""
}

func TestEditSidecar(t *testing.T) {
	svc, f, dir := cleanSetup(t, "Dune.mkv", make([]byte, 200<<10), map[string]string{"Dune.en.srt": hiSRT})
	ctx := context.Background()
	path := filepath.Join(dir, "Dune.en.srt")
	if _, err := svc.CleanSubtitle(ctx, f, "Dune.en.srt", nil); err != nil {
		t.Fatal(err)
	}
	// Nothing to change writes nothing.
	if e, err := svc.EditSubtitle(ctx, f, "", "", capital("x", "X")); err != nil || e.Edited || source(ctx, svc, f, "Dune.en.srt") != SubCleaned {
		t.Fatalf("%+v %v", e, err)
	}
	var told []string // who plays the file
	svc.SubtitleChanged = func(id int64, was, now string) { told = append(told, fmt.Sprintf("%v %s > %s", id == f.ID, was, now)) }
	before, _ := svc.EditableSubtitle(ctx, f, "", "en")
	e, err := svc.EditSubtitle(ctx, f, "", "", capital("Hello", "Paul"))
	if err != nil || !e.Edited || e.Version == before.Version {
		t.Fatalf("%+v %v", e, err)
	}
	if b, _ := os.ReadFile(path); string(b) != strings.Replace(cleanSRT, "Hello", "Paul", 1) {
		t.Fatalf("%q", b)
	}
	if again, err := svc.EditableSubtitle(ctx, f, "", ""); err != nil || again.Version != e.Version {
		t.Fatalf("%+v %v", again, err)
	}
	if err := svc.ProcessSubtitles(ctx, f); err != nil {
		t.Fatal(err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	v, err := svc.ViewSubtitle(ctx, f, "Dune.en.srt")
	if err != nil || !v.Edited || v.Tagged != 2 || v.Cues[0].Clean != "Paul" || f.Subtitles["en"] != SubEdited || source(ctx, svc, f, "Dune.en.srt") != SubEdited {
		t.Fatalf("%+v %v %v", v, err, f.Subtitles)
	}
	empty := func(e EditableSubtitle) ([]subs.Cue, error) { return []subs.Cue{{}}, nil }
	if _, err := svc.EditSubtitle(ctx, f, "", "", empty); err != ErrNothingLeft {
		t.Fatal(err)
	}
	if _, err := svc.RestoreEdited(ctx, f, "", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != hiSRT {
		t.Fatalf("restored %q", b)
	}
	if want := "true Dune.en.srt > Dune.en.srt"; len(told) != 2 || told[0] != want || told[1] != want {
		t.Errorf("told %q", told)
	}
	if _, err := svc.RestoreEdited(ctx, f, "", ""); err != ErrNotEdited {
		t.Fatal(err)
	}
}

func TestEditEmbedded(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/indexed.mkv")
	if err != nil {
		t.Fatal(err)
	}
	svc, f, dir := cleanSetup(t, "Dune.mkv", video, nil)
	ctx := context.Background()
	track := svc.FileSubtitles(ctx, f)[0].Key
	var told []string
	svc.SubtitleChanged = func(_ int64, was, now string) { told = append(told, was+" > "+now) }
	e, err := svc.EditSubtitle(ctx, f, "", "", capital("Hello", "Paul"))
	if err != nil || e.Key != "Dune.en.srt" {
		t.Fatalf("%+v %v", e, err)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if b, _ := os.ReadFile(filepath.Join(dir, "Dune.en.srt")); !strings.Contains(string(b), "Paul é") || f.Subtitles["en"] != SubEdited {
		t.Fatalf("%q %v", b, f.Subtitles)
	}
	// The next edit goes on with that file, not with the track.
	if e, err = svc.EditSubtitle(ctx, f, "", "", capital("Paul", "Leto")); err != nil || e.Key != "Dune.en.srt" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := svc.EditSubtitle(ctx, f, track, "", capital("Hello", "Paul")); err == nil {
		t.Fatal("made a second one")
	}
	if _, err := svc.RestoreEdited(ctx, f, "", "en"); err != nil {
		t.Fatal(err)
	}
	if len(told) != 3 || told[0] != track+" > Dune.en.srt" || told[2] != "Dune.en.srt > " {
		t.Errorf("told %q", told)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dune.en.srt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the edited file is still there")
	}
}

// Neither a better subtitle nor a better video takes the edits away.
func TestEditsStay(t *testing.T) {
	const name = "Dune.2021.1080p.BluRay.x264-GRP"
	svc, f, dir := cleanSetup(t, name+".mkv", make([]byte, 200<<10), nil)
	ctx := context.Background()
	site := &subSite{list: []subs.Subtitle{{Provider: "fake", ID: "better", Release: name, Language: "en", HashMatch: true}}}
	svc.NewSubs = func(config.Settings) SubtitleSearcher { return site }
	change(t, svc, func(st *config.Settings) { st.Subtitles.Upgrade = true })
	now := time.Now()
	svc.Now = func() time.Time { return now }
	path := subtitlePath(f, "en")
	sub := subs.Subtitle{Provider: "fake", ID: "first", Release: name}
	download := func() {
		t.Helper()
		if err := svc.writeSubtitle(ctx, f, "en", path, []byte(cleanSRT), sub); err != nil {
			t.Fatal(err)
		}
		svc.rememberScore(ctx, f, "en", path, sub, now)
		now = now.Add(25 * time.Hour)
	}
	download()
	svc.UpgradeSubtitles(ctx)
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "better") {
		t.Fatalf("this test has nothing to upgrade: %q", b)
	}
	download()
	if err := svc.updateSubtitle(ctx, f.ID, "en", SubDownloaded); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditSubtitle(ctx, f, "", "", capital("Hello", "Paul")); err != nil {
		t.Fatal(err)
	}
	svc.UpgradeSubtitles(ctx)
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "Paul") {
		t.Fatalf("upgraded: %q", b)
	}
	f, _ = svc.Store.File(ctx, f.ID)
	if !svc.moveSubtitles(ctx, f, filepath.Join(dir, "New.mkv")) {
		t.Fatal("not moved")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "New.en.srt")); !strings.Contains(string(b), "Paul") {
		t.Fatalf("with the new video: %q", b)
	}
}

func TestEditedCues(t *testing.T) {
	cue := func(at, text string) subs.Cue { return subs.Cue{Timing: at + " --> x", Text: text} }
	was := []subs.Cue{cue("1", "[bang] a"), cue("2", "b"), cue("3", "c"), cue("4", "d"), cue("5", "e")}
	// The second is split, the third is gone, the rest is later.
	now := []subs.Cue{cue("1", "a"), cue("2", "B"), cue("2.5", "new"), cue("14", "d"), cue("15", "E")}
	got, changed, retimed := editedCues(was, now)
	var lines []string
	for _, c := range got {
		lines = append(lines, c.Start+"|"+c.Text+"|"+c.Clean)
	}
	want := "1|[bang] a|a 2|b|B 2.5|c|new 14|d| 15|e|E"
	if s := strings.Join(lines, " "); s != want || changed != 4 || retimed != 3 {
		t.Errorf("%s, changed %d, retimed %d", s, changed, retimed)
	}
	got, changed, _ = editedCues(was[1:3], []subs.Cue{was[1], cue("2.5", "new"), was[2]})
	if len(got) != 3 || changed != 1 || got[1].Text != "" || got[1].Clean != "new" || got[1].Parts == nil {
		t.Errorf("added: %+v", got)
	}
	got, changed, _ = editedCues(was[1:4], []subs.Cue{was[1], was[3]})
	if len(got) != 3 || changed != 1 || got[1].Clean != "" || !got[1].Parts[0].Removed {
		t.Errorf("taken out: %+v", got)
	}
}

// A track that isn't the main one doesn't take the name players go for first.
func TestEditSecondTrack(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/text.mp4")
	if err != nil {
		t.Fatal(err)
	}
	svc, f, _ := cleanSetup(t, "Dune.mp4", bytes.Replace(video, []byte("SubtitleHandler"), []byte("English Forced "), 1), nil)
	ctx := context.Background()
	list, err := svc.SubtitlesIn(f, "en")
	if err != nil || len(list) != 1 || !list[0].Forced {
		t.Fatalf("%+v %v", list, err)
	}
	e, err := svc.EditSubtitle(ctx, f, list[0].Key, "", func(e EditableSubtitle) ([]subs.Cue, error) {
		e.Cues[0].Text = "Paul"
		return e.Cues, nil
	})
	if err != nil || e.Key != "Dune.Edited.en.forced.srt" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := svc.EditableSubtitle(ctx, f, list[0].Key, ""); err != nil || !e.Replaced {
		t.Errorf("%+v %v", e, err)
	}
	if _, err := svc.SubtitlesIn(f, "de"); !errors.Is(err, ErrNoLanguage) {
		t.Error(err)
	}
}
