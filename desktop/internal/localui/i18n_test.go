package localui

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
)

func TestLanguagesAndCatalogs(t *testing.T) {
	t.Parallel()

	catalogs, err := i18n.LoadFS(fstest.MapFS{
		"l/en.json": {Data: []byte(`{"_meta":{"name":"English","englishName":"English"}}`)},
		"l/hu.json": {Data: []byte(`{"_meta":{"name":"Magyar","englishName":"Hungarian"},"a":"b"}`)},
	}, "l")
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	srv, err := Listen(context.Background(), Options{API: newStubAPI(), Catalogs: catalogs, Token: "test-token"})
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	token := map[string]string{tokenHeader: "test-token"}

	rec := do(t, srv, "GET", "/api/i18n", "", token)
	var view LanguagesView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("GET /api/i18n = %q: %v", rec.Body, err)
	}
	if len(view.Languages) != 2 || view.Languages[1].Name != "Magyar" {
		t.Errorf("languages = %v, want English and Magyar", view.Languages)
	}

	tests := []struct {
		name, path string
		headers    map[string]string
		want       int
	}{
		{"a catalog", "/api/i18n/hu", token, http.StatusOK},
		{"an unknown language", "/api/i18n/fr", token, http.StatusNotFound},
		{"a path", "/api/i18n/..%2Fen", token, http.StatusNotFound},
		{"no token", "/api/i18n/hu", nil, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := do(t, srv, "GET", tt.path, "", tt.headers).Code; got != tt.want {
				t.Errorf("GET %s = %d, want %d", tt.path, got, tt.want)
			}
		})
	}
}
