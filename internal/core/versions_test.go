package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HJSielcken/seer/internal/config"
	"github.com/HJSielcken/seer/internal/qbit"
	"github.com/HJSielcken/seer/internal/store"
)

func TestVersionName(t *testing.T) {
	for in, want := range map[string]string{
		"WEBDL-1080p": "Heat (1995) - WEBDL-1080p", "": "Heat (1995)", "Heat (1995)": "Heat (1995)",
		"Heat (1995) WEBDL-1080p": "Heat (1995) - WEBDL-1080p", "Heat (1995) - 720p": "Heat (1995) - 720p",
		"Heat.1995.1080p-GRP": "Heat (1995) - Heat.1995.1080p-GRP",
	} {
		if got := versionName("Heat (1995)", in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

// download grabs a release by hand and imports it.
func download(t *testing.T, svc *Service, ft *fakeTorrent, dl string, m store.Media, title string, season, episode int, replace bool) {
	t.Helper()
	ctx := context.Background()
	d, err := svc.GrabRelease(ctx, m.ID, rel(title, 9, 80), season, episode, replace)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dl, title, title+".mkv"), 2000)
	ft.torrents = []qbit.Torrent{{Hash: d.InfoHash, State: "uploading", Progress: 1, ContentPath: filepath.Join(dl, title)}}
	if err := svc.PollDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ = svc.Store.Download(ctx, d.ID); d.Status != store.DownloadImported {
		t.Fatalf("%+v", d)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestKeepBothVersions(t *testing.T) {
	for _, rename := range []bool{false, true} {
		svc, ft := newService(t, nil)
		dl, lib := withLibrary(t, svc)
		ctx := context.Background()
		change(t, svc, func(st *config.Settings) { st.Import.RenameFiles = rename })
		m, f := movieWithFile(t, svc, lib, "Dune.2021.720p.WEBRip.x264-OLD")
		write(t, trimExt(f.Path)+".nl.srt", 10)
		key := filepath.Base(trimExt(f.Path)) + ".nl.srt"
		if err := svc.Store.SaveSubtitleOriginal(ctx, f.ID, key, store.SubtitleOriginal{Path: trimExt(f.Path) + ".nl.srt", Data: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		if fs, err := svc.CurrentFiles(ctx, m, 0, 0); err != nil || len(fs) != 1 {
			t.Fatal(fs, err)
		}
		download(t, svc, ft, dl, m, "Dune.2021.1080p.BluRay.x264-NEW", 0, 0, false)
		download(t, svc, ft, dl, m, "Dune.2021.1080p.BluRay.x264-THIRD", 0, 0, false)
		want := []string{"Dune (2021) - Dune.2021.1080p.BluRay.x264-NEW.mkv", "Dune (2021) - Dune.2021.1080p.BluRay.x264-THIRD.mkv"}
		if rename {
			want = []string{"Dune (2021) - Bluray-1080p THIRD.mkv", "Dune (2021) - Bluray-1080p.mkv"}
		}
		want = append(want, "Dune (2021) - Dune.2021.720p.WEBRip.x264-OLD.mkv", "Dune (2021) - Dune.2021.720p.WEBRip.x264-OLD.nl.srt")
		if got := dirNames(t, filepath.Dir(f.Path)); !slices.Equal(got, want) {
			t.Fatalf("rename %v:\n got %q\nwant %q", rename, got, want)
		}
		files, _ := svc.Store.Files(ctx, m.ID)
		if len(files) != 3 || slices.ContainsFunc(files, func(f store.File) bool { return !exists(f.Path) }) {
			t.Fatalf("%+v", files)
		}
		if o, err := svc.Store.SubtitleOriginal(ctx, f.ID, want[3]); err != nil || filepath.Base(o.Path) != want[3] {
			t.Fatalf("original %+v %v", o, err)
		}

		// Replacing takes the place of them all.
		download(t, svc, ft, dl, m, "Dune.2021.2160p.WEB-DL.x265-LAST", 0, 0, true)
		files, _ = svc.Store.Files(ctx, m.ID)
		if len(files) != 1 || files[0].Release != "Dune.2021.2160p.WEB-DL.x265-LAST" {
			t.Fatalf("%+v", files)
		}
		for _, n := range dirNames(t, filepath.Dir(f.Path)) {
			if filepath.Ext(n) == ".mkv" && filepath.Base(files[0].Path) != n {
				t.Errorf("%s is still there", n)
			}
		}
	}
}
