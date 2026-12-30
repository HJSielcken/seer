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
)

// streamRoutes are for watching a torrent while it comes in: search, open one, ask
// how it goes, and then play it as anything else, with its ID in place of a title.
func (s *Server) streamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/streams/search", s.searchStreams)
	mux.HandleFunc("POST /api/streams", s.openStream)
	mux.HandleFunc("GET /api/streams/{id}", s.streamStatus)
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
			out.Releases = append(out.Releases, streamOffer{x, play.Unfit(d, app, x.Title, x.Indexer, x.Info)})
		}
		// The best first, but what plays goes before what doesn't.
		slices.SortStableFunc(out.Releases, func(a, b streamOffer) int {
			switch {
			case (a.Unfit == "") == (b.Unfit == ""):
				return 0
			case a.Unfit == "":
				return -1
			}
			return 1
		})
		send(out)
	})
	if err != nil {
		fail(w, err)
	}
}

func (s *Server) openStream(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"` // of the release
	}
	if !readBody(w, r, &body) {
		return
	}
	src, err := s.Svc.StreamSource(r.Context(), body.ID)
	if err != nil {
		fail(w, err)
		return
	}
	st, err := s.Play.Streams.Open(currentUser(r).ID, src)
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
	}{x, st.Source.Name, st.Source.Title, st.Media().Seconds()})
}
