package api

import (
	"errors"
	"net/http"

	"github.com/HJSielcken/seer/internal/mcp"
	"github.com/HJSielcken/seer/internal/store"
)

// mcpRoutes adds the MCP server, which has its own sign-in, and the list of
// apps that people let in to it.
func (s *Server) mcpRoutes(mux *http.ServeMux) {
	(&mcp.Server{Svc: s.Svc, Env: s.Env, Log: s.Log, Base: s.Base, SignInPossible: s.loginRequired,
		SignIn: func(r *http.Request, name, password string) (store.User, int, error) {
			return s.signIn(r, name, password, "Claude")
		}}).Routes(mux)
	mux.HandleFunc("GET /api/mcp/connections", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Svc.Store.MCPConnections(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, list)
	})
	mux.HandleFunc("DELETE /api/mcp/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("unknown connection"))
			return
		}
		if err := s.Svc.Store.DeleteMCPConnection(r.Context(), id); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
