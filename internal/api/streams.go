package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/play"
	"github.com/HJSielcken/seer/internal/stream"
	"github.com/HJSielcken/seer/internal/subs"
)

// streamRoutes are for watching a torrent while it comes in: search, open one, ask
// how it goes, and then play it as anything else, with its ID in place of a title.
func (s *Server) streamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/streams/search", s.searchStreams)
	mux.HandleFunc("POST /api/streams", s.openStream)
	mux.HandleFunc("GET /api/streams/{id}", s.streamStatus)
	mux.HandleFunc("GET /api/streams/{id}/subtitles/{lang}", s.findStreamSubtitles)
	mux.HandleFunc("POST /api/streams/{id}/subtitles/{lang}", s.chooseStreamSubtitle)
	mux.HandleFunc("POST /api/streams/{id}/subtitles/{lang}/upload", s.addStreamSubtitle)
	mux.HandleFunc("GET /api/streams/{id}/subtitle", s.viewStreamSubtitle)
	mux.HandleFunc("POST /api/streams/{id}/subtitle/clean", s.cleanStreamSubtitle)
	mux.HandleFunc("POST /api/streams/{id}/subtitle/restore", s.restoreStreamSubtitle)
	mux.HandleFunc("DELETE /api/streams/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.Play.Streams.Close(r.PathValue("id")) // not what plays
		w.WriteHeader(http.StatusNoContent)
	})
}

// streamOffer is a release with whether the device can play it.
type streamOffer struct {
	core.StreamRelease
	// Unfit is why it most likely can't, "" when it can.
	Unfit string `json:"unfit,omitempty"`
	// Converts is what seer has to convert for it: "", "container", "sound" or "picture".
	// Slow is true when that may go slower than the video plays.
	Converts string `json:"converts,omitempty"`
	Slow     bool   `json:"slow,omitempty"`
}

// effort is what seer has to do to have it play there.
func (o streamOffer) effort() int {
	switch {
	case o.Unfit != "":
		return 2
	case o.Converts == "picture":
		return 1
	}
	return 0
}

// searchStreams answers a line of JSON for every indexer that is done, each with all
// there is so far. The device is one from the list of devices (on), or it tells what
// it can itself (device, as for POST /api/play).
func (s *Server) searchStreams(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !s.Svc.Settings().Play.Stream.Enabled {
		fail(w, stream.ErrOff)
		return
	}
	id, _ := strconv.ParseInt(q.Get("mediaId"), 10, 64)
	tmdbID, _ := strconv.ParseInt(q.Get("tmdbId"), 10, 64)
	m, err := s.Svc.Title(r.Context(), id, q.Get("type"), tmdbID)
	if err != nil {
		fail(w, err)
		return
	}
	var d play.Device
	app := q.Get("app") == "true"
	if on := q.Get("on"); on != "" {
		if d, app, err = s.Play.DeviceOf(currentUser(r), on); err != nil {
			fail(w, err)
			return
		}
	} else {
		if text := q.Get("device"); text != "" && json.Unmarshal([]byte(text), &d) != nil {
			writeErr(w, http.StatusBadRequest, errors.New("seer can't read this request"))
			return
		}
		d = d.Clean()
	}
	slow := s.Play.Slow()
	send, end := inParts(w)
	defer end()
	err = s.Svc.SearchStreams(r.Context(), m, queryInt(r, "season"), queryInt(r, "episode"), func(st core.StreamState) {
		out := struct {
			Releases []streamOffer `json:"releases"`
			Errors   []string      `json:"errors"`
			Sites    int           `json:"sites"`
			Waiting  []string      `json:"waiting"`
		}{[]streamOffer{}, st.Errors, st.Sites, st.Waiting}
		for _, x := range st.Releases {
			o := streamOffer{StreamRelease: x}
			o.Converts, o.Unfit = s.Play.Offer(d, app, x.Title, x.Indexer, x.Info)
			o.Slow = slow && o.Converts == "picture"
			out.Releases = append(out.Releases, o)
		}
		// The best first, but those whose picture stays as it is go before the ones that seer
		// has to convert, and what doesn't play comes last.
		slices.SortStableFunc(out.Releases, func(a, b streamOffer) int { return a.effort() - b.effort() })
		send(out)
	})
	if err != nil {
		fail(w, err)
	}
}

func (s *Server) openStream(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`      // of the release
		Instead string `json:"instead"` // the stream that it takes the place of, see play.Control
	}
	if !readBody(w, r, &body) {
		return
	}
	// What they go on with can be of long ago.
	if t, kept, ok := s.Play.StreamedWith(r.Context(), currentUser(r), body.ID); ok {
		if err := s.Svc.StreamAgain(r.Context(), body.ID, t, kept); err != nil {
			fail(w, err)
			return
		}
	}
	src, err := s.Svc.StreamSource(r.Context(), body.ID)
	if err != nil {
		fail(w, err)
		return
	}
	st, err := s.Play.Streams.OpenInstead(currentUser(r).ID, src, body.Instead)
	if err != nil {
		fail(w, err)
		return
	}
	s.Log.Info("streaming", "title", src.Title.Name, "episode", src.Title.Line, "release", src.Name, "user", currentUser(r).Name)
	writeJSON(w, map[string]string{"id": st.ID})
}

func (s *Server) streamStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.Play.Streams.Get(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	x := st.Status()
	x.Error = core.Sentence(x.Error)
	writeJSON(w, struct {
		stream.Status
		Release string       `json:"release"`
		Title   stream.Title `json:"title"`   // what it is of, to choose another torrent for
		Seconds float64      `json:"seconds"` // how long the video is, 0 when not known yet
		File    string       `json:"file"`
		// To search subtitles, as in what tells about a title.
		SubtitleLanguages []string `json:"subtitleLanguages"`
		CanFindSubtitles  bool     `json:"canFindSubtitles"`
	}{x, st.Source.Name, st.Source.Title, st.Media().Seconds(), st.Name(), s.Svc.SubtitleLanguages(), s.Svc.CanFindSubtitles()})
}

// The next ones are what fileSubtitles and the like are for a file. What they add is
// gone with the stream.

func (s *Server) findStreamSubtitles(w http.ResponseWriter, r *http.Request) {
	st, err := s.Play.Streams.Get(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	send, end := inParts(w)
	defer end()
	if err := s.Svc.FindStreamSubtitles(r.Context(), st, r.PathValue("lang"), r.URL.Query().Get("q"), func(x core.SubtitleSearch) { send(x) }); err != nil {
		subtitleFail(w, err)
	}
}

func (s *Server) chooseStreamSubtitle(w http.ResponseWriter, r *http.Request) {
	var sub subs.Subtitle
	if !readBody(w, r, &sub) {
		return
	}
	if sub.ID == "" || sub.Provider == "" {
		writeErr(w, http.StatusBadRequest, errors.New("choose a subtitle"))
		return
	}
	s.streamSubtitle(w, r, func(st *stream.Stream) (string, error) {
		return s.Svc.ChooseStreamSubtitle(r.Context(), st, r.PathValue("lang"), sub)
	})
}

func (s *Server) addStreamSubtitle(w http.ResponseWriter, r *http.Request) {
	data, ok := subtitleBody(w, r)
	if !ok {
		return
	}
	s.streamSubtitle(w, r, func(st *stream.Stream) (string, error) {
		return s.Svc.AddStreamSubtitle(st, r.PathValue("lang"), data)
	})
}

func (s *Server) viewStreamSubtitle(w http.ResponseWriter, r *http.Request) {
	st, err := s.Play.Streams.Get(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	v, err := s.Svc.ViewStreamSubtitle(r.Context(), st, r.URL.Query().Get("key"))
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) cleanStreamSubtitle(w http.ResponseWriter, r *http.Request) {
	keep, ok := keepBody(w, r)
	if !ok {
		return
	}
	s.streamSubtitle(w, r, func(st *stream.Stream) (string, error) {
		key := r.URL.Query().Get("key")
		return key, s.Svc.CleanStreamSubtitle(r.Context(), st, key, keep)
	})
}

func (s *Server) restoreStreamSubtitle(w http.ResponseWriter, r *http.Request) {
	s.streamSubtitle(w, r, func(st *stream.Stream) (string, error) {
		key := r.URL.Query().Get("key")
		return key, s.Svc.RestoreStreamSubtitle(st, key)
	})
}

func (s *Server) streamSubtitle(w http.ResponseWriter, r *http.Request, add func(*stream.Stream) (string, error)) {
	st, err := s.Play.Streams.Get(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	key, err := add(st)
	if err != nil {
		subtitleFail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}
