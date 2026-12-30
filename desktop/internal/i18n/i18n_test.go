package i18n

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func catalogs(t *testing.T) *Catalogs {
	t.Helper()
	file := func(body string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(body)} }
	c, err := LoadFS(fstest.MapFS{
		"l/hu.json":    file(`{"_meta":{"name":"Magyar","englishName":"Hungarian"}}`),
		"l/pt-BR.json": file(`{"_meta":{"name":"Português (Brasil)","englishName":"Portuguese (Brazil)"}}`),
		"l/de.json":    file(`{"_meta":{"name":"Deutsch","englishName":"German"}}`),
		"l/en.json":    file(`{"_meta":{"name":"English","englishName":"English"}}`),
		"l/README.md":  file(`not a catalog`),
	}, "l")
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	return c
}

// TestEmbeddedCatalogs checks the files that ship: a catalog that does not
// parse would silently go missing from the picker.
func TestEmbeddedCatalogs(t *testing.T) {
	t.Parallel()

	c, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	langs := c.Languages()
	if len(langs) == 0 || langs[0].Tag != English {
		t.Fatalf("Languages() = %v, want English first", langs)
	}
}

func TestLanguagesAreEnglishFirstThenByName(t *testing.T) {
	t.Parallel()

	var got []string
	for _, l := range catalogs(t).Languages() {
		got = append(got, l.Tag)
	}
	if want := []string{"en", "de", "hu", "pt-BR"}; !slices.Equal(got, want) {
		t.Errorf("Languages() = %v, want %v", got, want)
	}
}

func TestLoadFSLeavesOutABrokenCatalog(t *testing.T) {
	t.Parallel()

	c, err := LoadFS(fstest.MapFS{
		"l/en.json": {Data: []byte(`{"_meta":{"name":"English"}}`)},
		"l/hu.json": {Data: []byte(`{"_meta":`)},
		"l/de.json": {Data: []byte(`{}`)},
	}, "l")
	if err == nil || !strings.Contains(err.Error(), "hu") || !strings.Contains(err.Error(), "de") {
		t.Errorf("LoadFS() error = %v, want one naming hu and de", err)
	}
	if !c.Has("en") || c.Has("hu") || c.Has("de") {
		t.Errorf("Languages() = %v, want English only", c.Languages())
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		preferred []string
		want      string
	}{
		{"nothing known", nil, "en"},
		{"exact", []string{"hu"}, "hu"},
		{"region dropped", []string{"hu-HU"}, "hu"},
		{"script and region dropped", []string{"de-Latn-AT"}, "de"},
		{"exact with a region", []string{"pt-BR"}, "pt-BR"},
		{"case", []string{"PT-br"}, "pt-BR"},
		{"other region is not a match", []string{"pt-PT"}, "en"},
		{"first that suits", []string{"fr-FR", "hu-HU", "de"}, "hu"},
		{"English preferred over a later match", []string{"en-GB", "hu-HU"}, "en"},
		{"malformed", []string{"-", "", "x--"}, "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := catalogs(t).Match(tt.preferred); got != tt.want {
				t.Errorf("Match(%q) = %q, want %q", tt.preferred, got, tt.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		saved    string
		existing bool
		want     string
	}{
		{"new install follows the system", "", false, "hu"},
		{"existing install stays English", "", true, "en"},
		{"a choice wins on a new install", "de", false, "de"},
		{"a choice wins on an existing install", "de", true, "de"},
		{"a language this build lacks", "fr", false, "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := catalogs(t).Resolve(tt.saved, tt.existing, []string{"hu-HU"}); got != tt.want {
				t.Errorf("Resolve(%q, %v) = %q, want %q", tt.saved, tt.existing, got, tt.want)
			}
		})
	}
}
