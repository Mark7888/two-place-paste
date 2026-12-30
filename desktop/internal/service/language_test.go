package service

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/Mark7888/two-place-paste/desktop/internal/config"
	"github.com/Mark7888/two-place-paste/desktop/internal/i18n"
	"github.com/Mark7888/two-place-paste/desktop/internal/localui"
)

func withLanguages(t *testing.T, f *fixture) {
	t.Helper()
	catalogs, err := i18n.LoadFS(fstest.MapFS{
		"l/en.json": {Data: []byte(`{"_meta":{"name":"English"}}`)},
		"l/hu.json": {Data: []byte(`{"_meta":{"name":"Magyar"}}`)},
	}, "l")
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	f.svc.catalogs = catalogs
	f.svc.osLangs = []string{"hu-HU"}
}

// TestLanguageOfAnInstall checks who gets the system's language: only an
// install nobody has used yet. Everyone else keeps the English they had.
func TestLanguageOfAnInstall(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		inGroup   bool
		setupDone bool
		want      string
	}{
		{"new", false, false, "hu"},
		{"set up", false, true, "en"},
		{"paired before there was a setup", true, false, "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			withLanguages(t, f)
			f.relay.mu.Lock()
			f.relay.inGroup = tt.inGroup
			f.relay.mu.Unlock()
			f.svc.settings.SetupDone = tt.setupDone

			if got := f.svc.Settings(context.Background()).Language; got != tt.want {
				t.Errorf("Language = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLanguageIsSaved(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	withLanguages(t, f)
	ctx := context.Background()

	view, err := f.svc.UpdateSettings(ctx, localui.SettingsPatch{Language: strPtr("hu")})
	if err != nil {
		t.Fatalf("UpdateSettings() error = %v", err)
	}
	if view.Language != "hu" {
		t.Errorf("view Language = %q, want hu", view.Language)
	}

	_, err = f.svc.UpdateSettings(ctx, localui.SettingsPatch{Language: strPtr("fr")})
	var status *localui.StatusError
	if !errors.As(err, &status) || status.Code != http.StatusBadRequest {
		t.Errorf("UpdateSettings(fr) error = %v, want a 400", err)
	}
	saved, err := config.Load(f.svc.configDir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if saved.Language != "hu" {
		t.Errorf("saved Language = %q, want hu", saved.Language)
	}
}
