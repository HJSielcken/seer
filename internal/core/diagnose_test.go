package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDiagnoseLibrary(t *testing.T) {
	svc, _ := newService(t, nil)
	root := t.TempDir()
	st := svc.Settings()
	st.Paths.MoviesLibrary = filepath.Join(root, "Movies")
	st.Paths.TVLibrary = filepath.Join(root, "missing")
	st.Paths.MoviesSavePath = filepath.Join(root, "torrents")
	os.MkdirAll(st.Paths.MoviesLibrary, 0o755)
	os.MkdirAll(st.Paths.MoviesSavePath, 0o755)
	if err := svc.SaveSettings(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	steps, err := svc.Diagnose(context.Background(), "library")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range steps {
		got[s.Name] = s.Status
	}
	if got["Movies library"] != "ok" || got["Movies hardlinks"] != "ok" || got["Series library"] != "fail" {
		t.Fatalf("steps = %+v", steps)
	}
	// Probe files are cleaned up.
	if left, _ := filepath.Glob(filepath.Join(root, "*", ".seer-*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
}
