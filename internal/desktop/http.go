package desktop

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const maxRequest = 1 << 20

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, e *Error) {
	status := http.StatusBadRequest
	if e.Code == "failed" {
		status = http.StatusInternalServerError
	}
	reply(w, status, e)
}

// Handler serves POST /api/<action> and GET /api/state?since=N, as api.ts
// calls them.
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, "/api/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		if name == "state" && r.Method == http.MethodGet {
			since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			if err != nil {
				since = -1
			}
			reply(w, http.StatusOK, s.next(r.Context(), since))
			return
		}
		if r.Method != http.MethodPost {
			refuse(w, fail("failed", "Actions are sent with POST."))
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
		defer clear(body) // it may hold a password
		if err != nil {
			refuse(w, fail("failed", "The request cannot be read."))
			return
		}
		out, err := s.act(name, body)
		if err != nil {
			refuse(w, asError(err))
			return
		}
		if out == nil {
			out = none{}
		}
		reply(w, http.StatusOK, out)
	})
}
