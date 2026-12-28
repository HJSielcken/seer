package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/HJSielcken/seer/internal/store"
)

// ---------------------------------------------------------------- blocked releases

func (s *Server) blocked(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Store.BlockedReleases(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, list)
}

// unblock takes one release off the list (?hash= or ?name=), or all of a title
// (?media=, 0 for titles that are gone). ?hash= with ?media= is a release that
// is blocked for that title only.
func (s *Server) unblock(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var err error
	switch {
	case q.Get("hash") != "" && q.Has("media"):
		id, perr := strconv.ParseInt(q.Get("media"), 10, 64)
		if perr != nil {
			writeErr(w, http.StatusBadRequest, errors.New("bad media id"))
			return
		}
		err = s.Svc.Store.UnblockFor(r.Context(), q.Get("hash"), id)
	case q.Get("hash") != "" || q.Get("name") != "":
		err = s.Svc.Store.Unblock(r.Context(), q.Get("hash"), q.Get("name"))
	case q.Has("media"):
		id, perr := strconv.ParseInt(q.Get("media"), 10, 64)
		if perr != nil {
			writeErr(w, http.StatusBadRequest, errors.New("bad media id"))
			return
		}
		err = s.Svc.Store.UnblockMedia(r.Context(), id)
	default:
		writeErr(w, http.StatusBadRequest, errors.New("need hash, name or media"))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- backup

const (
	maxBackup   = 2 << 30 // of the upload
	maxDatabase = 8 << 30 // of the database in it
	backupDB    = "seer.db"
)

// RestoreFile is a checked database that takes the place of the one in use
// when seer starts.
const RestoreFile = "seer.db.restore"

// ReplacedFile is what the database from before a restore is called.
const ReplacedFile = "seer.db.before-restore"

// backup sends a zip with a copy of the database, which holds the settings
// too. It has every password and key in it, so it takes the permission to
// change those.
func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	dir, err := os.MkdirTemp(s.Env.DataDir, ".backup-")
	if err != nil {
		fail(w, err)
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, backupDB)
	if err := s.Svc.Store.Snapshot(r.Context(), path); err != nil {
		fail(w, err)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	s.Log.Info("backup downloaded", "by", currentUser(r).Name)
	name := "seer-backup-" + time.Now().Format("2006-01-02-1504") + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	z := zip.NewWriter(w)
	part, err := z.CreateHeader(&zip.FileHeader{Name: backupDB, Method: zip.Deflate, Modified: time.Now()})
	if err == nil {
		_, err = io.Copy(part, f)
	}
	if err == nil {
		err = z.Close()
	}
	if err != nil {
		// The download has begun, so it can only be broken off.
		s.Log.Warn("backup", "err", err)
		panic(http.ErrAbortHandler)
	}
}

var errNoBackup = errors.New("this is not a backup of seer")

// restore checks an uploaded backup, puts its database ready and restarts
// seer, which then starts with it.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	if s.Restart == nil {
		writeErr(w, http.StatusNotImplemented, errors.New("this seer can't restart itself"))
		return
	}
	dir, err := os.MkdirTemp(s.Env.DataDir, ".restore-")
	if err != nil {
		fail(w, err)
		return
	}
	defer os.RemoveAll(dir)
	upload, path := filepath.Join(dir, "upload.zip"), filepath.Join(dir, backupDB)
	if err := writeAll(upload, http.MaxBytesReader(w, r.Body, maxBackup)); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("the upload failed: "+err.Error()))
		return
	}
	if err := unpackBackup(upload, path); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := store.Check(r.Context(), path); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("this backup can't be used: "+err.Error()))
		return
	}
	if err := os.Rename(path, filepath.Join(s.Env.DataDir, RestoreFile)); err != nil {
		fail(w, err)
		return
	}
	s.Log.Warn("restoring a backup", "by", currentUser(r).Name)
	w.WriteHeader(http.StatusAccepted)
	s.Restart()
}

func unpackBackup(upload, path string) error {
	z, err := zip.OpenReader(upload)
	if err != nil {
		return errNoBackup
	}
	defer z.Close()
	f, err := z.Open(backupDB)
	if err != nil {
		return errNoBackup
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || fi.Size() > maxDatabase {
		return errNoBackup
	}
	if err := writeAll(path, io.LimitReader(f, maxDatabase)); err != nil {
		return errors.New("the backup is damaged: " + err.Error())
	}
	return nil
}

func writeAll(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

// ApplyRestore puts a restored database in place, before it is opened. The one
// it replaces is kept.
func ApplyRestore(dataDir string) (bool, error) {
	from, db := filepath.Join(dataDir, RestoreFile), filepath.Join(dataDir, backupDB)
	if _, err := os.Stat(from); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	old := filepath.Join(dataDir, ReplacedFile)
	// What SQLite had not merged yet belongs to the old database.
	for _, ext := range []string{"-wal", "-shm", ""} {
		if err := os.Remove(old + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if err := os.Rename(db+ext, old+ext); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return true, os.Rename(from, db)
}

// upgrades lists the titles that better versions could replace files of.
func (s *Server) upgrades(w http.ResponseWriter, r *http.Request) {
	list, err := s.Svc.Upgradables(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, list)
}

// putUpgrades picks titles to be upgraded, or stops that. Others stay as they are.
func (s *Server) putUpgrades(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On  []int64 `json:"on"`
		Off []int64 `json:"off"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	err := s.Svc.Store.SetUpgrades(r.Context(), body.On, true)
	if err == nil {
		err = s.Svc.Store.SetUpgrades(r.Context(), body.Off, false)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
