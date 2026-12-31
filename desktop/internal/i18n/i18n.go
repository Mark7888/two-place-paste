// Package i18n holds the desktop app's text catalogs
// (docs/internal/plans/localization.md).
//
// Each language is one file in locales/, named by its BCP 47 tag. English is
// the source: a key another file lacks is shown in English. Adding a language
// is adding its file; nothing here or in the UI lists them.
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// English is the source language, and what everything falls back to.
const English = "en"

//go:embed locales/*.json
var embedded embed.FS

// Language is one catalog as the picker lists it.
type Language struct {
	// Tag is the BCP 47 tag, which is also the file name.
	Tag string `json:"tag"`
	// Name is the language's name in that language.
	Name string `json:"name"`
	// EnglishName is the language's name in English.
	EnglishName string `json:"english_name"`
}

// Catalogs is the set of languages this build has.
type Catalogs struct {
	languages []Language
	files     map[string][]byte
	// texts holds each file's texts by dotted key, for Render.
	texts map[string]map[string]string
}

// Load reads the catalogs embedded in the binary. See LoadFS for the error.
func Load() (*Catalogs, error) { return LoadFS(embedded, "locales") }

// LoadFS reads every catalog in dir.
//
// A file that cannot be used is left out and named in the error, and the
// Catalogs returned beside it is still usable: one broken translation is not a
// reason for the app to stop, or for the other languages to go.
func LoadFS(fsys fs.FS, dir string) (*Catalogs, error) {
	c := &Catalogs{files: map[string][]byte{}, texts: map[string]map[string]string{}}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return c, fmt.Errorf("list the catalogs: %w", err)
	}
	var errs []error
	for _, e := range entries {
		tag, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() {
			continue
		}
		body, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("read the %s catalog: %w", tag, err))
			continue
		}
		var file struct {
			Meta struct {
				Name        string `json:"name"`
				EnglishName string `json:"englishName"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(body, &file); err != nil {
			errs = append(errs, fmt.Errorf("parse the %s catalog: %w", tag, err))
			continue
		}
		if file.Meta.Name == "" {
			errs = append(errs, fmt.Errorf("the %s catalog has no _meta.name", tag))
			continue
		}
		var tree map[string]any
		if err := json.Unmarshal(body, &tree); err != nil {
			errs = append(errs, fmt.Errorf("parse the %s catalog: %w", tag, err))
			continue
		}
		c.texts[tag] = map[string]string{}
		flatten("", tree, c.texts[tag])
		c.files[tag] = body
		c.languages = append(c.languages, Language{Tag: tag, Name: file.Meta.Name, EnglishName: file.Meta.EnglishName})
	}
	// English first, as the source; the rest by the name the user reads.
	slices.SortFunc(c.languages, func(a, b Language) int {
		if (a.Tag == English) != (b.Tag == English) {
			if a.Tag == English {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return c, errors.Join(errs...)
}

// Languages lists the languages, English first. Never nil, so it is a list in
// JSON too.
func (c *Catalogs) Languages() []Language { return append([]Language{}, c.languages...) }

// Catalog returns one language's file, and false for a language there is none
// of. The tag is only ever looked up, never made into a path.
func (c *Catalogs) Catalog(tag string) ([]byte, bool) {
	body, ok := c.files[tag]
	return body, ok
}

// Has reports whether there is a catalog for tag.
func (c *Catalogs) Has(tag string) bool {
	_, ok := c.files[tag]
	return ok
}

// Match picks the catalog that suits a list of preferred languages best, most
// preferred first: for each, the exact tag, then the tag with its last parts
// dropped (hu-HU to hu). English when nothing suits.
func (c *Catalogs) Match(preferred []string) string {
	for _, want := range preferred {
		for want != "" {
			for _, l := range c.languages {
				if strings.EqualFold(l.Tag, want) {
					return l.Tag
				}
			}
			want = want[:max(strings.LastIndexByte(want, '-'), 0)]
		}
	}
	return English
}

// Resolve is the language the app is in: the one place that rule lives.
//
// A saved choice wins. Without one, an existing install stays in English, as
// it was before there was a choice, and an install that is still being set up
// starts in the operating system's language. A saved language this build has no
// catalog for, after going back to an older build, say, is English.
func (c *Catalogs) Resolve(saved string, existing bool, preferred []string) string {
	switch {
	case c.Has(saved):
		return saved
	case saved != "" || existing:
		return English
	default:
		return c.Match(preferred)
	}
}
