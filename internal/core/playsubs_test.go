package core

import (
	"context"
	"os"
	"testing"

	"github.com/HJSielcken/seer/internal/subs"
)

func TestPlayingSubtitles(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/indexed.mkv")
	if err != nil {
		t.Fatal(err)
	}
	line := "1\n00:00:01,000 --> 00:00:02,000\n"
	svc, f, _ := cleanSetup(t, "Dune.mkv", video, map[string]string{
		"Dune.SubVault.nl.srt": line + "Hallo\n", "Dune.fr.srt": line + "[porte]\nSalut\n", "Dune.de.srt": "nothing"})
	ctx := context.Background()
	st := svc.Settings()
	st.Paths.JellyfinMap.From, st.Paths.JellyfinMap.To = f.Path[:len(f.Path)-len("Dune.mkv")], "/media/"
	_ = svc.SaveSettings(ctx, st)
	if id, ok := svc.PlayingFile(ctx, f.MediaID, "/media/Dune.mkv"); !ok || id != f.ID {
		t.Errorf("file %d, %v", id, ok)
	}
	if _, ok := svc.PlayingFile(ctx, f.MediaID, "/media/Other.mkv"); ok {
		t.Error("found another file")
	}
	look := func() map[string]subs.Playing {
		t.Helper()
		list, err := svc.PlayingSubtitles(ctx, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]subs.Playing{}
		for _, p := range list {
			out[p.Key] = p
		}
		return out
	}
	track := "track:1"
	was := look()
	if len(was) != 3 || was["Dune.SubVault.nl.srt"].Name != "SubVault" || was["Dune.SubVault.nl.srt"].Tags != "" ||
		was["Dune.fr.srt"].Tags != subs.TagsIn || was[track].Tags != subs.TagsIn || !was[track].Embedded {
		t.Fatalf("before %+v", was)
	}
	if nl, fr := was["Dune.SubVault.nl.srt"], was["Dune.fr.srt"]; nl.Label != "Dutch, SubVault" || nl.Source != SubSidecar || fr.Label != "French" || was[track].Source != SubEmbedded {
		t.Errorf("labels %+v", was)
	}
	key, err := svc.CleanSubtitle(ctx, f, track, nil)
	if err != nil {
		t.Fatal(err)
	}
	if now := look()[key]; now.Tags != subs.TagsOut || now.Name != "HI tags removed" || now.Lang != "en" || now.Label != "English" || now.Source != SubCleaned {
		t.Errorf("cleaned %+v", now)
	}
	if cues, err := svc.PlayingText(ctx, f.ID, key); err != nil || len(cues) != 2 || cues[1].Text != "Hi." {
		t.Errorf("text %+v, %v", cues, err)
	}
}

// Files that only have a number from Jellyfin's name for them.
func TestPlayingSubtitlesAlike(t *testing.T) {
	line := "1\n00:00:01,000 --> 00:00:02,000\n"
	svc, f, _ := cleanSetup(t, "Dune.mkv", nil, map[string]string{
		"Dune.1.en.srt": line + "Hi\n", "Dune.2.en.srt": line + "Hello\n", "Dune.3.en.srt": line + "[door]\nHi\n"})
	list, err := svc.PlayingSubtitles(context.Background(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range list {
		got[p.Key] = p.Label
	}
	if len(got) != 3 || got["Dune.1.en.srt"] != "English" || got["Dune.2.en.srt"] != "English 2" || got["Dune.3.en.srt"] != "English" {
		t.Errorf("labels %v", got)
	}
}

// Who plays a file sees the subtitle that seer would edit.
func TestPlaysWhatIsEdited(t *testing.T) {
	line := "1\n00:00:01,000 --> 00:00:02,000\nHi\n"
	video, err := os.ReadFile("../subs/testdata/indexed.mkv") // with an English track
	if err != nil {
		t.Fatal(err)
	}
	for want, files := range map[string][]string{
		"Dune.en.srt":     {"Dune.1.en.srt", "Dune.2.en.srt", "Dune.en.srt"},
		"Dune.1.en.srt":   {"Dune.1.en.srt", "Dune.en.forced.srt", "Dune.en.hi.srt"},
		"Dune.en.hi.srt":  {"Dune.en.forced.srt", "Dune.en.hi.srt"},
		"Dune.Web.en.srt": {"Dune.Web.en.srt"},
		"track:1":         {"Dune.en.forced.srt"},
	} {
		have := map[string]string{}
		for _, name := range files {
			have[name] = line
		}
		svc, f, _ := cleanSetup(t, "Dune.mkv", video, have)
		if got, err := svc.pickSubtitle(f, "en"); err != nil || got != want {
			t.Errorf("%v: edits %s, %v", files, got, err)
		}
		list, err := svc.PlayingSubtitles(context.Background(), f.ID)
		if err != nil {
			t.Fatal(err)
		}
		best := subs.Playing{}
		for _, p := range list {
			if !p.Forced && p.Lang == "en" && p.Rank > best.Rank {
				best = p
			}
		}
		if best.Key != want {
			t.Errorf("%v: plays %s, want %s", files, best.Key, want)
		}
	}
}

// Jellyfin reads a whole MP4 for one of its subtitles, and doesn't list the names of the
// chapters as one.
func TestPlayingTextInMP4(t *testing.T) {
	video, err := os.ReadFile("../subs/testdata/chapters.mp4") // two subtitles, and chapters
	if err != nil {
		t.Fatal(err)
	}
	svc, f, _ := cleanSetup(t, "Dune.mp4", video, nil)
	ctx := context.Background()
	list, err := svc.PlayingSubtitles(ctx, f.ID)
	if err != nil || len(list) != 2 || list[0].Key != "track:1" || list[1].Key != "track:2" {
		t.Fatalf("list %+v, %v", list, err)
	}
	cues, err := svc.PlayingText(ctx, f.ID, "track:2")
	if err != nil || len(cues) != 2 || cues[0].Text != "<i>Hello</i> there" || cues[1].Text != "Bye" {
		t.Errorf("text %+v, %v", cues, err)
	}
	if _, err := svc.PlayingText(ctx, f.ID, "track:3"); err == nil {
		t.Error("the chapters are a subtitle")
	}
}
