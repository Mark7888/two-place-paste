package localui

import (
	"net/http"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

// LanguagesView is what the UI needs to pick its texts before it draws
// anything: the language the app is in, and the ones there are.
type LanguagesView struct {
	Language  string          `json:"language"`
	Languages []i18n.Language `json:"languages"`
}

func (s *Server) handleLanguages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, LanguagesView{
		Language:  s.api.Settings(r.Context()).Language,
		Languages: s.catalogs.Languages(),
	})
}

// handleCatalog serves one language's catalog as the file is.
func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	body, ok := s.catalogs.Catalog(r.PathValue("lang"))
	if !ok {
		writeError(w, http.StatusNotFound, "there is no such language")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}
